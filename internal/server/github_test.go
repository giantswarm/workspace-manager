package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/thirdparty"
	"github.com/giantswarm/mcp-toolkit/k8s"
	urlelicitationmcpgo "github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"

	"github.com/giantswarm/workspace-manager/internal/api"
	"github.com/giantswarm/workspace-manager/internal/authorize"
	"github.com/giantswarm/workspace-manager/internal/grant"
	"github.com/giantswarm/workspace-manager/internal/provider"
	githubgrants "github.com/giantswarm/workspace-manager/internal/provider/github/grants"
	"github.com/giantswarm/workspace-manager/internal/workspace"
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
	require.Contains(t, required.ConnectURL, "/connect/github?")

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

func TestGitHubAuthorizationOnTheWire(t *testing.T) {
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	t.Setenv("OAUTH_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(key))
	idp := newPrivateIdP(t, "")
	config := idp.config(t)
	secret := filepath.Join(t.TempDir(), "client-secret")
	require.NoError(t, os.WriteFile(secret, []byte("fixture-client-secret"), 0o600))
	github := &githubgrants.GitHub{Instance: "github", ClientID: "fixture-client", ClientSecretFile: secret}
	sealer, err := oauthconfig.NewRequestStateSealerFromEnv()
	require.NoError(t, err)
	elicitor, err := urlelicitationmcpgo.New(sealer)
	require.NoError(t, err)
	const namespace = "workspaces"
	organizations := workspace.Organizations{"private": {Groups: []string{"platform-admins"}}}
	objects := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "workspace-manager.giantswarm.io/v1alpha1",
		"kind":       "Workspace",
		"metadata":   map[string]any{"namespace": namespace, "name": "private-fixture"},
		"spec":       map[string]any{"organization": "private"},
	}})
	authorizer, err := authorize.New(authorize.Config{
		Workspaces: workspace.NewStore(objects, namespace, organizations, []string{"github"}),
		Core:       kubefake.NewClientset(),
		Namespace:  namespace,
		Signer:     &grant.Signer{Keys: &grant.KeySource{}, Issuer: config.Settings.Server.Issuer, Audience: "kagent"},
		Broker:     "workspace-manager", AgentNamespace: "kagent",
	})
	require.NoError(t, err)
	tools := api.NewMCPServer(api.Config{
		Namespace:     namespace,
		Kube:          &k8s.Clients{Dynamic: objects},
		Organizations: organizations,
		Providers:     []provider.Instance{{Name: "github"}},
		GitHub:        github,
		Elicitor:      elicitor,
		Authorizer:    authorizer,
	}, "test")
	srv, err := New(Config{OAuth: &config, GitHub: github}, tools, quiet())
	require.NoError(t, err)
	t.Cleanup(func() { srv.oauth.shutdown(context.WithoutCancel(t.Context())) })
	httpServer := httptest.NewServer(srv.Handler())
	t.Cleanup(httpServer.Close)

	member := idp.idToken(t, []string{"agent-platform"})
	viewer := idp.callerIDToken(t, []string{"agent-platform"}, "sub-viewer", "viewer@lab.local", "platform-viewers")
	t.Run("legacy caller keeps its URL capability", func(t *testing.T) {
		post := func(token, session, body string) (int, string, string) {
			t.Helper()
			request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, httpServer.URL+"/mcp", strings.NewReader(body))
			require.NoError(t, err)
			request.Header.Set("Authorization", "Bearer "+token)
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Accept", "application/json, text/event-stream")
			if session != "" {
				request.Header.Set(mcp.HeaderProtocolVersion, "2025-11-25")
				request.Header.Set("Mcp-Session-Id", session)
			}
			response, err := httpServer.Client().Do(request)
			require.NoError(t, err)
			defer func() { _ = response.Body.Close() }()
			data, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			return response.StatusCode, response.Header.Get("Mcp-Session-Id"), string(data)
		}
		status, session, body := post(member, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{"elicitation":{"url":{}}},"clientInfo":{"name":"test","version":"1"}}}`)
		require.Equal(t, http.StatusOK, status, body)
		require.NotEmpty(t, session)
		status, _, body = post(member, session, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
		require.Equal(t, http.StatusAccepted, status, body)
		const call = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_owners","arguments":{"organization":"private","provider":"github"}}}`
		status, _, body = post(member, session, call)
		require.Equal(t, http.StatusOK, status, body)
		require.Contains(t, body, `"code":-32042`)
		require.Contains(t, body, "/connect/github?")
		status, _, body = post(viewer, session, call)
		require.Equal(t, http.StatusNotFound, status, body)
	})
	for _, test := range []struct {
		name        string
		token       string
		tool        string
		arguments   map[string]any
		supportURL  bool
		message     string
		elicitation bool
	}{
		{name: "member with URL mode", token: member, supportURL: true, elicitation: true},
		{name: "member without URL mode", token: member, message: "Connect GitHub"},
		{name: "viewer cannot list owners", token: viewer, supportURL: true, message: "permission denied"},
		{name: "viewer cannot authorize another organization's workspace", token: viewer, tool: "authorize_workspace", arguments: map[string]any{"workspace": "private-fixture"}, supportURL: true, message: "forbidden"},
	} {
		t.Run(test.name, func(t *testing.T) {
			capabilities := mcp.ClientCapabilities{}
			if test.supportURL {
				capabilities.Elicitation = &mcp.ElicitationCapability{URL: &struct{}{}}
			}
			tool, arguments := test.tool, test.arguments
			if tool == "" {
				tool = "list_owners"
				arguments = map[string]any{"organization": "private", "provider": "github"}
			}
			payload, err := json.Marshal(map[string]any{
				"jsonrpc": "2.0", "id": 1, "method": "tools/call",
				"params": map[string]any{
					"name": tool, "arguments": arguments,
					"_meta": map[string]any{
						mcp.MetaKeyProtocolVersion:    "2026-07-28",
						mcp.MetaKeyClientInfo:         mcp.Implementation{Name: "wire-test", Version: "1"},
						mcp.MetaKeyClientCapabilities: capabilities,
					},
				},
			})
			require.NoError(t, err)
			request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, httpServer.URL+"/mcp", strings.NewReader(string(payload)))
			require.NoError(t, err)
			request.Header.Set("Authorization", "Bearer "+test.token)
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Accept", "application/json, text/event-stream")
			request.Header.Set(mcp.HeaderProtocolVersion, "2026-07-28")
			request.Header.Set(mcp.HeaderMethod, "tools/call")
			request.Header.Set(mcp.HeaderName, tool)
			response, err := httpServer.Client().Do(request)
			require.NoError(t, err)
			defer func() { _ = response.Body.Close() }()
			require.Equal(t, http.StatusOK, response.StatusCode)
			var body struct{ Result json.RawMessage }
			require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
			if test.elicitation {
				require.Contains(t, string(body.Result), `"resultType":"input_required"`)
				require.Contains(t, string(body.Result), "/connect/github?")
				return
			}
			require.Contains(t, string(body.Result), `"isError":true`)
			require.Contains(t, string(body.Result), test.message)
			require.NotContains(t, string(body.Result), "/connect/")
			require.NotContains(t, string(body.Result), "requestState")
		})
	}
}
