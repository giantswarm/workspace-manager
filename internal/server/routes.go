package server

import (
	"net/http"
	"time"

	"github.com/giantswarm/mcp-oauth/handler"

	"github.com/giantswarm/mcp-toolkit/httpx"
	urlelicitationmcpgo "github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/workspace-manager/internal/grant"
)

// routes registers every route of the listener: this file is the one place a
// new endpoint is added.
func (s *Server) routes(mux *http.ServeMux, cfg Config, mcpSrv *mcpserver.MCPServer) error {
	s.health.Mount(mux)

	if s.oauth != nil {
		s.oauth.register(mux)
	}

	// The grant's verification keys are public: kagent's admission fetches
	// them without credentials.
	if cfg.JWKS != nil {
		mux.Handle("GET "+grant.JWKSPath, cfg.JWKS)
	}

	options := []mcpserver.StreamableHTTPOption{
		mcpserver.WithStreamableHTTPServer(s.http),
		mcpserver.WithEndpointPath(cfg.MCPPath),
		mcpserver.WithAllowedHosts(cfg.Origins.AllowedHosts...),
	}
	if cfg.GitHub != nil {
		options = append(options, urlelicitationmcpgo.CallerBoundLegacySessionOptions(handler.AuthorizationContextID, time.Hour)...)
	} else {
		options = append(options, mcpserver.WithStateLess(true))
	}
	mcpHandler := mcpserver.NewStreamableHTTPServer(mcpSrv, options...)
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
