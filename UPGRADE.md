# Upgrade notes

What an operator has to do or decide when upgrading, newest first. The
release notes on GitHub list every change; this file covers the actions.

A section is headed with the version that ships it (`## 0.17.0 — <title>`).
A pull request that adds notes heads them `## Next — <title>`; the release
renames each `Next` to its version.

## Next — kagent 2.0, and a directory lives as long as its Session

The manager lists Sessions on `kagent.api.v1` and matches them to a workspace
by their volume. Only Giant Swarm's kagent 2.0 (giantswarm/kagent-upstream)
serves both.

- **Upgrade together with kagent 2.0.** Against Giant Swarm's kagent 1.x every
  listing fails: no session directory is deleted, `SessionsCleanedUp` reads
  `KagentUnavailable`, and a deleted workspace keeps its volume until kagent
  2.0 answers.
- **Never point it at an upstream kagent.** Its Sessions name no volume, so
  the directories of live Sessions would count as deleted ones and go.
- **Check kagent's idle TTL.** A listed Session's directory no longer goes a
  window after its last turn; it stays until kagent deletes the Session.
  `config.sessions.idleTtl` in kagent's chart is now the only limit, and `0s`
  keeps every directory until its Session is deleted by hand.
- **Rename the cleanup window.** It applies only to a directory whose Session
  kagent does not know. The schema refuses the old key.

  | Old | New |
  |---|---|
  | `sessions.cleanupAfter` | `sessions.unknownTtl` |
  | `--sessions-cleanup-after` | `--sessions-unknown-ttl` |
  | `WORKSPACE_MANAGER_SESSIONS_CLEANUP_AFTER` | `WORKSPACE_MANAGER_SESSIONS_UNKNOWN_TTL` |

- **`lastTurn` is gone** from `status.sessions[]` and from `get_workspace`'s
  `sessionDirectories`. `cleanupTime` is set only with `unknown: true`.
- **Read the new field names.** The old ones are still written, and go in a
  later release.

  | Where | Old | New |
  |---|---|---|
  | Workspace | `status.sessions[]` | `status.sessionDirectories[]` |
  | Workspace, `get_workspace` | `session` | `sessionId` |
  | Workspace, `get_workspace` | `cleanupAfter` | `cleanupTime` |

## Next — the GitHub callback takes the provider name

The GitHub connect flow and its callback move from
`/connect/github-<client ID>` to `/connect/<providerName>`, the name in
`github.oauth.client.providerName`.

- **Register the new callback** on the GitHub App before upgrading:
  `<issuer>/connect/<providerName>/callback`, for example
  `https://workspace-manager.<domain>/connect/github/callback`. Remove the
  `github-<client ID>` callback once no release serves it.
- **Route the new path.** The agent-platform chart routes both paths from
  giantswarm/agent-platform#1741 on; a hand-written route needs the new one.
- **People authorize once more.** Grants stored under the old name are not
  read. A grant is now bound to the client ID it was issued to, so moving the
  instance to another App later keeps the callback and asks people to
  authorize the new App.

## Next — the OAuth storage moves to `oauth.storage`

The OAuth state store is helm-mcp-lib's `oauth.storage`: it holds the people's
GitHub grants (`github.oauth`) as well as the authorization server's state.
The old key is refused by the schema; move it before upgrading.

| Old | New |
|---|---|
| `oauth.authorizationServer.storage` | `oauth.storage` |

- **GitHub grants need Valkey to last.** With `github.oauth.client.id` set,
  `oauth.storage.type: memory` loses every grant on restart, and people
  authorize the GitHub App again. Set `type: valkey` with its own `username`,
  `keyPrefix` and `password.secretKeyRef`; more than one replica requires it.

## 0.17.18 — two replicas with a PodDisruptionBudget

- **Two replicas.** `replicaCount` defaults to 2 (was 1), spread across nodes
  (`spread`), with a PodDisruptionBudget (`podDisruptionBudget`) that keeps
  one serving through a node drain. A release that sets `replicaCount` keeps
  its value; with one replica no budget is rendered.
- **Direct sign-in needs one replica.** The authorization server
  (`oauth.authorizationServer.enabled`) keeps registered clients, sign-in
  state and tokens in one replica's memory. Where MCP clients sign in to
  workspace-manager directly, not through muster, set `replicaCount: 1`.
  Calls through muster carry forwarded Dex tokens and need nothing.

## 0.17.0 — the shared MCP library and chart values on model-manager's layout

The chart takes the value names of the other MCP servers. The old names keep
working, deprecated; an installation that sets only old names renders the same
manifests. The install notes list each old name a release sets. Move to the
new names before the release that removes the old ones.

| Old | New |
|---|---|
| `oauth.baseURL` | `oauth.authorizationServer.issuer` |
| `oauth.dex.issuerURL` | `oauth.authorizationServer.upstream.issuer` |
| `oauth.dex.clientID` | `oauth.authorizationServer.upstream.client.id` |
| `oauth.dex.clientSecret`, `oauth.existingSecret` | `oauth.authorizationServer.upstream.client.secretKeyRef` |
| `oauth.dex.caSecret` | `oauth.authorizationServer.upstream.certificateAuthority.secretKeyRef` |
| `oauth.trustedAudiences` | the `audiences` of an `oauth.resourceServer.trustedIssuers` entry |
| `oauth.sso.allowPrivateIPJWKSHosts` | the `allowPrivateIPJWKSHosts` of an `oauth.resourceServer.trustedIssuers` entry |
| `oauth.allowPublicClientRegistration` | nothing: MCP clients register with client ID metadata documents |
| `oauth.dex.allowPrivateURLs`, `oauth.sso.allowPrivateIPs` | nothing: they have no effect |
| `networkPolicy.ingressNamespaces` | `networkPolicy.gatewayPeers` |
| `networkPolicy.metricsNamespaces` | `networkPolicy.metricsPeers` |

- **NetworkPolicy peers.** With `networkPolicy.enabled`, the MCP port admits
  `networkPolicy.gatewayPeers` (default: muster and agentgateway in the
  release namespace) and, with `grant.signingKey`, the kagent controller in
  `kagent.namespace`, instead of every pod in the release namespace. The
  metrics port admits `networkPolicy.metricsPeers` (default: kube-system's
  `alloy-metrics`) instead of all of kube-system. A gateway that routes the
  public key set or another caller goes in `gatewayPeers`; the deprecated
  namespace lists still add whole namespaces. The policy stays off by default.
- **ServiceMonitor tenant.** `serviceMonitor.labels` defaults to
  `observability.giantswarm.io/tenant: giantswarm`, so the scrape lands in a
  Mimir tenant. Set `labels` to route it elsewhere.
- **Authorization server settings.** `oauth.authorizationServer` takes
  model-manager's `dynamicClientRegistration` (`enabled`,
  `initialAccessToken.secretKeyRef`), `clientIDMetadataDocuments.enabled`,
  `storage.type` and `upstream.type`, and `oauth.resourceServer` takes
  `requireResourceAccessTokens`. The defaults keep today's behaviour and
  render nothing.

- **Trusted issuers and a private Dex.** With only `oauth.trustedAudiences`,
  the Dex issuer host may resolve to a private address for its JWKS. A
  `trustedIssuers` entry gets no such allowance: list a private JWKS host in
  the entry, or every forwarded token is refused with 401. Setting any
  `trustedIssuers` entry replaces `oauth.trustedAudiences`, so list every
  audience the installation needs, `muster.mcpServer.auth.requiredAudiences`
  included.

  ```yaml
  oauth:
    resourceServer:
      trustedIssuers:
        - issuer: https://dex.example.internal
          jwksURI: https://dex.example.internal/keys
          audiences: [dex-k8s-authenticator]
          acceptedTypHeaders: ["", JWT]
          openIDProvider: true
          allowPrivateIPJWKSHosts: [dex.example.internal]
  ```

- **No authorization server of its own.** When every caller brings a token from
  a trusted issuer, as muster does by forwarding the person's ID token, set
  `oauth.authorizationServer.enabled: false` and list that issuer in
  `oauth.resourceServer.authorizationServers`. The Dex client and its secret
  are then not needed. `oauth.authorizationServer.issuer` stays set: it is the
  server's public URL and the issuer of the workspace grants.
- **Binary configuration.** Outside the chart, mcp-oauth's `OAUTH_*` variables
  configure OAuth (`OAUTH_ISSUER`, `OAUTH_DEX_ISSUER_URL`,
  `OAUTH_DEX_CLIENT_ID`, `OAUTH_DEX_CLIENT_SECRET`, …). The earlier flags and
  their variables (`--oauth-base-url`, `--dex-*`, `--oauth-trusted-audiences`,
  `--sso-allow-private-ip-jwks-hosts`, `--allow-public-client-registration`)
  keep working, log the variable that replaces them, and lose to an `OAUTH_*`
  variable.
- **Stateless endpoint.** `/mcp` hands out no `Mcp-Session-Id`; any replica
  answers any request.
- **Browser and proxy access.** `/mcp` refuses cross-origin browser requests
  and, on a loopback listener, a foreign `Host`. A proxy in the same pod that
  keeps the public host needs `mcp.allowedHosts`; a web application on another
  origin needs `mcp.allowedOrigins`.
