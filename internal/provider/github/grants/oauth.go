// Package grants manages GitHub OAuth grants for workspace provider access.
package grants

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/providers/github"
	"github.com/giantswarm/mcp-oauth/thirdparty"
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
}

func (g *GitHub) Handles(instance string) bool {
	return g != nil && g.Instance == instance
}

// Mount serves the GitHub connect flow below the resource server's issuer.
func (g *GitHub) Mount(mux *http.ServeMux, runtime *oauthconfig.Runtime) error {
	if g.Instance == "" || g.ClientID == "" || g.ClientSecretFile == "" {
		return errors.New("GitHub authorization requires a provider instance, client ID and client secret file")
	}
	secret, err := os.ReadFile(g.ClientSecretFile)
	clientSecret := strings.TrimSpace(string(secret))
	if err != nil || clientSecret == "" {
		return errors.New("GitHub authorization client secret file is unreadable or empty")
	}
	grants, err := runtime.RegisterThirdPartyGrants(mux, oauthconfig.ThirdPartyGrantsSettings{
		ResourceName: "workspace-manager",
		Clients: []oauthconfig.ThirdPartyClient{{
			Name:        g.registration(),
			DisplayName: "GitHub",
			NewProvider: func(redirectURL string) (providers.Provider, error) {
				return github.NewProvider(&github.Config{
					ClientID: g.ClientID, ClientSecret: clientSecret, RedirectURL: redirectURL, HTTPClient: g.HTTPClient,
				})
			},
		}},
	})
	if err != nil {
		return err
	}
	g.runtime, g.grants = runtime, grants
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
	return g.grants.TokenRejected(ctx, key, accessToken)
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
