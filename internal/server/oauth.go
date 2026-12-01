package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/security"
	oauthserver "github.com/giantswarm/mcp-oauth/server"

	"github.com/giantswarm/workspace-manager/internal/identity"
)

// OAuthConfig makes workspace-manager an OAuth 2.1 resource server (mcp-oauth)
// in front of the MCP endpoint. Dex is the authority: muster forwards the
// session's Dex ID token byte-identical (MCPServer auth.forwardToken), which
// is validated against Dex's JWKS when its audience is trusted. The caller's
// identity and Dex token then travel with the request (identity package); a
// request that yields no Dex token is refused (401), since nothing else proves
// who the caller is.
type OAuthConfig struct {
	// Settings is mcp-oauth's configuration, read from the OAUTH_* variables
	// by oauthconfig.SettingsFromEnv.
	Settings oauthconfig.Settings
}

type oauthRuntime struct {
	server  *oauthserver.Server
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
	return &oauthRuntime{server: runtime.Server, handler: runtime.Handler, cleanup: cleanup, mcpPath: mcpPath, log: log}, nil
}

func (o *oauthRuntime) register(mux *http.ServeMux) {
	o.handler.RegisterOAuthRoutes(mux, handler.OAuthRoutesOptions{MCPPath: o.mcpPath, IncludeMetadata: true})
}

// protect requires a valid bearer token (mcp-oauth ValidateToken: this
// server's own access tokens, or a forwarded Dex ID token whose audience is
// trusted), then attaches the caller and the caller's Dex token to the
// request.
func (o *oauthRuntime) protect(next http.Handler) http.Handler {
	return o.handler.ValidateToken(o.attachIdentity(o.attachDexToken(next)))
}

// attachIdentity translates the user mcp-oauth validated into the request's
// identity.
func (o *oauthRuntime) attachIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info, ok := handler.UserInfoFromContext(r.Context())
		if !ok || info == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		id := identityOf(info)
		o.log.DebugContext(r.Context(), "authenticated request", slog.Any("user", info), "token_source", info.TokenSource, "path", r.URL.Path)
		next.ServeHTTP(w, r.WithContext(identity.ContextWith(r.Context(), id)))
	})
}

// attachDexToken puts the caller's Dex ID token on the request: a forwarded
// ID token is the bearer itself; for a token this server issued, Dex's ID
// token stored with it. The caller's Organization is checked from it and
// nothing else proves who the caller is, so a request without one is refused.
func (o *oauthRuntime) attachDexToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, err := handler.ProviderIDTokenFromContext(r.Context())
		if err != nil || token == "" {
			const reason = "no Dex identity token for the caller"
			user, _ := handler.UserInfoFromContext(r.Context())
			o.log.WarnContext(r.Context(), "request refused: "+reason, slog.Any("user", user), "path", r.URL.Path, "error", err)
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token", error_description="`+reason+`"`)
			http.Error(w, "unauthorized: "+reason, http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(identity.ContextWithToken(r.Context(), token)))
	})
}

// headerQuotedString makes s safe inside a WWW-Authenticate quoted-string
// (RFC 6750 §3: no double quote, no backslash).
func headerQuotedString(s string) string {
	return strings.NewReplacer(`"`, "", `\`, "").Replace(s)
}

func bearerToken(r *http.Request) string {
	scheme, token, ok := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

func (o *oauthRuntime) shutdown(ctx context.Context) {
	if err := o.cleanup(ctx); err != nil {
		o.log.Warn("oauth server shutdown", "error", err)
	}
}

// identityOf is the request identity of a validated mcp-oauth user.
func identityOf(info *providers.UserInfo) *identity.Identity {
	id := &identity.Identity{Subject: info.ID, Email: info.Email, EmailVerified: info.EmailVerified, Name: info.Name, Groups: info.Groups, Source: identity.SourceOAuth}
	if info.IsSSO() {
		id.Source = identity.SourceSSO
	}
	return id
}
