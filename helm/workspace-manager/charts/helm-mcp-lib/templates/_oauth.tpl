{{/*
Container env entries for mcp-oauth's oauthconfig.SettingsFromEnv, from
.Values.oauth over the library's defaults. Call with the root context:

  env:
    {{- include "helm-mcp-lib.oauth.env" . | nindent 12 }}
*/}}
{{- define "helm-mcp-lib.oauth.env" -}}
{{- if (include "helm-mcp-lib.oauth.values" . | fromJson).enabled -}}
{{- toYaml (include "helm-mcp-lib.oauth.settings" . | fromJson).env -}}
{{- end -}}
{{- end -}}

{{/*
The container volumeMount of the files the `_FILE` variables name.
*/}}
{{- define "helm-mcp-lib.oauth.volumeMounts" -}}
{{- if and (include "helm-mcp-lib.oauth.values" . | fromJson).enabled (include "helm-mcp-lib.oauth.settings" . | fromJson).sources -}}
- name: oauth
  mountPath: {{ include "helm-mcp-lib.oauth.dir" . }}
  readOnly: true
{{- end -}}
{{- end -}}

{{/*
The pod volume with the files the `_FILE` variables name. The files are
0440: the pod needs an fsGroup for a non-root server to read them, and
mcp-oauth warns on world-readable secret files.
*/}}
{{- define "helm-mcp-lib.oauth.volumes" -}}
{{- if (include "helm-mcp-lib.oauth.values" . | fromJson).enabled -}}
{{- with (include "helm-mcp-lib.oauth.settings" . | fromJson).sources -}}
- name: oauth
  projected:
    defaultMode: 0440
    sources:
      {{- toYaml . | nindent 6 }}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.oauth. schemas/oauth.schema.json documents the same
values as its `default`s.
*/}}
{{- define "helm-mcp-lib.oauth.defaults" -}}
enabled: true
encryptionKey:
  secretKeyRef:
    name: ""
    key: encryption-key
resourceServer:
  resource: ""
  additionalResources: []
  authorizationServers: []
  trustedIssuers: []
  requireResourceAccessTokens: true
authorizationServer:
  enabled: true
  issuer: ""
  openIDProvider:
    type: ""
    issuer: ""
    client:
      id: ""
      secretKeyRef:
        name: ""
        key: client-secret
    scopes: []
    connectorID: ""
    certificateAuthority:
      secretKeyRef:
        name: ""
        key: ca.crt
  dynamicClientRegistration:
    enabled: false
    initialAccessToken:
      secretKeyRef:
        name: ""
        key: token
  accessTokenFormat: opaque
  idPAuthorizationServers: []
  preRegisteredClients: []
  clientIDMetadataDocuments:
    enabled: true
    preRegistered: []
  endpoints:
    introspection: false
    userinfo: false
    clientConfiguration: false
  storage:
    type: memory
    valkey:
      address: ""
      keyPrefix: ""
      tls: true
      username: ""
      password:
        secretKeyRef:
          name: ""
          key: password
{{- end -}}

{{/*
.Values.oauth over the defaults, as JSON; a missing .Values.oauth is all
defaults. mergeOverwrite keeps every key .Values.oauth sets, false, "", 0 and
empty lists included; merge would replace those with the defaults.
*/}}
{{- define "helm-mcp-lib.oauth.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.oauth.defaults" . | fromYaml) (.Values.oauth | default dict)) -}}
{{- end -}}

{{- define "helm-mcp-lib.oauth.dir" -}}
/etc/mcp-oauth
{{- end -}}

{{/*
An issuer list for mcp-oauth, as JSON {issuers, sources}: each entry with its
certificateAuthority replaced by the caFile of a projected volume source.
Call with dict: entries, values (the list's values path, for messages), file
(the CA file name prefix) and directory.
*/}}
{{- define "helm-mcp-lib.oauth.issuerList" -}}
{{- $issuers := list -}}
{{- $sources := list -}}
{{- range $i, $entry := .entries -}}
{{- $issuer := omit $entry "certificateAuthority" -}}
{{- with $entry.certificateAuthority -}}
{{- $path := printf "%s-%d-ca.crt" $.file $i -}}
{{- if .secretKeyRef -}}
{{- $sources = append $sources (dict "secret" (dict "name" (required (printf "%s[%d].certificateAuthority.secretKeyRef.name is required" $.values $i) .secretKeyRef.name) "items" (list (dict "key" (.secretKeyRef.key | default "ca.crt") "path" $path)))) -}}
{{- else -}}
{{- $sources = append $sources (dict "configMap" (dict "name" (required (printf "%s[%d].certificateAuthority needs secretKeyRef or configMapKeyRef" $.values $i) (dig "configMapKeyRef" "name" "" .)) "items" (list (dict "key" (dig "configMapKeyRef" "key" "" . | default "ca.crt") "path" $path)))) -}}
{{- end -}}
{{- $_ := set $issuer "caFile" (printf "%s/%s" $.directory $path) -}}
{{- end -}}
{{- $issuers = append $issuers $issuer -}}
{{- end -}}
{{- toJson (dict "issuers" $issuers "sources" $sources) -}}
{{- end -}}

{{/*
The resolved settings as JSON: {env: [{name, value}], sources: [projected
volume sources]}. Values left empty fall back to global.identity, the
platform's identity contract, and global.domain.
*/}}
{{- define "helm-mcp-lib.oauth.settings" -}}
{{- $oauth := include "helm-mcp-lib.oauth.values" . | fromJson -}}
{{- $resourceServer := $oauth.resourceServer -}}
{{- $authorizationServer := $oauth.authorizationServer -}}
{{- $openIDProvider := $authorizationServer.openIDProvider -}}
{{- $global := .Values.global | default dict -}}
{{- $identity := dig "identity" dict $global -}}
{{- $directory := include "helm-mcp-lib.oauth.dir" . -}}
{{- $env := list -}}
{{- $sources := list -}}

{{- $issuer := $authorizationServer.issuer -}}
{{- with dig "domain" "" $global -}}
{{- $issuer = $issuer | default (printf "https://%s.%s" (include "helm-mcp-lib.fullname" $) .) -}}
{{- end -}}
{{- $issuer = required "oauth.authorizationServer.issuer is required (or set global.domain)" $issuer -}}

{{- $openIDProviderType := $openIDProvider.type | default (dig "type" "" $identity) | default "dex" -}}
{{- if and $authorizationServer.enabled (not (has $openIDProviderType (list "dex" "google"))) -}}
{{- fail "oauth.authorizationServer.openIDProvider.type (or global.identity.type) must be dex or google" -}}
{{- end -}}
{{- $openIDProviderIssuer := $openIDProvider.issuer -}}
{{- $clientID := $openIDProvider.client.id -}}
{{- if eq $openIDProviderType "google" -}}
{{- if and $openIDProvider.issuer (ne $openIDProvider.issuer "https://accounts.google.com") -}}
{{- fail "oauth.authorizationServer.openIDProvider.issuer must be https://accounts.google.com for google" -}}
{{- end -}}
{{- $openIDProviderIssuer = $openIDProviderIssuer | default "https://accounts.google.com" -}}
{{- else -}}
{{- $openIDProviderIssuer = $openIDProviderIssuer | default (dig "issuerUrl" "" $identity) -}}
{{- $clientID = $clientID | default (dig "clientId" "" $identity) -}}
{{- end -}}

{{- $caFile := "" -}}
{{- if and (eq $openIDProviderType "dex") $authorizationServer.enabled -}}
{{- $ca := $openIDProvider.certificateAuthority.secretKeyRef -}}
{{- if not $ca.name -}}
{{- $ca = dict "name" (dig "ca" "secretName" "" $identity) "key" (dig "ca" "key" "" $identity | default "ca.crt") -}}
{{- end -}}
{{- if $ca.name -}}
{{- $sources = append $sources (dict "secret" (dict "name" $ca.name "items" (list (dict "key" (required "oauth.authorizationServer.openIDProvider.certificateAuthority.secretKeyRef.key is required with its name" $ca.key) "path" "openid-provider-ca.crt")))) -}}
{{- $caFile = printf "%s/openid-provider-ca.crt" $directory -}}
{{- end -}}
{{- end -}}

{{- $trusted := include "helm-mcp-lib.oauth.issuerList" (dict "entries" $resourceServer.trustedIssuers "values" "oauth.resourceServer.trustedIssuers" "file" "trusted-issuer" "directory" $directory) | fromJson -}}
{{- $issuers := $trusted.issuers -}}
{{- $sources = concat $sources $trusted.sources -}}
{{- if and (not $resourceServer.requireResourceAccessTokens) (not $issuers) -}}
{{- fail "oauth.resourceServer.requireResourceAccessTokens false relaxes only the tokens of oauth.resourceServer.trustedIssuers: list the issuers it applies to, or set it true" -}}
{{- end -}}

{{- $env = append $env (dict "name" "OAUTH_ISSUER" "value" $issuer) -}}
{{- with $resourceServer.resource -}}
{{- $env = append $env (dict "name" "OAUTH_RESOURCE" "value" .) -}}
{{- end -}}
{{- with $resourceServer.additionalResources -}}
{{- $resources := list -}}
{{- range . }}{{ $resources = append $resources (dict "resource" .) }}{{ end -}}
{{- $env = append $env (dict "name" "OAUTH_ADDITIONAL_RESOURCES" "value" (toJson $resources)) -}}
{{- end -}}
{{- with $resourceServer.authorizationServers -}}
{{- $env = append $env (dict "name" "OAUTH_AUTHORIZATION_SERVERS" "value" (join "," .)) -}}
{{- end -}}
{{- with $issuers -}}
{{- $env = append $env (dict "name" "OAUTH_TRUSTED_ISSUERS" "value" (toJson .)) -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_REQUIRE_RESOURCE_ACCESS_TOKENS" "value" (printf "%t" $resourceServer.requireResourceAccessTokens)) -}}

{{- if not $authorizationServer.enabled -}}
{{- if $authorizationServer.idPAuthorizationServers -}}
{{- fail "oauth.authorizationServer.idPAuthorizationServers requires oauth.authorizationServer.enabled: this server issues the access tokens an ID-JAG is exchanged for" -}}
{{- end -}}
{{- if not $issuers -}}
{{- fail "oauth.authorizationServer.enabled false accepts only trusted issuer tokens: set oauth.resourceServer.trustedIssuers" -}}
{{- end -}}
{{- if not $resourceServer.authorizationServers -}}
{{- fail "oauth.authorizationServer.enabled false needs oauth.resourceServer.authorizationServers: MCP clients discover the authorization server from the protected resource metadata (RFC 9728), and this server then runs none" -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_AUTHORIZATION_SERVER" "value" "false") -}}
{{- else -}}
{{- if and $authorizationServer.endpoints.clientConfiguration (not $authorizationServer.dynamicClientRegistration.enabled) -}}
{{- fail "oauth.authorizationServer.endpoints.clientConfiguration requires dynamicClientRegistration.enabled" -}}
{{- end -}}
{{- $secret := $openIDProvider.client.secretKeyRef -}}
{{- if not $secret.name -}}
{{- $secret = dict "name" (dig "existingSecret" "" $identity) "key" (printf "%s-client-secret" $openIDProviderType) -}}
{{- end -}}
{{- $secretName := required "oauth.authorizationServer.openIDProvider.client.secretKeyRef.name (or global.identity.existingSecret) is required with oauth.authorizationServer.enabled" $secret.name -}}
{{- $sources = append $sources (dict "secret" (dict "name" $secretName "items" (list (dict "key" (required "oauth.authorizationServer.openIDProvider.client.secretKeyRef.key is required with its name" $secret.key) "path" "openid-provider-client-secret")))) -}}
{{- $env = append $env (dict "name" "OAUTH_PROVIDER" "value" $openIDProviderType) -}}
{{- if eq $openIDProviderType "google" -}}
{{- if or $openIDProvider.scopes $openIDProvider.connectorID -}}
{{- fail "oauth.authorizationServer.openIDProvider.scopes and connectorID apply to dex only" -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_GOOGLE_CLIENT_ID" "value" (required "oauth.authorizationServer.openIDProvider.client.id is required for the google provider" $clientID)) -}}
{{- $env = append $env (dict "name" "OAUTH_GOOGLE_CLIENT_SECRET_FILE" "value" (printf "%s/openid-provider-client-secret" $directory)) -}}
{{- $env = append $env (dict "name" "OAUTH_GOOGLE_REDIRECT_URL" "value" (printf "%s/oauth/callback" (trimSuffix "/" $issuer))) -}}
{{- else -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_ISSUER_URL" "value" (required "oauth.authorizationServer.openIDProvider.issuer (or global.identity.issuerUrl) is required for the dex provider" $openIDProviderIssuer)) -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CLIENT_ID" "value" (required "oauth.authorizationServer.openIDProvider.client.id (or global.identity.clientId) is required for the dex provider" $clientID)) -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CLIENT_SECRET_FILE" "value" (printf "%s/openid-provider-client-secret" $directory)) -}}
{{- with $openIDProvider.scopes -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_SCOPES" "value" (join "," .)) -}}
{{- end -}}
{{- with $openIDProvider.connectorID -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CONNECTOR_ID" "value" .) -}}
{{- end -}}
{{- with $caFile -}}
{{- $env = append $env (dict "name" "OAUTH_DEX_CA_FILE" "value" .) -}}
{{- end -}}
{{- end -}}

{{- if not $authorizationServer.dynamicClientRegistration.enabled -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_DYNAMIC_CLIENT_REGISTRATION" "value" "false") -}}
{{- end -}}
{{- with $authorizationServer.dynamicClientRegistration.initialAccessToken.secretKeyRef -}}
{{- if .name -}}
{{- $sources = append $sources (dict "secret" (dict "name" .name "items" (list (dict "key" (required "oauth.authorizationServer.dynamicClientRegistration.initialAccessToken.secretKeyRef.key is required with its name" .key) "path" "initial-access-token")))) -}}
{{- $env = append $env (dict "name" "OAUTH_INITIAL_ACCESS_TOKEN_FILE" "value" (printf "%s/initial-access-token" $directory)) -}}
{{- end -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_CLIENT_ID_METADATA_DOCUMENTS" "value" (printf "%t" $authorizationServer.clientIDMetadataDocuments.enabled)) -}}
{{- with $authorizationServer.clientIDMetadataDocuments.preRegistered -}}
{{- if not $authorizationServer.clientIDMetadataDocuments.enabled -}}
{{- fail "oauth.authorizationServer.clientIDMetadataDocuments.preRegistered requires clientIDMetadataDocuments.enabled" -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_PRE_REGISTERED_CLIENT_ID_METADATA_DOCUMENTS" "value" (toJson .)) -}}
{{- end -}}
{{- with $authorizationServer.preRegisteredClients -}}
{{- $env = append $env (dict "name" "OAUTH_PRE_REGISTERED_CLIENTS" "value" (toJson .)) -}}
{{- end -}}
{{- if ne $authorizationServer.accessTokenFormat "opaque" -}}
{{- $env = append $env (dict "name" "OAUTH_ACCESS_TOKEN_FORMAT" "value" $authorizationServer.accessTokenFormat) -}}
{{- end -}}
{{- if $authorizationServer.idPAuthorizationServers -}}
{{- if ne $authorizationServer.accessTokenFormat "jwt" -}}
{{- fail "oauth.authorizationServer.idPAuthorizationServers requires oauth.authorizationServer.accessTokenFormat jwt" -}}
{{- end -}}
{{- $idPAuthorizationServers := include "helm-mcp-lib.oauth.issuerList" (dict "entries" $authorizationServer.idPAuthorizationServers "values" "oauth.authorizationServer.idPAuthorizationServers" "file" "idp-authorization-server" "directory" $directory) | fromJson -}}
{{- $env = append $env (dict "name" "OAUTH_IDP_AUTHORIZATION_SERVERS" "value" (toJson $idPAuthorizationServers.issuers)) -}}
{{- $sources = concat $sources $idPAuthorizationServers.sources -}}
{{- end -}}
{{- if $authorizationServer.endpoints.introspection -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_INTROSPECTION_ENDPOINT" "value" "true") -}}
{{- end -}}
{{- if $authorizationServer.endpoints.userinfo -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_USERINFO_ENDPOINT" "value" "true") -}}
{{- end -}}
{{- if $authorizationServer.endpoints.clientConfiguration -}}
{{- $env = append $env (dict "name" "OAUTH_ENABLE_CLIENT_CONFIGURATION_ENDPOINT" "value" "true") -}}
{{- end -}}

{{- $storage := $authorizationServer.storage -}}
{{- $env = append $env (dict "name" "OAUTH_STORAGE_BACKEND" "value" $storage.type) -}}
{{- if eq $storage.type "valkey" -}}
{{- $env = append $env (dict "name" "OAUTH_VALKEY_ADDR" "value" (required "oauth.authorizationServer.storage.valkey.address is required with storage type valkey" $storage.valkey.address)) -}}
{{- with $storage.valkey.keyPrefix -}}
{{- $env = append $env (dict "name" "OAUTH_VALKEY_KEY_PREFIX" "value" .) -}}
{{- end -}}
{{- $env = append $env (dict "name" "OAUTH_VALKEY_TLS" "value" (printf "%t" $storage.valkey.tls)) -}}
{{- with $storage.valkey.username -}}
{{- $env = append $env (dict "name" "OAUTH_VALKEY_USERNAME" "value" .) -}}
{{- end -}}
{{- with $storage.valkey.password.secretKeyRef -}}
{{- if .name -}}
{{- $sources = append $sources (dict "secret" (dict "name" .name "items" (list (dict "key" (required "oauth.authorizationServer.storage.valkey.password.secretKeyRef.key is required with its name" .key) "path" "valkey-password")))) -}}
{{- $env = append $env (dict "name" "OAUTH_VALKEY_PASSWORD_FILE" "value" (printf "%s/valkey-password" $directory)) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- /* Rendered for a resource server too: mcp-oauth derives the requestState sealing key from it. */ -}}
{{- $encryptionKey := include "helm-mcp-lib.oauth.encryptionKeyRef" . | fromJson -}}
{{- $sources = append $sources (dict "secret" (dict "name" $encryptionKey.name "items" (list (dict "key" $encryptionKey.key "path" "encryption-key")))) -}}
{{- $env = append $env (dict "name" "OAUTH_ENCRYPTION_KEY_FILE" "value" (printf "%s/encryption-key" $directory)) -}}

{{- toJson (dict "env" $env "sources" $sources) -}}
{{- end -}}

{{/*
The Secret and entry the server reads its encryption key from, as JSON {name,
key}: oauth.encryptionKey.secretKeyRef, else the Secret
helm-mcp-lib.oauth.encryptionKeySecret generates, <fullname>-oauth-encryption-key.
*/}}
{{- define "helm-mcp-lib.oauth.encryptionKeyRef" -}}
{{- $ref := (include "helm-mcp-lib.oauth.values" . | fromJson).encryptionKey.secretKeyRef -}}
{{- if $ref.name -}}
{{- toJson (dict "name" $ref.name "key" (required "oauth.encryptionKey.secretKeyRef.key is required with its name" $ref.key) "generated" false) -}}
{{- else -}}
{{- toJson (dict "name" (printf "%s-oauth-encryption-key" (include "helm-mcp-lib.fullname" .)) "key" "encryption-key" "generated" true) -}}
{{- end -}}
{{- end -}}

{{/*
The generated encryption key, as JSON {name, key, data, checksum}; {} with
oauth.enabled false or oauth.encryptionKey.secretKeyRef set. data is the live
Secret's entry, else 32 new random bytes, and is resolved only when the render
reaches the cluster (Helm install and upgrade, helm-controller,
--dry-run=server): an offline render (helm template, --dry-run=client) has no
data, so it never carries a key that would replace the live one. One render
resolves it once, so the Secret and the pod's checksum agree.
*/}}
{{- define "helm-mcp-lib.oauth.encryptionKey" -}}
{{- if not (hasKey .Values "__helmMcpLibOAuthEncryptionKey") -}}
{{- $out := dict -}}
{{- $ref := include "helm-mcp-lib.oauth.encryptionKeyRef" . | fromJson -}}
{{- if and (include "helm-mcp-lib.oauth.values" . | fromJson).enabled $ref.generated -}}
{{- $out = dict "name" $ref.name "key" $ref.key "data" "" "checksum" "" -}}
{{- /* A successful empty list still identifies a cluster-connected render. */ -}}
{{- if lookup "v1" "ServiceAccount" .Release.Namespace "" -}}
{{- with lookup "v1" "Secret" .Release.Namespace $ref.name -}}
{{- $owner := dig "metadata" "annotations" "meta.helm.sh/release-name" "" . -}}
{{- $ownerNamespace := dig "metadata" "annotations" "meta.helm.sh/release-namespace" "" . -}}
{{- if or (ne $owner $.Release.Name) (ne $ownerNamespace $.Release.Namespace) -}}
{{- fail (printf "Secret %s/%s exists and is not this release's: the chart never replaces a key it does not own; set oauth.encryptionKey.secretKeyRef.name to use it" $.Release.Namespace $ref.name) -}}
{{- end -}}
{{- $_ := set $out "data" (required (printf "Secret %s/%s has no entry %s: restore the key, or delete the Secret for a new one, which drops every token and requestState it sealed" $.Release.Namespace $ref.name $ref.key) (get (.data | default dict) $ref.key)) -}}
{{- else -}}
{{- $_ := set $out "data" (randBytes 32 | b64enc) -}}
{{- end -}}
{{- $_ := set $out "checksum" ($out.data | sha256sum) -}}
{{- end -}}
{{- end -}}
{{- $_ := set .Values "__helmMcpLibOAuthEncryptionKey" $out -}}
{{- end -}}
{{- get .Values "__helmMcpLibOAuthEncryptionKey" | toJson -}}
{{- end -}}

{{/*
The Secret holding the server's generated encryption key, when the server
generates one (helm-mcp-lib.oauth.encryptionKey has data). Kept on uninstall
and when an upgrade stops rendering it: a new key drops every token and
requestState the old one sealed. Call with the root context:

  {{ include "helm-mcp-lib.oauth.encryptionKeySecret" . }}
*/}}
{{- define "helm-mcp-lib.oauth.encryptionKeySecret" -}}
{{- $key := include "helm-mcp-lib.oauth.encryptionKey" . | fromJson -}}
{{- if $key.data -}}
apiVersion: v1
kind: Secret
metadata:
  name: {{ $key.name }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" . | nindent 4 }}
  annotations:
    helm.sh/resource-policy: keep
type: Opaque
data:
  {{ $key.key }}: {{ $key.data | quote }}
{{- end -}}
{{- end -}}
