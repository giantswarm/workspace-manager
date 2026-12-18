package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/thirdparty"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/workspace-manager/internal/api"
	githubgrants "github.com/giantswarm/workspace-manager/internal/provider/github/grants"
)

func TestGitHubAuthorizationStartsInBrowser(t *testing.T) {
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	t.Setenv("OAUTH_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(key))
	idp := newFakeIdP(t)
	config := idp.config(t)
	secret := filepath.Join(t.TempDir(), "client-secret")
	require.NoError(t, os.WriteFile(secret, []byte("fixture-client-secret"), 0o600))
	github := &githubgrants.GitHub{Instance: "github", ClientID: "fixture-client", ClientSecretFile: secret}
	server, err := New(Config{OAuth: &config, GitHub: github}, api.NewMCPServer(api.Config{}, "test"), quiet())
	require.NoError(t, err)
	t.Cleanup(func() { server.oauth.shutdown(context.WithoutCancel(t.Context())) })

	user := *validatedUser
	user.Issuer = idp.issuer
	ctx := handler.ContextWithUserInfo(t.Context(), &user)
	token, err := github.Token(ctx, "github", "legacy")
	require.NoError(t, err)
	require.Equal(t, "legacy", token)

	ctx = githubgrants.WithAccepted(ctx)
	token, err = github.Token(ctx, "github", "legacy")
	require.Empty(t, token)
	var required *thirdparty.AuthorizationRequiredError
	require.True(t, errors.As(err, &required))
	require.Contains(t, required.ConnectURL, "/connect/github-fixture-client?")

	request := httptest.NewRequest(http.MethodGet, required.ConnectURL, nil)
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	require.Equal(t, http.StatusFound, response.Code, response.Body.String())
	redirect, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	require.Equal(t, idp.issuer+"/auth", redirect.Scheme+"://"+redirect.Host+redirect.Path)
	require.Equal(t, config.Settings.Server.Issuer+"/oauth/callback", redirect.Query().Get("redirect_uri"))

	user.ActorSubject = "session-agent"
	token, err = github.Token(ctx, "github", "legacy")
	require.ErrorIs(t, err, githubgrants.ErrUnverifiedCaller)
	require.Empty(t, token)
}
