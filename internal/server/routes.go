package server

import (
	"net/http"

	"github.com/giantswarm/mcp-toolkit/httpx"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/workspace-manager/internal/grant"
)

// routes registers every route of the listener: this file is the one place a
// new endpoint is added.
func (s *Server) routes(mux *http.ServeMux, cfg Config, mcpSrv *mcpserver.MCPServer) error {
	mux.HandleFunc("GET /healthz", ok)
	// Readiness does not track the API server or Dex: the endpoint must stay
	// reachable so clients read a failure from the tool result instead of an
	// unready Service. It holds a starting replica back until its providers
	// answered once, and turns a stopping one away while it drains.
	mux.HandleFunc("GET /readyz", s.readyz)

	if s.oauth != nil {
		s.oauth.register(mux)
	}

	// The grant's verification keys are public: kagent's admission fetches
	// them without credentials.
	if cfg.JWKS != nil {
		mux.Handle("GET "+grant.JWKSPath, cfg.JWKS)
	}

	// The endpoint is stateless: it hands out no session ID, so any replica
	// answers any request. Cross-origin browser requests and, on a loopback
	// listener, a foreign Host are refused unless cfg.Origins allows them.
	// mcp-go reads a POST body whole before validating it (CVE-2026-108859):
	// the bound keeps that read small.
	mcpHandler := mcpserver.NewStreamableHTTPServer(mcpSrv,
		mcpserver.WithStreamableHTTPServer(s.http),
		mcpserver.WithEndpointPath(cfg.MCPPath),
		mcpserver.WithStateLess(true),
		mcpserver.WithAllowedHosts(cfg.Origins.AllowedHosts...),
	)
	protected, err := httpx.ProtectOriginWith(s.guard(mcpHandler), cfg.Origins)
	if err != nil {
		return err
	}
	mux.Handle(cfg.MCPPath, http.MaxBytesHandler(protected, maxMCPBodyBytes))
	s.mcp = mcpHandler
	return nil
}

// maxMCPBodyBytes bounds an MCP request body.
const maxMCPBodyBytes = 1 << 20
