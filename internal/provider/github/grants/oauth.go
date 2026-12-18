// Package grants manages GitHub OAuth grants for workspace provider access.
package grants

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/providers/github"
	"github.com/giantswarm/mcp-oauth/security"
	"github.com/giantswarm/mcp-oauth/thirdparty"
	"github.com/giantswarm/mcp-oauth/thirdparty/connect"
)

var ErrUnverifiedCaller = errors.New("GitHub authorization requires a verified person acting directly")

// GitHub holds workspace-manager's own user grants for one GitHub provider instance.
type GitHub struct {
	Instance         string
	ClientID         string
	ClientSecretFile string
	HTTPClient       *http.Client

	runtime *oauthconfig.Runtime
	grants  *thirdparty.Grants
	flow    *connect.Flow
}

func (g *GitHub) Handles(instance string) bool {
	return g != nil && g.Instance == instance
}

// Mount sets up the browser flow on the same issuer as the resource server.
func (g *GitHub) Mount(mux *http.ServeMux, runtime *oauthconfig.Runtime, issuer string, log *slog.Logger) error {
	if g.Instance == "" || g.ClientID == "" || g.ClientSecretFile == "" {
		return errors.New("GitHub authorization requires a provider instance, client ID and client secret file")
	}
	secret, err := os.ReadFile(g.ClientSecretFile)
	if err != nil || strings.TrimSpace(string(secret)) == "" {
		return errors.New("GitHub authorization client secret file is unreadable or empty")
	}
	base, err := url.Parse(issuer)
	if err != nil {
		return errors.New("GitHub authorization needs a valid OAuth issuer")
	}
	grantRing, err := oauthconfig.NewThirdPartyGrantKeyRingFromEnv()
	if err != nil {
		return err
	}
	connectRing, err := oauthconfig.NewThirdPartyConnectKeyRingFromEnv()
	if err != nil {
		return err
	}
	auditor := security.NewAuditor(log, true)
	flow, err := connect.New(connect.Config{
		Issuer: base, ResourceName: "workspace-manager", Identity: runtime.Server,
		KeyRing: connectRing, Auditor: auditor, Logger: log,
	})
	if err != nil {
		return err
	}
	redirectURL, err := flow.RedirectURL(g.registration())
	if err != nil {
		return err
	}
	app, err := github.NewProvider(&github.Config{
		ClientID: g.ClientID, ClientSecret: strings.TrimSpace(string(secret)), RedirectURL: redirectURL,
		HTTPClient: g.HTTPClient,
	})
	if err != nil {
		return err
	}
	grants, err := thirdparty.NewGrants(thirdparty.GrantsConfig{
		Store: runtime.ThirdPartyGrantStore(), KeyRing: grantRing,
		ClientRegistrations: []thirdparty.ClientRegistration{{Name: g.registration(), Provider: app, DisplayName: "GitHub"}},
		Auditor:             auditor, ConnectURL: flow.URL,
	})
	if err != nil {
		return err
	}
	if err := flow.Handle(mux, grants); err != nil {
		return err
	}
	g.runtime, g.grants, g.flow = runtime, grants, flow
	return nil
}

// Token prefers this server's grant. A transient failure must never fall back
// to the legacy credential or trigger a new authorization request.
func (g *GitHub) Token(ctx context.Context, instance, fallback string) (string, error) {
	if !g.Handles(instance) {
		return fallback, nil
	}
	key, err := g.key(ctx)
	if err != nil {
		return "", err
	}
	token, err := g.grants.Token(ctx, key)
	if err == nil {
		return token.AccessToken, nil
	}
	var required *thirdparty.AuthorizationRequiredError
	if fallback != "" && !accepted(ctx) && errors.As(err, &required) {
		return fallback, nil
	}
	return "", err
}

// Refused invalidates only the rejected access token. A concurrently refreshed
// token or a grant unrelated to the legacy credential survives.
func (g *GitHub) Refused(ctx context.Context, instance, accessToken string) error {
	if !g.Handles(instance) {
		return nil
	}
	key, err := g.key(ctx)
	if err != nil {
		return err
	}
	if _, err := g.grants.DeleteInvalid(ctx, key, accessToken); err != nil {
		return err
	}
	connectURL, err := g.flow.URL(key)
	if err != nil {
		return err
	}
	return &thirdparty.AuthorizationRequiredError{ConnectURL: connectURL}
}

func (g *GitHub) key(ctx context.Context) (thirdparty.GrantKey, error) {
	if g.runtime == nil {
		return thirdparty.GrantKey{}, errors.New("GitHub authorization is unavailable")
	}
	user, ok := handler.UserInfoFromContext(ctx)
	if !ok || user == nil || user.IsOBO() {
		return thirdparty.GrantKey{}, ErrUnverifiedCaller
	}
	owner, err := g.runtime.Server.SubjectIdentifier(user)
	if err != nil {
		return thirdparty.GrantKey{}, ErrUnverifiedCaller
	}
	return thirdparty.GrantKey{Owner: owner, Client: g.registration()}, nil
}

// registration is the provider instance's name, so the callback URL stays
// when the instance moves to another App. mcp-oauth binds each grant to the
// client ID it was issued to, so a grant of the previous App is not used.
func (g *GitHub) registration() string {
	return g.Instance
}

type acceptedKey struct{}

func WithAccepted(ctx context.Context) context.Context {
	return context.WithValue(ctx, acceptedKey{}, true)
}

func accepted(ctx context.Context) bool {
	value, _ := ctx.Value(acceptedKey{}).(bool)
	return value
}
