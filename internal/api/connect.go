package api

import (
	"context"
	"errors"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/thirdparty"
	"github.com/giantswarm/mcp-toolkit/urlelicitation"
	urlelicitationmcpgo "github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	githubgrants "github.com/giantswarm/workspace-manager/internal/provider/github/grants"
)

type URLElicitor = urlelicitationmcpgo.Elicitor[*providers.UserInfo]

const githubConnect = "github-connect"

func connectRetry(elicitor *URLElicitor) mcpserver.ToolHandlerMiddleware {
	return func(next mcpserver.ToolHandlerFunc) mcpserver.ToolHandlerFunc {
		return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			user, ok := handler.UserInfoFromContext(ctx)
			if elicitor != nil && ok && request.Params.RequestState != "" {
				answer, err := elicitor.Result(ctx, request, user)
				if err != nil {
					return nil, err
				}
				if answer != nil && answer.Key == githubConnect {
					if answer.Action != mcp.ElicitationResponseActionAccept {
						return mcp.NewToolResultError("GitHub connection was not accepted."), nil
					}
					ctx = githubgrants.WithAccepted(ctx)
				}
			}
			return next(ctx, request)
		}
	}
}

func providerError(ctx context.Context, request mcp.CallToolRequest, elicitor *URLElicitor, operation string, err error) (*mcp.CallToolResult, error) {
	var required *thirdparty.AuthorizationRequiredError
	if errors.As(err, &required) {
		user, ok := handler.UserInfoFromContext(ctx)
		if !ok || elicitor == nil || required.ConnectURL == "" {
			return mcp.NewToolResultError("GitHub authorization is required."), nil
		}
		return elicitor.Elicit(ctx, request, user, urlelicitation.URLParams{
			Key: githubConnect, URL: required.ConnectURL,
			Message: "Connect GitHub to let workspace-manager check repository access as you.",
		}, nil)
	}
	if errors.Is(err, githubgrants.ErrUnverifiedCaller) {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultError(operation + ": provider authorization or access check failed"), nil
}
