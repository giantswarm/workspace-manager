// Package grants manages GitHub OAuth grants for workspace provider access.
package grants

import (
	"context"
	"errors"
	"net/http"

	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/thirdparty"
)

var ErrUnverifiedCaller = errors.New("GitHub authorization requires a verified person acting directly")

// GitHub holds workspace-manager's own user grants for one GitHub provider instance.
type GitHub struct {
	// Instance names the provider and the OAuth callback path segment.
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
	client, err := oauthconfig.NewGitHubAppClient(oauthconfig.GitHubAppClientSettings{
		Name: g.Instance, ClientID: g.ClientID, ClientSecretFile: g.ClientSecretFile, HTTPClient: g.HTTPClient,
	})
	if err != nil {
		return err
	}
	grants, err := runtime.RegisterThirdPartyGrants(mux, oauthconfig.ThirdPartyGrantsSettings{
		ResourceName: "workspace-manager",
		Clients:      []oauthconfig.ThirdPartyClient{client},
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
	key, err := g.runtime.UserGrantKey(ctx, g.Instance)
	if err != nil {
		return thirdparty.GrantKey{}, ErrUnverifiedCaller
	}
	return key, nil
}

type acceptedKey struct{}

func WithAccepted(ctx context.Context) context.Context {
	return context.WithValue(ctx, acceptedKey{}, true)
}

func accepted(ctx context.Context) bool {
	value, _ := ctx.Value(acceptedKey{}).(bool)
	return value
}
