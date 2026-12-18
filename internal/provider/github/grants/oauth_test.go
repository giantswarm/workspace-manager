package grants

import (
	"testing"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/providers/mock"
	"github.com/giantswarm/mcp-oauth/security"
	oauthserver "github.com/giantswarm/mcp-oauth/server"
	"github.com/giantswarm/mcp-oauth/storage/memory"
	"github.com/giantswarm/mcp-oauth/thirdparty"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

func newGrantedGitHub(t *testing.T) (*GitHub, *providers.UserInfo) {
	t.Helper()
	github := &GitHub{Instance: "github", ClientID: "workspace-app", runtime: &oauthconfig.Runtime{Server: &oauthserver.Server{}}}
	store := memory.New()
	t.Cleanup(store.Stop)
	root, err := security.GenerateKey()
	require.NoError(t, err)
	key, err := security.ThirdPartyGrantKey(root)
	require.NoError(t, err)
	ring, err := security.NewKeyRing(key)
	require.NoError(t, err)
	registrations := []thirdparty.ClientRegistration{
		{Name: github.registration(), Provider: mock.NewProvider()},
		{Name: "github-replacement", Provider: mock.NewProvider()},
	}
	github.grants, err = thirdparty.NewGrants(thirdparty.GrantsConfig{
		Store: store.ThirdPartyGrantStore(), KeyRing: ring, ClientRegistrations: registrations,
		ConnectURL: func(thirdparty.GrantKey) (string, error) { return "https://workspace.example.com/connect", nil },
	})
	require.NoError(t, err)

	user := &providers.UserInfo{Issuer: "https://dex.example.com", ID: "alice", TokenSource: providers.TokenSourceSSO}
	ctx := handler.ContextWithUserInfo(t.Context(), user)
	grantKey, err := github.key(ctx)
	require.NoError(t, err)
	require.NoError(t, github.grants.ExchangeCode(ctx, grantKey, "approved", oauth2.GenerateVerifier()))
	return github, user
}

func TestGitHubPrefersItsStoredGrantBoundToTheCallerAndClient(t *testing.T) {
	github, user := newGrantedGitHub(t)
	ctx := handler.ContextWithUserInfo(t.Context(), user)

	owned, err := github.Token(ctx, "github", "")
	require.NoError(t, err)
	require.NotEmpty(t, owned)
	token, err := github.Token(ctx, "github", "legacy")
	require.NoError(t, err)
	require.Equal(t, owned, token)

	other := *user
	other.ID = "bob"
	token, err = github.Token(handler.ContextWithUserInfo(t.Context(), &other), "github", "")
	require.ErrorAs(t, err, new(*thirdparty.AuthorizationRequiredError))
	require.Empty(t, token)

	replacement := *github
	replacement.ClientID = "replacement"
	token, err = replacement.Token(ctx, "github", "")
	require.ErrorAs(t, err, new(*thirdparty.AuthorizationRequiredError))
	require.Empty(t, token)
}

func TestGitHubRefusedTokenAsksTheCallerToAuthorizeAgain(t *testing.T) {
	github, user := newGrantedGitHub(t)
	ctx := handler.ContextWithUserInfo(t.Context(), user)
	token, err := github.Token(ctx, "github", "")
	require.NoError(t, err)

	require.NoError(t, github.Refused(ctx, "other", token))
	err = github.Refused(ctx, "github", "superseded-token")
	var required *thirdparty.AuthorizationRequiredError
	require.ErrorAs(t, err, &required)
	require.Equal(t, "https://workspace.example.com/connect", required.ConnectURL)
	kept, err := github.Token(ctx, "github", "")
	require.NoError(t, err)
	require.Equal(t, token, kept)

	require.ErrorAs(t, github.Refused(ctx, "github", token), &required)
	_, err = github.Token(ctx, "github", "")
	require.ErrorAs(t, err, &required)

	obo := *user
	obo.ActorSubject = "session-agent"
	require.ErrorIs(t, github.Refused(handler.ContextWithUserInfo(t.Context(), &obo), "github", token), ErrUnverifiedCaller)
}
