package api

import (
	"context"
	"errors"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/thirdparty"
	urlelicitationmcpgo "github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	githubgrants "github.com/giantswarm/workspace-manager/internal/provider/github/grants"
)

type URLElicitor = urlelicitationmcpgo.Elicitor[*providers.UserInfo]

const githubConnect = "github-connect"

func connectGitHub(elicitor *URLElicitor) mcpserver.ToolHandlerMiddleware {
	middleware := urlelicitationmcpgo.URLElicitationRequiredMiddleware(elicitor, githubConnect, handler.UserInfoFromContext,
		func(err error) (string, string, bool) {
			required, ok := errors.AsType[*thirdparty.AuthorizationRequiredError](err)
			if !ok {
				return "", "", false
			}
			return "Connect GitHub to let workspace-manager check repository access as you.", required.ConnectURL, true
		})
	return func(next mcpserver.ToolHandlerFunc) mcpserver.ToolHandlerFunc {
		return middleware(func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if answer, ok := urlelicitationmcpgo.ElicitationResultFromContext(ctx); ok && answer.Key == githubConnect {
				ctx = githubgrants.WithAccepted(ctx)
			}
			return next(ctx, request)
		})
	}
}

func providerError(ctx context.Context, elicitor *URLElicitor, operation string, err error) (*mcp.CallToolResult, error) {
	if required, isRequired := errors.AsType[*thirdparty.AuthorizationRequiredError](err); isRequired {
		user, ok := handler.UserInfoFromContext(ctx)
		if !ok || user == nil || elicitor == nil || required.ConnectURL == "" {
			return mcp.NewToolResultError("GitHub authorization is required."), nil
		}
		return nil, err
	}
	if errors.Is(err, githubgrants.ErrUnverifiedCaller) {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultError(operation + ": provider authorization or access check failed"), nil
}
