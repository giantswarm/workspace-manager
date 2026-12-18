// Package server assembles the single HTTP listener: health endpoints and the
// MCP streamable-HTTP endpoint behind the OAuth guard when configured, with
// the person's provider App tokens muster attaches (Grants). Without
// OAuth there is no authentication and no caller: only a server nothing but a
// trusted proxy can reach runs that way, and every tool that needs the
// caller's Organization refuses.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/giantswarm/mcp-toolkit/health"
	"github.com/giantswarm/mcp-toolkit/httpx"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	githubgrants "github.com/giantswarm/workspace-manager/internal/provider/github/grants"
)

const httpShutdownTimeout = 15 * time.Second

// Config configures the listener.
type Config struct {
	Addr    string
	MCPPath string
	// OAuth, when set, makes the server an OAuth 2.1 resource server: the MCP
	// endpoint requires a bearer token Dex issued (forwarded by muster) or
	// this server's own, and every call carries the caller's identity and
	// Dex token.
	OAuth *OAuthConfig
	// Grants, when set, reads the person's token of each provider instance's
	// App muster attaches to the call (muster.GrantHeader). It needs OAuth,
	// which validates the person's Dex ID token.
	Grants *Grants
	GitHub *githubgrants.GitHub
	// JWKS, when set, publishes the workspace grant's verification keys at
	// grant.JWKSPath.
	JWKS http.Handler
	// Ready, when set, holds /readyz back until it reports true: the
	// provider path answers (provider.Reach).
	Ready func() bool
	// Origins names the hosts a proxy in front of the MCP endpoint forwards
	// and the browser origins it trusts (httpx.OriginPolicyFromEnv); the
	// hosts also reach mcp-go's own DNS rebinding check.
	Origins httpx.OriginPolicy
	// Drain is how long the listener keeps serving after the stop signal,
	// /readyz refusing, before it shuts down: the time the Service takes to
	// stop sending new connections, which would otherwise be refused.
	Drain time.Duration
}

// Server is the assembled HTTP server.
type Server struct {
	http   *http.Server
	mcp    *mcpserver.StreamableHTTPServer
	oauth  *oauthRuntime
	grants *grantGuard
	health *health.Health
	drain  time.Duration
	log    *slog.Logger
}

// New builds the server.
func New(cfg Config, mcpSrv *mcpserver.MCPServer, log *slog.Logger) (*Server, error) {
	if log == nil {
		log = slog.Default()
	}
	if cfg.MCPPath == "" {
		cfg.MCPPath = "/mcp"
	}
	s := &Server{log: log, health: health.New(health.WithLogger(log)), drain: cfg.Drain}
	s.health.SetReady(true)
	if cfg.Ready != nil {
		s.health.AddReadinessCheck("providers", func(context.Context) error {
			if !cfg.Ready() {
				return errors.New("waiting for providers to answer")
			}
			return nil
		})
	}
	if cfg.OAuth != nil {
		o, err := newOAuth(*cfg.OAuth, cfg.MCPPath, log)
		if err != nil {
			return nil, err
		}
		s.oauth = o
	}
	if cfg.Grants != nil {
		if s.oauth == nil {
			return nil, errors.New("muster grants: need OAuth, which validates the person's Dex ID token")
		}
		g, err := newGrantGuard(*cfg.Grants, log)
		if err != nil {
			return nil, err
		}
		s.grants = g
	}
	mux := http.NewServeMux()
	if cfg.GitHub != nil {
		if s.oauth == nil {
			return nil, errors.New("GitHub authorization needs OAuth")
		}
		if cfg.OAuth.Settings.Server.DisableAuthorizationServer {
			s.oauth.shutdown(context.Background())
			return nil, errors.New("GitHub authorization needs the OAuth authorization server for browser identity verification")
		}
		if err := cfg.GitHub.Mount(mux, s.oauth.runtime, s.oauth.issuer, log); err != nil {
			s.oauth.shutdown(context.Background())
			return nil, fmt.Errorf("GitHub authorization: %w", err)
		}
	}
	s.http = &http.Server{
		Addr:              cfg.Addr,
		Handler:           traced(mux),
		ReadHeaderTimeout: 10 * time.Second,
		// No WriteTimeout: MCP streams outlive any fixed value.
		IdleTimeout: 120 * time.Second,
	}
	if err := s.routes(mux, cfg, mcpSrv); err != nil {
		if s.oauth != nil {
			s.oauth.shutdown(context.Background())
		}
		return nil, err
	}
	return s, nil
}

// traced opens a server span per request, joined to an inbound traceparent,
// named after the matched route so the name stays low-cardinality. Probes
// are not traced.
func traced(mux *http.ServeMux) http.Handler {
	return otelhttp.NewHandler(mux, "workspace-manager",
		otelhttp.WithFilter(func(r *http.Request) bool {
			return r.URL.Path != "/healthz" && r.URL.Path != "/readyz"
		}),
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
			switch {
			case r.Pattern == "":
				return r.Method
			case strings.Contains(r.Pattern, " "):
				return r.Pattern
			default:
				return r.Method + " " + r.Pattern
			}
		}),
	)
}

// guard requires an authenticated caller when OAuth is on, then reads the
// person's App tokens muster attaches, so no provider is asked about a token
// of a call nobody authenticated.
func (s *Server) guard(next http.Handler) http.Handler {
	if s.oauth == nil {
		return next
	}
	h := next
	if s.grants != nil {
		h = s.grants.protect(h)
	}
	h = s.oauth.protect(h)
	return h
}

// Handler exposes the mux (tests).
func (s *Server) Handler() http.Handler { return s.http.Handler }

// Run serves until ctx is done, then shuts down gracefully.
func (s *Server) Run(ctx context.Context) error {
	serving, stopServing := context.WithCancel(context.WithoutCancel(ctx))
	defer stopServing()
	stopDrain := context.AfterFunc(ctx, func() {
		defer stopServing()
		s.health.SetReady(false)
		if s.drain == 0 {
			return
		}
		s.log.Info("draining: not ready, still serving", "for", s.drain)
		timer := time.NewTimer(s.drain)
		defer timer.Stop()
		select {
		case <-serving.Done():
		case <-timer.C:
		}
	})
	defer stopDrain()

	shutdownBase := context.WithoutCancel(ctx)
	var shutdownDeadline time.Time
	shutdownContext := func() context.Context {
		shutdownDeadline = time.Now().Add(httpShutdownTimeout)
		return shutdownBase
	}
	s.log.Info("listening", "addr", s.http.Addr)
	err := httpx.RunWithShutdown(serving, s.http, httpShutdownTimeout, shutdownContext, s.mcp.Shutdown)
	s.health.SetReady(false)
	if err != nil {
		err = errors.Join(err, s.http.Close())
	}
	if s.oauth != nil {
		if shutdownDeadline.IsZero() {
			shutdownDeadline = time.Now().Add(httpShutdownTimeout)
		}
		shutdownCtx, cancel := context.WithDeadline(shutdownBase, shutdownDeadline)
		defer cancel()
		s.oauth.shutdown(shutdownCtx)
	}
	if err != nil {
		return fmt.Errorf("http server: %w", err)
	}
	s.log.Info("server stopped")
	return nil
}
