# GitHub authorization

Workspace-manager can use its own GitHub App to check the caller's repository
access. Configure one GitHub.com provider instance:

    githubOAuth:
      provider: github
      clientID: <GitHub App client ID>
      clientSecretRef:
        name: workspace-manager-github-app
        key: clientSecret

Use the release's OAuth issuer for the GitHub App's callback URL at
`/connect/github-<clientID>/callback`, using the configured client ID.
Enable the release's authorization server and register its Dex callback
(`/oauth/callback` by default). Route the workspace-manager connect endpoints
on the issuer so the browser can complete sign-in. Use the shared OAuth
layout with Valkey for replica sharing and persistence. Configure a dedicated
key prefix, ACL user, and encryption key for the release. Allow workspace-manager to reach Valkey through the release's
NetworkPolicy.

When a tool requires a GitHub grant, use a client that supports MCP URL
elicitation to complete the browser flow. The previous muster grant remains a
fallback during migration. Workspace mirroring and Session Git use their
existing credentials.

## Rollout checks

During the overlap, exercise an authenticated workspace call with an existing
muster grant and another call using workspace-manager's own grant with no
forwarded forge token. Run a private Git push dry run from a workspace Session
after the Session credential has refreshed, and confirm the dry run created no
remote branch.

On the kagent 2.0 line, exercise an authenticated GitHub call from a Session
without a workspace when its egress policy allows GitHub. Start another Session
with a valid workspace grant and a policy that denies GitHub. Its volume must
mount and the GitHub request must be denied. Repeat after omitting the
`providers` claim in workspace grants, including resume of an upgraded
Session. [The repin tracks these platform changes and rollout.](https://github.com/giantswarm/giantswarm/issues/39525)
