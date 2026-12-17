package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/security"
	oauthserver "github.com/giantswarm/mcp-oauth/server"
)

// OAuthConfig makes workspace-manager an OAuth 2.1 resource server (mcp-oauth)
// in front of the MCP endpoint. Dex is the authority: muster forwards the
// session's Dex ID token byte-identical (MCPServer auth.forwardToken), which
// is validated against Dex's JWKS when its audience is trusted. The caller's
// identity and Dex token are available from the OAuth handler; a
// request that yields no Dex token is refused (401), since nothing else proves
// who the caller is.
type OAuthConfig struct {
	// Settings is mcp-oauth's configuration, read from the OAUTH_* variables
	// by mcp-oauth's oauthconfig.
	Settings oauthconfig.Settings
}

type oauthRuntime struct {
	runtime *oauthconfig.Runtime
	issuer  string
	handler *handler.Handler
	cleanup func(context.Context) error
	mcpPath string
	log     *slog.Logger
}

func newOAuth(cfg OAuthConfig, mcpPath string, log *slog.Logger) (*oauthRuntime, error) {
	settings := cfg.Settings
	if settings.Server == nil {
		return nil, errors.New("oauth: no server settings")
	}
	settings.Logger = log
	if settings.Dex != nil {
		dexConfig := *settings.Dex
		dexConfig.Logger = log
		settings.Dex = &dexConfig
	}
	runtime, cleanup, err := oauthconfig.Setup(settings, oauthserver.WithAuditor(security.NewAuditor(log, true)))
	if err != nil {
		return nil, fmt.Errorf("oauth: %w", err)
	}
	log.Info("OAuth resource server enabled", "issuer", settings.Server.Issuer,
		"authorizationServer", !settings.Server.DisableAuthorizationServer,
		"trustedAudiences", settings.Server.TrustedAudiences, "trustedIssuers", len(settings.TrustedIssuers))
	return &oauthRuntime{runtime: runtime, issuer: settings.Server.Issuer, handler: runtime.Handler, cleanup: cleanup, mcpPath: mcpPath, log: log}, nil
}

func (o *oauthRuntime) register(mux *http.ServeMux) {
	o.handler.RegisterOAuthRoutes(mux, handler.OAuthRoutesOptions{MCPPath: o.mcpPath, IncludeMetadata: true})
}

// protect requires validated user information and its Dex ID token.
func (o *oauthRuntime) protect(next http.Handler) http.Handler {
	return o.handler.ValidateToken(o.requireDexIdentity(next))
}

func (o *oauthRuntime) requireDexIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := handler.UserInfoFromContext(r.Context())
		if !ok || user == nil || user.Issuer == "" || user.ID == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		token, err := handler.ProviderIDTokenFromContext(r.Context())
		if err != nil || token == "" {
			const reason = "no Dex identity token for the caller"
			o.log.WarnContext(r.Context(), "request refused: "+reason, slog.Any("user", user), "path", r.URL.Path, "error", err)
			http.Error(w, "unauthorized: "+reason, http.StatusUnauthorized)
			return
		}
		o.log.DebugContext(r.Context(), "authenticated request", slog.Any("user", user), "token_source", user.TokenSource, "path", r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

func (o *oauthRuntime) shutdown(ctx context.Context) {
	if err := o.cleanup(ctx); err != nil {
		o.log.Warn("oauth server shutdown", "error", err)
	}
}
