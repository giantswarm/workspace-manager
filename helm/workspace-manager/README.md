# workspace-manager

CIMD is enabled by default. DCR is deprecated by MCP 2026-07-28 and remains a
compatibility fallback; see the [OAuth registration guide](../../docs/oauth-client-registration.md).

Manages the Agent Platform's workspaces, the sources agent sessions work on and their provider sign-ins, as one MCP server behind muster

**Homepage:** <https://github.com/giantswarm/workspace-manager>

## Source Code

* <https://github.com/giantswarm/workspace-manager>

## Requirements

| Repository | Name | Version |
|------------|------|---------|
| oci://gsoci.azurecr.io/charts/giantswarm | helm-mcp-lib | 0.14.2 |

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| replicaCount | int | `2` | Number of replicas. Two keep the Service answering while one pod is evicted or its node drained. The server keeps no MCP session state (a session begun on one replica continues on another) and one replica at a time runs the controller. Its own OAuth flow (a client that signs in to it directly) keeps the registered clients, the sign-in state and the issued tokens in one replica's memory, so such a client needs one replica; muster's forwarded Dex tokens are validated by every replica. |
| podDisruptionBudget.enabled | bool | `true` | Render a PodDisruptionBudget, so a voluntary disruption (a node drain, Karpenter's consolidation) evicts one pod at a time. Not rendered with one replica, whose budget would refuse every eviction and hold the drain. |
| podDisruptionBudget.minAvailable | int | `1` | Pods that stay available during a voluntary disruption. |
| spread.enabled | bool | `true` | Spread the replicas across `topologyKeys` with a topology spread constraint per key. |
| spread.topologyKeys | list | `["kubernetes.io/hostname"]` | Node labels to spread across. Add `topology.kubernetes.io/zone` on a multi-zone node pool. |
| spread.whenUnsatisfiable | string | `"ScheduleAnyway"` | `ScheduleAnyway` prefers the spread and still schedules both replicas on a single node; `DoNotSchedule` leaves a pod pending instead. |
| revisionHistoryLimit | int | `3` | Number of old ReplicaSets retained for rollback. |
| image.registry | string | `"gsoci.azurecr.io"` | Image registry. |
| image.repository | string | `"giantswarm/workspace-manager"` | Image repository. |
| image.pullPolicy | string | `"IfNotPresent"` | Image pull policy. |
| image.tag | string | `""` | Image tag. Defaults to the chart appVersion. |
| imagePullSecrets | list | `[]` | Image pull secrets. |
| nameOverride | string | `""` | Override the chart name. |
| fullnameOverride | string | `""` | Override the fully qualified release name. |
| global | object | `{}` |  |
| workspaces.namespace | string | `"kagent"` | Namespace the workspaces and everything they own live in: the namespace kagent runs its sessions in. The manager's Role (`rbac.create`) is rendered here. |
| storage.storageClassName | string | `""` | The read-write-many StorageClass every workspace's volume is claimed from (the PersistentVolumeClaim's `spec.storageClassName`, access mode ReadWriteMany): bare mirrors and a directory per Session, used by git, so the class keeps POSIX semantics (file modes, symbolic links): Amazon EFS, Azure Files over NFS, an NFS server. A cluster rarely has such a class by default, and the manager never falls back to the cluster's default class: empty, no volume is claimed and every Workspace's `VolumeClaimed` condition names this value. Passed to `serve` as its `storage-class` flag. |
| storage.sizing.factor | string | `"1.5"` | What a repository not yet mirrored counts: this multiplier, at least 1, of the size its provider reports (a number or a string, `"1.5"`). Measured on Amazon EFS and Azure Files (agentlab `workspaces-measure`): 1.07 to 1.09 for a 40 MiB repository, 1.29 to 1.46 for a 0.7 MiB one, 1.97 for a 0.5 MiB one, where a fixed mirror overhead of about 0.5 MiB dominates and the headroom absorbs it; 1.5 covers them. Passed to `serve` as its `sizing-factor` flag. |
| storage.sizing.headroom | string | `"4Gi"` | The least headroom over the need, a Kubernetes quantity. Measured: a Session's directory holds 1.5 MiB (a small Go repository) to 19 MiB (a 40 MiB one) before any build output, so 4Gi, or half the need, is ample. Azure Files provisions at least 32 GiB per share, which absorbs it below about 21 GiB of need; a workspace's `spec.sizing.minimum` changes that. Passed to `serve` as its `sizing-headroom` flag. |
| storage.sizing.headroomShare | string | `"0.5"` | The headroom as a share of the need, `0.5` for half of it, the larger of it and `headroom` applying (a number or a string). Passed to `serve` as its `sizing-headroom-share` flag. |
| storage.sizing.maxSize | string | `""` | Ceiling of the size, a Kubernetes quantity: a sync cycle that would pass it fails, naming the size it needs, and keeps the mirrors it has. Empty sets none. Passed to `serve` as its `sizing-max-size` flag. |
| sync.cycle | string | `"10m"` | How often the controller reconciles every Workspace without an event, and how long after a failed sync cycle it tries again, a Go duration (`10m`, `1h`): a claim deleted out from under a Workspace is made again by then. Nothing syncs on a schedule: a Workspace syncs after every change, on `sync_workspace`, and when a Session starts on it past `refreshAfter`. Passed to `serve` as its `sync-cycle` flag. |
| sync.refreshAfter | string | `"1h"` | The refresh threshold, a Go duration: `authorize_workspace` requests a sync of a Workspace whose last sync is older, without the Session waiting for it. The requested sync lists the provider anew, never from the minute-long listing cache, so the value has no floor. Measured: a no-op cycle takes 4.6 to 5.2 s and a changed one 12 to 17 s on both drivers, the Session's own fetch 2 to 5 s, so an hour keeps a Workspace current at no noticeable cost. Passed to `serve` as its `sync-refresh-after` flag. |
| sync.job.activeDeadlineSeconds | int | `7200` | How long a sync may run before it fails, in seconds: two hours. |
| sync.job.ttlSecondsAfterFinished | int | `86400` | How long a finished Job and its pod stay for inspection, in seconds: a day. The controller reads the result from the manifest ConfigMap, so a Job gone earlier still counts. |
| sync.job.parallel | int | `4` | Clones and fetches run at once by one sync. |
| sync.job.podLabels | object | `{}` | Labels on the sync pod, beside the chart's. |
| sync.job.podAnnotations | object | `{}` | Annotations on the sync pod. |
| sync.job.resources | object | `{"limits":{"cpu":"2","ephemeral-storage":"4Gi","memory":"2Gi"},"requests":{"cpu":"100m","ephemeral-storage":"1Gi","memory":"256Mi"}}` | The sync container's resources: git clones and repacks in memory and under `/tmp`, an emptyDir. |
| sessions.unknownTtl | string | `"336h"` | How long a session directory whose Session kagent does not know outlives the sync that first found it, a Go duration (`336h` is 14 days). A listed Session's directory stays as long as kagent lists the Session, and goes at once when the Session is deleted in kagent (see `poll`). The sync Job cleans up, from the Sessions kagent lists (`kagent.address`). Passed to `serve` as its `sessions-unknown-ttl` flag. |
| sessions.poll | string | `"30s"` | How often the manager lists kagent's Sessions for one deleted since the last sync, a Go duration: its directory then goes at once, in a sync Job that fetches nothing. One listing serves every workspace; only a workspace with session directories looks. The regular sync cleans up too, and catches what this misses. Passed to `serve` as its `sessions-poll` flag. |
| kagent.address | string | `""` | The kagent controller's gRPC API, `grpc://host:port` (in-cluster h2c) or `grpcs://host[:port]`, which the controller lists the Sessions from (`SessionService/ListSessions` over all creators) for the session directories' cleanup. Empty cleans up no session directory, and a deleted workspace keeps its volume. Passed to `serve` as its `kagent-address` flag. |
| kagent.tokenAudience | string | `"kagent"` | The audience of the projected ServiceAccount token the manager calls kagent with, mounted only with `address`. |
| kagent.certificateAuthority.clusterTrustBundle.name | string | `""` | The bundle by its name; not with `signerName`. |
| kagent.certificateAuthority.clusterTrustBundle.signerName | string | `""` | Every bundle of this signer that `labelSelector` matches. |
| kagent.certificateAuthority.clusterTrustBundle.labelSelector | object | `{}` | Label selector of the signer's bundles, required with `signerName` (Kubernetes selects none without it). |
| kagent.namespace | string | `"kagent"` | The namespace kagent's API runs in, which the NetworkPolicy lets the manager reach with `address`. |
| kagent.port | int | `8083` | The port kagent's API listens on, which the NetworkPolicy lets the manager reach with `address`. |
| crds.install | bool | `true` | Install the `Workspace` CRD (`workspaces.workspace-manager.giantswarm.io`). Kept on uninstall, so removing the chart never deletes a workspace. |
| organizations | object | `{}` | The Organizations whose members manage workspaces, each with its members: a caller whose forwarded identity carries any of an Organization's `memberGroups`, or whose verified email (the identity provider's `email_verified`) is one of its `memberEmails` or ends in `@` one of its `memberDomains` (no subdomain), reads and writes its workspaces, nobody else does. An identity provider that sends no groups claim (Google) admits by email or domain only. Each Organization names at least one member of any kind; one not listed has no members. Members are bound to nothing in `workspaces.namespace`; the manager writes as its ServiceAccount. For example `{giantswarm: {memberGroups: [giantswarm-ad:developers], memberDomains: [giantswarm.io]}}`. |
| providers | list | `[]` | The installation's workspace providers, several at once: each a unique `name` (a DNS label: the name workspaces refer to), a `kind` and the kind's `values`. A duplicate name, an unknown kind or invalid values fail the server's start with a message naming the instance. Kind `github` (github.com or a GitHub Enterprise Server) takes `url` (default `https://github.com`), `apiURL` (derived from `url`), `app.id` and `app.privateKey`; a Secret reference is `{name, key}` of a Secret in the release namespace, e.g. `{name: github, kind: github, values: {app: {id: "123", privateKey: {name: github-agents-app, key: private-key}}}}`. Kind `gitlab` (gitlab.com or a self-managed GitLab) takes `url` (default `https://gitlab.com`, the git host), `apiURL` (default `<url>/api/v4`) and `token` (a group access token with `read_api` and `read_repository`, the sync's); a source's owner is a top-level group, its sub-groups' projects included and named by their path below it with `~` for `/` (`team~api`), or a user. A person's token for a provider is muster's grant of its App (`muster.mcpServer.auth.providerApps`), never the manager's: no provider takes an OAuth client here. |
| signin | object | `{}` | Retired with the manager's own sign-in, which moved to muster: accepted and ignored, so a parent chart that still forwards its sign-in keys installs. Nothing renders from it. |
| tokenExchange | object | `{}` | Retired with the token exchange `POST /token`: the person's provider token is muster's grant. Accepted and ignored; nothing renders from it. |
| grant.signingKey | object | `{"key":"","name":""}` | The key the workspace grant a Session carries is signed with (the grant `authorize_workspace` returns): `{name, key}` of a Secret in the release namespace whose entry is a PEM private key, EC P-256 or P-384 or RSA of at least 2048 bits, read at start (a missing or unusable key fails it); the chart never renders it. Every other entry of the Secret holding such a key is published beside it at `/.well-known/jwks.json`, so a key rotates by adding the next one to the Secret, pointing `key` at it and removing the old one once its last grant expired. Empty serves no `authorize_workspace` and no JWKS. Needs `providers` and `oauth.enabled`. |
| grant.ttl | string | `"5m"` | How long a grant is valid, a Go duration: the time a surface has to pass it to agent-manager's `start_session`. |
| grant.audience | string | `"kagent"` | The grant's audience: the one kagent's Session admission requires. |
| grant.broker | string | `"workspace-manager"` | The token broker the egress gateway fetches the person's token from, as kagent's Session admission knows it: every provider host of a grant names it. |
| grant.agentNamespace | string | `"kagent"` | The namespace whose Agents may start a Session with a grant, its `agent_namespace`: kagent's Session admission refuses one on an Agent elsewhere. Required with `signingKey`. |
| mcp.path | string | `"/mcp"` | MCP endpoint path. |
| mcp.allowedHosts | list | `[]` | Host header values the MCP endpoint accepts besides loopback (`MCP_ALLOWED_HOSTS`): the public host name, when a proxy in the same pod forwards to a loopback listener and keeps the original `Host`. With any listed, every request's `Host` must be one of them. |
| mcp.allowedOrigins | list | `[]` | Browser origins (`scheme://host[:port]`) the MCP endpoint serves besides its own (`MCP_ALLOWED_ORIGINS`), for a web application on another origin that calls it directly. Cross-origin browser requests are refused otherwise. |
| github.oauth.client.providerName | string | `""` |  |
| github.oauth.client.id | string | `""` |  |
| github.oauth.client.secretKeyRef.name | string | `""` |  |
| github.oauth.client.secretKeyRef.key | string | `"clientSecret"` |  |
| githubOAuth.provider | string | `""` |  |
| githubOAuth.clientID | string | `""` |  |
| githubOAuth.clientSecretRef.name | string | `""` |  |
| githubOAuth.clientSecretRef.key | string | `"clientSecret"` |  |
| oauth.enabled | bool | `false` | Make workspace-manager an OAuth 2.1 resource server (mcp-oauth): the MCP endpoint requires a bearer token Dex issued, and every call carries the caller's identity and Dex token, from which the caller's Organization is checked. muster forwards the session's Dex id_token (its MCPServer registration with `auth.forwardToken`, beside the person's App tokens of `muster.mcpServer.auth.providerApps`); it is validated against Dex's JWKS when its issuer and audience are trusted (`resourceServer.trustedIssuers`, or the deprecated `trustedAudiences`). Off: no caller, so nothing that needs an Organization works; only for a server nothing but a trusted proxy can reach. |
| oauth.encryptionKey | object | `{"secretKeyRef":{"key":"encryption-key","name":""}}` | This server's own encryption key. |
| oauth.storage | object | `{"type":"memory","valkey":{"address":"","keyPrefix":"","password":{"secretKeyRef":{"key":"password","name":""}},"tls":true,"username":""}}` | Where the server keeps its OAuth state (`OAUTH_STORAGE_BACKEND`): the authorization server's registered clients, sign-in state and tokens, and the people's GitHub grants (`github.oauth`). `memory` is one replica's own and lost on restart: a client that signs in to this server directly needs `replicaCount: 1`, and every restart asks people to authorize the GitHub App again. `valkey` shares it across replicas and restarts. |
| oauth.resourceServer.resource | string | `""` | The main protected resource, by its full URL (`OAUTH_RESOURCE`). Empty uses the issuer. |
| oauth.resourceServer.authorizationServers | list | `[]` | Issuer identifiers the resource metadata advertises (`OAUTH_AUTHORIZATION_SERVERS`, RFC 9728 `authorization_servers`): this server's issuer or a trusted issuer. Empty advertises this server's issuer; required with `authorizationServer.enabled` false, since MCP clients find the authorization server here. |
| oauth.resourceServer.additionalResources | list | `[]` | Further protected resources on the main resource's origin, each by its full URL (`OAUTH_ADDITIONAL_RESOURCES`). |
| oauth.resourceServer.trustedIssuers | list | `[]` | The issuers whose JWTs are accepted (`OAUTH_TRUSTED_ISSUERS`). A trust anchor: set it only from the release's own values or a GitOps-managed ConfigMap that only installation administrators write. Each entry: `issuer`, `jwksURI` and `audiences` (required), `subjectClaim` (`sub` or `email`), `acceptedTypHeaders`, `allowedClaims`, `allowPrivateIPJWKSHosts`, `openIDProvider` (true for the provider people sign in with, whose bearers are their ID tokens), and `certificateAuthority` with a `secretKeyRef` or `configMapKeyRef` (`name`, `key`). A Dex on a private address lists its JWKS host in `allowPrivateIPJWKSHosts`. Empty accepts Dex's ID tokens for the deprecated `oauth.trustedAudiences` (`OAUTH_TRUSTED_AUDIENCES`). |
| oauth.resourceServer.requireResourceAccessTokens | bool | `false` | Accept only tokens whose audience names this server's resource (`OAUTH_REQUIRE_RESOURCE_ACCESS_TOKENS`), as MCP requires. Off while the platform forwards ID tokens (giantswarm/giantswarm#39102). |
| oauth.authorizationServer.enabled | bool | `true` | Run the authorization server. Off makes workspace-manager a resource server only (`OAUTH_ENABLE_AUTHORIZATION_SERVER=false`): every token comes from `resourceServer.trustedIssuers`, and no Dex client or secret is needed. |
| oauth.authorizationServer.issuer | string | `""` | Public base URL of this server, the issuer of its tokens, metadata and workspace grants (`OAUTH_ISSUER`; https, or http on loopback). Empty uses the deprecated `oauth.baseURL`, else `https://<fullname>.<global.domain>`. |
| oauth.authorizationServer.openIDProvider | object | `{}` | The OpenID Provider people sign in with, in helm-mcp-lib's layout (`type`, `issuer`, `client`, `scopes`, `connectorID`, `certificateAuthority`). Set, it replaces `upstream` and the deprecated `dex` keys and has the library render the OAuth settings. An empty map uses `upstream`. |
| oauth.authorizationServer.accessTokenFormat | string | `"opaque"` | Format of the access tokens this server issues (`OAUTH_ACCESS_TOKEN_FORMAT`): `opaque`, or `jwt`. |
| oauth.authorizationServer.idPAuthorizationServers | list | `[]` | IdP Authorization Servers whose ID-JAGs this server exchanges for its access tokens (`OAUTH_IDP_AUTHORIZATION_SERVERS`). |
| oauth.authorizationServer.preRegisteredClients | list | `[]` | Confidential clients registered out of band (`OAUTH_PRE_REGISTERED_CLIENTS`). |
| oauth.authorizationServer.endpoints | object | `{"clientConfiguration":false,"introspection":false,"userinfo":false}` | Optional endpoints beside the always served revocation endpoint. |
| oauth.authorizationServer.upstream | object | `{"certificateAuthority":{"secretKeyRef":{"key":"ca.crt","name":""}},"client":{"id":"","secretKeyRef":{"key":"client-secret","name":""}},"issuer":"","type":""}` | Deprecated: use `openIDProvider`; it wins when both are set. |
| oauth.authorizationServer.upstream.type | string | `""` | The OpenID Provider people sign in with (`OAUTH_PROVIDER`): only `dex`, since the caller's Organization is checked from Dex's ID token. Empty is `dex`. |
| oauth.authorizationServer.upstream.issuer | string | `""` | Dex issuer URL (`OAUTH_DEX_ISSUER_URL`). Empty uses the deprecated `oauth.dex.issuerURL`, else `global.identity.issuerUrl`. |
| oauth.authorizationServer.upstream.client.id | string | `""` | OAuth client ID at Dex (`OAUTH_DEX_CLIENT_ID`). Empty uses the deprecated `oauth.dex.clientID`, else `global.identity.clientId`. |
| oauth.authorizationServer.upstream.client.secretKeyRef | object | `{"key":"client-secret","name":""}` | Secret key with the client secret (`OAUTH_DEX_CLIENT_SECRET`). Empty name uses the deprecated `oauth.existingSecret` (key `dex-client-secret`), else `global.identity.existingSecret`, else a Secret from the deprecated `oauth.dex.clientSecret`. |
| oauth.authorizationServer.upstream.certificateAuthority.secretKeyRef | object | `{"key":"ca.crt","name":""}` | Secret key with the CA of a Dex that serves a private certificate (`OAUTH_DEX_CA_FILE`). Empty name uses the deprecated `oauth.dex.caSecret`, else `global.identity.ca`. |
| oauth.authorizationServer.dynamicClientRegistration.enabled | bool | `true` | Serve RFC 7591 dynamic client registration (`OAUTH_ENABLE_DYNAMIC_CLIENT_REGISTRATION`). MCP 2026-07-28 deprecates it in favour of client ID metadata documents; it stays on for clients that still register this way. |
| oauth.authorizationServer.dynamicClientRegistration.initialAccessToken.secretKeyRef | object | `{"key":"token","name":""}` | Secret key with the RFC 7591 initial access token a registration must present (mcp-oauth reads it from `OAUTH_INITIAL_ACCESS_TOKEN_FILE`). |
| oauth.authorizationServer.clientIDMetadataDocuments.enabled | bool | `true` | Accept URL client IDs (client ID metadata documents) (`OAUTH_ENABLE_CLIENT_ID_METADATA_DOCUMENTS`). |
| oauth.authorizationServer.clientIDMetadataDocuments.preRegistered | list | `[]` | Pre-registered Client Identifier URLs (`OAUTH_PRE_REGISTERED_CLIENT_ID_METADATA_DOCUMENTS`). |
| oauth.baseURL | string | `""` | Deprecated: use `authorizationServer.issuer`. |
| oauth.dex.issuerURL | string | `""` | Deprecated: use `authorizationServer.upstream.issuer`. |
| oauth.dex.clientID | string | `""` | Deprecated: use `authorizationServer.upstream.client.id`. |
| oauth.dex.clientSecret | string | `""` | Deprecated: use `authorizationServer.upstream.client.secretKeyRef`. |
| oauth.dex.allowPrivateURLs | bool | `false` | Deprecated, no effect: the Dex client reaches private addresses and follows HTTP_PROXY, HTTPS_PROXY and NO_PROXY without it. Remove it from your values. |
| oauth.dex.caSecret | object | `{"key":"ca.crt","name":""}` | Deprecated: use `authorizationServer.upstream.certificateAuthority`. |
| oauth.existingSecret | string | `""` | Deprecated: use `authorizationServer.upstream.client.secretKeyRef`. Existing Secret with the Dex client secret under `dex-client-secret`. |
| oauth.trustedAudiences | list | `[]` | Deprecated: list Dex in `resourceServer.trustedIssuers` with these `audiences`. The OAuth client IDs whose Dex ID tokens are accepted as bearer tokens. Empty falls back to `authorizationServer.upstream.client.id`, else `[global.identity.clientId]`. Without `resourceServer.trustedIssuers` the server trusts the union of this list and `muster.mcpServer.auth.requiredAudiences` (in that order, without duplicates): every token muster forwards carries the required audiences by construction, so a portal session's token is accepted too. |
| oauth.sso.allowPrivateIPs | bool | `false` | Deprecated, no effect: the issuer host's JWKS endpoint may resolve to a private address without it. Remove it from your values. |
| oauth.sso.allowPrivateIPJWKSHosts | list | `[]` | Deprecated: list Dex in `resourceServer.trustedIssuers` with these `allowPrivateIPJWKSHosts`. Hosts, other than the issuer's own, whose JWKS may resolve to an RFC 1918 or RFC 4193 address. |
| oauth.allowPublicClientRegistration | bool | `false` | Deprecated, removed in a later release: accept dynamic client registration without an initial access token (labs only). MCP clients register with client ID metadata documents. |
| muster.mcpServer.enabled | bool | `false` | Register this server with muster by rendering an `mcpservers.muster.giantswarm.io` CR in the release namespace. Tools then appear as `x_<name>_<tool>`. |
| muster.mcpServer.name | string | `"workspace-manager"` | MCPServer CR name (drives the tool prefix). |
| muster.mcpServer.displayName | string | `"Workspace Manager"` | Name the Dev Portal shows for this server, rendered as the MCPServer's `ui.giantswarm.io/display-name` annotation. Empty renders no annotation. |
| muster.mcpServer.autoStart | bool | `true` | Start the server connection when muster initializes. |
| muster.mcpServer.description | string | `"Workspaces of this installation, the sources agent sessions work on, for the Agent Platform"` | Human-readable description shown by muster. |
| muster.mcpServer.labels | object | `{}` | Extra labels on the MCPServer CR. |
| muster.mcpServer.approval | object | `{"rule":"Allow","tools":{"authorize_workspace":"Allow","create_workspace":"Allow","delete_workspace":"Allow","get_workspace":"Allow","list_owners":"Allow","list_providers":"Allow","list_repositories":"Allow","list_workspaces":"Allow","preview_workspace":"Allow","sync_workspace":"Allow","update_workspace":"Allow"}}` | The connector's tool approval (the MCPServer's `spec.approval`). Every tool of this release is listed explicitly ("Allow all" preset: a platform management server), so the connector arrives reviewed. `rule` covers tools without their own entry, new ones included. Values: Allow | Ask | Block (Block hides and refuses). Override per tool in installation values; `null` renders none (`{}` does not: Helm merges it into the default) and the connector runs every tool, shown as not reviewed. On a governed platform muster asks an agent caller before every tool not on its safe list, whatever these settings say; on a trusted platform these settings apply. Needs a muster whose MCPServer CRD carries `spec.approval`. Details: https://github.com/giantswarm/agent-platform/blob/main/docs/tool-approval.md |
| muster.mcpServer.timeout | int | `0` | How long muster waits for a tool's answer, in seconds (the MCPServer's `spec.timeout`); 0 keeps muster's default, 30 seconds. `authorize_workspace` bounds its access check at 20 seconds by default, within muster's default. |
| muster.mcpServer.auth | object | `{"forwardToken":true,"providerApps":[],"requiredAudiences":[]}` | How muster authenticates to this server; rendered only with `oauth.enabled`. `forwardToken` makes muster forward the session's Dex id_token byte-identical (the SSO path this chart trusts through its trusted audiences). `requiredAudiences` are extra audiences that token must carry — the Dex cross-client audience the kube-apiserver trusts (`dex-k8s-authenticator` on Giant Swarm clusters; agentlab's is `kubernetes`); muster requests them at login, so users re-login after a change. They are trusted as bearer audiences by construction, since the server's trusted audiences are `oauth.trustedAudiences` plus this list. |
| muster.mcpServer.auth.providerApps | list | `[]` | The provider instances (`providers` names) whose App muster keeps (muster's `aggregator.providerApps`, each App named after its instance) and this registration receives the grants of: the person grants each App once in muster (`core_auth_login app=<instance>`), and muster attaches the token of every App they granted to every call in `X-Muster-Grant-<instance>`, beside the forwarded Dex ID token (`forwardToken`). They are the person's tokens in `authorize_workspace` and `list_providers`, GitHub and GitLab side by side; a missing one is answered with its App's sign-in link. Needs `oauth.enabled`. |
| networkPolicy.enabled | bool | `false` | Create a Kubernetes NetworkPolicy for the pod (off when an umbrella chart renders the policies). |
| networkPolicy.gatewayPeers | list | `[{"podSelector":{"matchLabels":{"app.kubernetes.io/name":"muster"}}},{"podSelector":{"matchLabels":{"app.kubernetes.io/name":"agentgateway"}}}]` | NetworkPolicy peers allowed to reach the MCP endpoint and the grant key set. Pod selectors alone match the release namespace. With `grant.signingKey` the kagent controller in `kagent.namespace` is allowed too, for the key set its Session admission reads. Add the gateway's data plane when an HTTPRoute exposes the server. |
| networkPolicy.ingressNamespaces | list | `[]` | Deprecated: list the peers in `gatewayPeers`. Additional namespaces allowed to reach the MCP endpoint; each allows all its pods (label kubernetes.io/metadata.name). |
| networkPolicy.allowKubeAPI | bool | `true` | Allow egress to the Kubernetes API server. |
| networkPolicy.allowInternet | bool | `true` | Allow egress on 443 to every destination: Dex (discovery and JWKS). Vanilla NetworkPolicy cannot select by name; narrow with egressCIDRs instead when the addresses are known. |
| networkPolicy.egressCIDRs | list | `[]` | Extra egress CIDRs. |
| networkPolicy.metricsPeers | list | `[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"kube-system"}},"podSelector":{"matchLabels":{"app.kubernetes.io/instance":"alloy-metrics","app.kubernetes.io/name":"alloy"}}}]` | NetworkPolicy peers allowed to scrape the metrics port, when `observability.metrics.enabled`. |
| networkPolicy.metricsNamespaces | list | `[]` | Deprecated: list the peers in `metricsPeers`. Additional namespaces allowed to scrape the metrics port; each allows all its pods. |
| networkPolicy.ingress | list | `[]` | Further ingress rules, each a NetworkPolicyIngressRule, written as given beside the rules the keys above render. The library's default rules are not used. |
| networkPolicy.egress | list | `[]` | Further egress rules, each a NetworkPolicyEgressRule, written as given beside the rules the keys above render. |
| serviceAccount.create | bool | `true` | Create a ServiceAccount. |
| serviceAccount.annotations | object | `{}` | Annotations on the ServiceAccount. |
| serviceAccount.name | string | `""` | ServiceAccount name (generated when empty). |
| rbac.create | bool | `true` | Create the ServiceAccount's Role and RoleBinding in `workspaces.namespace` (the manager writes the Workspaces, their volume claims, the sync Jobs and their input, and the controller's election Lease), its ClusterRole (it reads PersistentVolumes, the StorageClass and the Workspace CRD), and the sync Job's own ServiceAccount and Role there (`<fullname>-sync`, allowed to write its result ConfigMap). No person or group is bound to anything. |
| podAnnotations | object | `{}` | Annotations on the pod. |
| podLabels | object | `{}` | Labels on the pod. |
| podSecurityContext | object | `{"fsGroup":1000,"runAsGroup":1000,"runAsNonRoot":true,"runAsUser":1000,"seccompProfile":{"type":"RuntimeDefault"}}` | Pod security context. |
| securityContext | object | `{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]},"readOnlyRootFilesystem":true,"runAsGroup":1000,"runAsNonRoot":true,"runAsUser":1000,"seccompProfile":{"type":"RuntimeDefault"}}` | Container security context. |
| service.type | string | `"ClusterIP"` | Service type. |
| service.port | int | `8080` | Service port (the container listens on 8080). |
| httpRoute.enabled | bool | `false` | Expose the service through a Gateway API HTTPRoute. |
| httpRoute.parentRefs | list | `[]` | parentRefs of the HTTPRoute (required when enabled). |
| httpRoute.hostnames | list | `[]` | Hostnames matched by the route. |
| httpRoute.annotations | object | `{}` | Annotations on the HTTPRoute. |
| httpRoute.labels | object | `{}` | Labels on the HTTPRoute. |
| resources | object | `{"limits":{"cpu":"500m","ephemeral-storage":"100Mi","memory":"256Mi"},"requests":{"cpu":"50m","ephemeral-storage":"50Mi","memory":"64Mi"}}` | Container resources. |
| observability.otel.endpoint | string | `""` | OTLP collector URL for traces, e.g. `http://otlp-gateway.kube-system.svc:4317` (gRPC) or `https://tempo.example.com:4318` (with protocol `http/protobuf`). Empty exports nothing; inbound `traceparent` headers still propagate. With `networkPolicy.enabled` the policy opens egress to it: the Service's namespace for an in-cluster host, every address otherwise. |
| observability.otel.protocol | string | `"grpc"` | OTLP protocol: `grpc` or `http/protobuf`. |
| observability.otel.headers | string | `""` | OTLP headers (`OTEL_EXPORTER_OTLP_HEADERS`), e.g. `X-Scope-OrgID=giantswarm` for a multi-tenant collector. |
| observability.otel.resourceAttributes | string | `""` | Resource attributes appended to the downward-API `k8s.pod.name`, `k8s.namespace.name` and `k8s.node.name`. |
| observability.otel.sampler | string | `"parentbased_traceidratio"` | `OTEL_TRACES_SAMPLER`. The parent-based default follows the caller's sampling decision and samples `samplerArg` of the traces that start here. |
| observability.otel.samplerArg | string | `"0.1"` | `OTEL_TRACES_SAMPLER_ARG`. |
| observability.metrics.enabled | bool | `true` | Serve Prometheus metrics on `GET /metrics` of the `metrics` port: `mcp_server_operation_duration_seconds` per tool and `http_server_request_duration_seconds` for the MCP endpoint. Off, `OTEL_METRICS_EXPORTER=none`: nothing is served. |
| observability.metrics.port | int | `9464` | Port of the metrics listener, apart from the MCP port so the OAuth guard never covers it. |
| observability.metrics.serviceMonitor | object | `{}` | ServiceMonitor settings from helm-mcp-lib. Explicit fields override the deprecated top-level settings. |
| serviceMonitor.enabled | bool | `false` | Render a ServiceMonitor for the `metrics` port. Also needs `observability.metrics.enabled`. |
| serviceMonitor.interval | string | `""` | Scrape interval; empty uses the Prometheus Operator default. |
| serviceMonitor.labels | object | `{"observability.giantswarm.io/tenant":"giantswarm"}` | Labels on the ServiceMonitor, beside the chart's own. The Giant Swarm observability platform routes a scrape to a Mimir tenant by `observability.giantswarm.io/tenant`; a monitor without it writes to no tenant. |
| logging.verbose | bool | `false` | Enable debug logging. |
| extraArgs | list | `[]` | Extra container arguments. |
| extraEnv | list | `[]` | Extra environment variables. |
| nodeSelector | object | `{}` | Node selector. |
| tolerations | list | `[]` | Tolerations. |
| affinity | object | `{}` | Affinity. |
| helm-mcp-lib | object | `{}` |  |
