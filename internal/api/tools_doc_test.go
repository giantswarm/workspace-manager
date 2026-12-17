package api

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/giantswarm/mcp-toolkit/tooldesc"

	"github.com/giantswarm/mcp-toolkit/k8s"
	tooldescmcpgo "github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"
	"github.com/giantswarm/mcp-toolkit/tooldesc/tooldesctest"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"

	"github.com/giantswarm/workspace-manager/internal/authorize"
	"github.com/giantswarm/workspace-manager/internal/provider"
)

type noSecrets struct{}

func (noSecrets) Value(context.Context, provider.SecretRef) ([]byte, error) { return nil, nil }

// docsServer registers every tool; the descriptions need none of the
// clients.
var docsServer = sync.OnceValue(func() *mcpserver.MCPServer {
	return NewMCPServer(Config{
		Kube:       &k8s.Clients{Dynamic: dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), Clientset: k8sfake.NewClientset()},
		Providers:  []provider.Instance{{Name: "github", KindName: "github"}},
		Secrets:    noSecrets{},
		Authorizer: &authorize.Authorizer{},
	}, "docs")
})

// TestToolsDocIsCurrent keeps docs/tools.md — every tool's description and
// input schema as a model reads them — equal to the registered tools.
// TOOLS_DOC_UPDATE=1 rewrites the file (`make tools-doc`).
func TestToolsDocIsCurrent(t *testing.T) {
	page, err := tooldescmcpgo.RenderServerDoc(docsServer(), "# The tools\n\nGenerated from the registered tools (`make tools-doc`), with every tool registered; through muster every tool is `x_<server>_<name>`. "+
		"`list_providers` is registered only with provider instances, `list_owners` only with provider instances and the kube clients, `list_repositories` and `preview_workspace` only with provider instances and their Secrets, "+
		"`authorize_workspace` only with a grant signing key.")
	require.NoError(t, err)
	tooldesctest.AssertDocFile(t, "../../docs/tools.md", page)
}

// TestToolDescriptionBudgets holds the registered descriptions to the
// budget of giantswarm/giantswarm#38592.
func TestToolDescriptionBudgets(t *testing.T) {
	require.NoError(t, tooldescmcpgo.CheckServer(docsServer(), tooldesc.DefaultBudget))
}

// TestUpdateWorkspaceETagIsOptional: a client that sends no etag, as the
// portal before its move, is still served.
func TestUpdateWorkspaceETagIsOptional(t *testing.T) {
	tool := docsServer().GetTool("update_workspace")
	require.NotNil(t, tool)
	raw, err := json.Marshal(tool.Tool)
	require.NoError(t, err)
	var listed struct {
		InputSchema struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		} `json:"inputSchema"`
	}
	require.NoError(t, json.Unmarshal(raw, &listed))
	schema := listed.InputSchema
	require.Contains(t, schema.Properties, "etag")
	var etag struct {
		Type string `json:"type"`
	}
	require.NoError(t, json.Unmarshal(schema.Properties["etag"], &etag))
	require.Equal(t, "string", etag.Type)
	require.NotContains(t, schema.Required, "etag")
	require.NotContains(t, schema.Required, "resourceVersion")
}

// TestReadOnlyToolsAreNotDestructive: a read-only tool says so in full, or
// mcp-go's defaults report it destructive and not idempotent.
func TestReadOnlyToolsAreNotDestructive(t *testing.T) {
	for _, st := range docsServer().ListTools() {
		a := st.Tool.Annotations
		if a.ReadOnlyHint == nil || !*a.ReadOnlyHint {
			continue
		}
		require.Equal(t, mcp.ToBoolPtr(false), a.DestructiveHint, "%s is read-only but reported destructive", st.Tool.Name)
		require.Equal(t, mcp.ToBoolPtr(true), a.IdempotentHint, "%s is read-only but not reported idempotent", st.Tool.Name)
	}
}

func TestToolConventions(t *testing.T) {
	err := tooldescmcpgo.CheckServerConventions(docsServer(), tooldesc.Conventions{})
	require.Error(t, err)
	require.ElementsMatch(t, []string{
		"list_repositories: convention: argument page pages another way: use limit and cursor",
		"list_repositories: convention: argument pageSize pages another way: use limit and cursor",
		"preview_workspace: convention: argument page pages another way: use limit and cursor",
		"preview_workspace: convention: argument pageSize pages another way: use limit and cursor",
	}, strings.Split(err.Error(), "\n"))
}
