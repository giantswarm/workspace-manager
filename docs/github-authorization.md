# GitHub authorization

Workspace-manager can use its own GitHub App to check the caller's repository
access. Configure one GitHub.com provider instance:

    github:
      oauth:
        client:
          providerName: github
          id: <GitHub App client ID>
          secretKeyRef:
            name: workspace-manager-github-app
            key: clientSecret

Use an HTTPS API URL for deployments that send GitHub credentials, including
GitHub Enterprise Server instances used for repository discovery or mirroring.

Use the release's OAuth issuer for the GitHub App's callback URL at
`/connect/<providerName>/callback`, `/connect/github/callback` for the
provider instance `github`. The callback URL stays when the instance moves to
another App; each person's grant is bound to the client ID it was issued to,
so after such a move people authorize the new App once.
Enable the release's authorization server and register its Dex callback
(`/oauth/callback` by default). Route the workspace-manager connect endpoints
on the issuer so the browser can complete sign-in. Keep the grants in Valkey
(`oauth.storage.type: valkey`) for replica sharing and persistence. Configure
a dedicated key prefix, ACL user, and encryption key for the release. Allow workspace-manager to reach Valkey through the release's
NetworkPolicy.

When a tool requires a GitHub grant, use a client that supports MCP URL
elicitation to complete the browser flow. The server still accepts a GitHub
access token from muster during the migration. Removing that exception is
tracked in [workspace-manager #247](https://github.com/giantswarm/workspace-manager/issues/247).
Workspace mirroring and Session Git use their own credentials.

MCP 2025-11-25 clients declare URL mode when they open a session. Route their
requests to the replica that opened the session, or run one replica.
MCP 2026-07-28 requests are stateless.

## Deployment upgrade and recovery

Inventory each installation's workspace Organizations, forge instances, and
callers of the MCP endpoint. A Workspace records its Organization and the
forge owner of each repository. GitHub user grants bind to the verified
identity issuer and subject. Preserve the Workspace resources, claims, and
the release's OAuth issuer, encryption key, and Valkey key prefix across an
in-place upgrade. Record any installation-specific identity mapping before
changing it. The existing kagent Session admission contract uses the
caller's verified email in the signed workspace grant.

On Agent Platform, reconcile one installation with the released connectivity
chart and Workspace Manager together. Confirm the GitHub App callback and
Dex client are ready before the first consent. Keep the compatible muster
grant path enabled during the overlap release.

For recovery, restore the previous chart and its OAuth, Valkey, and provider
references through the installation's GitOps configuration. Preserve the
existing workspace volumes and Secrets. Repeat an authenticated workspace
call through muster after Flux reports Ready. If the upgrade changed the
identity issuer, subject, or GitHub App registration, the caller must
complete consent for that identity and App.

## Rollout checks

During the overlap, exercise an authenticated workspace call with an existing
muster grant and another call using workspace-manager's own grant with no
forwarded forge token. Run a private Git push dry run from a workspace Session
after the Session credential has refreshed, and confirm the dry run created no
remote branch. Check that an authenticated viewer outside the workspace's
Organization is refused, and that a caller without URL elicitation support
receives a refusal without a connect URL.

On the kagent 2.0 line, exercise an authenticated GitHub call from a Session
without a workspace when its egress policy allows GitHub. Start another Session
with a valid workspace grant and a policy that denies GitHub. Its volume must
mount and the GitHub request must be denied. Repeat after omitting the
`providers` claim in workspace grants, including resume of an upgraded
Session. [The repin tracks these platform changes and rollout.](https://github.com/giantswarm/giantswarm/issues/39525)
