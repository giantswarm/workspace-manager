{{/*
Expand the name of the chart.
*/}}
{{- define "workspace-manager.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "workspace-manager.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Chart label value. A label value is at most 63 characters and begins and ends
alphanumeric: the cut of a long version (a branch build's
<version>-dev.<branch>.<date>.<time>.<sha>, or the <version>+<digest>
helm-controller installs) can land on any run of ".", "_" (from "+") and "-",
so the whole run is trimmed.
*/}}
{{- define "workspace-manager.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimAll "-._" }}
{{- end }}

{{/*
Common labels.
*/}}
{{- define "workspace-manager.labels" -}}
helm.sh/chart: {{ include "workspace-manager.chart" . | quote }}
{{ include "workspace-manager.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service | quote }}
application.giantswarm.io/team: {{ index .Chart.Annotations "io.giantswarm.application.team" | quote }}
{{- end }}

{{/*
Selector labels.
*/}}
{{- define "workspace-manager.selectorLabels" -}}
app.kubernetes.io/name: {{ include "workspace-manager.name" . | quote }}
app.kubernetes.io/instance: {{ .Release.Name | quote }}
{{- end }}

{{/*
ServiceAccount name.
*/}}
{{- define "workspace-manager.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "workspace-manager.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
The platform identity contract (global.identity), an empty dict when absent.
*/}}
{{- define "workspace-manager.globalIdentity" -}}
{{- dig "identity" (dict) (.Values.global | default dict) | toJson }}
{{- end }}

{{/*
Existing Secret with the Dex client secret of the deprecated keys:
oauth.existingSecret, else the platform's global.identity.existingSecret,
else the chart-rendered one.
*/}}
{{- define "workspace-manager.oauthSecretName" -}}
{{- $g := include "workspace-manager.globalIdentity" . | fromJson -}}
{{- .Values.oauth.existingSecret | default (dig "existingSecret" "" $g) | default (printf "%s-oauth" (include "workspace-manager.fullname" .)) }}
{{- end }}

{{/*
Whether the chart renders its own OAuth Secret: the authorization server
runs, and no oauth.authorizationServer.upstream.client.secretKeyRef or
existing Secret is named.
*/}}
{{- define "workspace-manager.oauthRendersSecret" -}}
{{- $g := include "workspace-manager.globalIdentity" . | fromJson -}}
{{- $o := .Values.oauth -}}
{{- if and $o.enabled $o.authorizationServer.enabled (not $o.authorizationServer.upstream.client.secretKeyRef.name) (not $o.existingSecret) (not (dig "existingSecret" "" $g)) }}true{{ end }}
{{- end }}

{{/*
The OAuth settings the Deployment renders, as JSON. Each comes from the
shared layout (oauth.resourceServer, oauth.authorizationServer), else from
the deprecated key it replaces, else from global.identity:
  issuer          authorizationServer.issuer, baseURL, https://<fullname>.<global.domain>
  upstreamIssuer  authorizationServer.upstream.issuer, dex.issuerURL, global.identity.issuerUrl
  clientID        authorizationServer.upstream.client.id, dex.clientID, global.identity.clientId
  clientSecret    authorizationServer.upstream.client.secretKeyRef, existingSecret,
                  global.identity.existingSecret, the chart-rendered Secret
  upstreamCA      authorizationServer.upstream.certificateAuthority.secretKeyRef,
                  dex.caSecret, global.identity.ca
  trustedIssuers  resourceServer.trustedIssuers, each certificate authority a
                  mount; without any, the deprecated trustedAudiences and
                  sso.allowPrivateIPJWKSHosts (OAUTH_TRUSTED_AUDIENCES)
*/}}
{{- define "workspace-manager.oauth" -}}
{{- $o := .Values.oauth -}}
{{- $as := $o.authorizationServer -}}
{{- $up := $as.upstream -}}
{{- $rs := $o.resourceServer -}}
{{- $g := include "workspace-manager.globalIdentity" . | fromJson -}}
{{- $domain := dig "domain" "" (.Values.global | default dict) -}}
{{- $derived := "" -}}
{{- if $domain }}{{ $derived = printf "https://%s.%s" (include "workspace-manager.fullname" .) $domain }}{{ end -}}
{{- $r := dict "authorizationServer" $as.enabled "resource" $rs.resource "authorizationServers" $rs.authorizationServers -}}
{{- $_ := set $r "issuer" (required "oauth.authorizationServer.issuer is required when oauth.enabled (or set global.domain)" ($as.issuer | default $o.baseURL | default $derived)) -}}
{{- if $as.enabled -}}
{{- $_ = set $r "upstreamIssuer" (required "oauth.authorizationServer.upstream.issuer (or global.identity.issuerUrl) is required when oauth.enabled" ($up.issuer | default $o.dex.issuerURL | default (dig "issuerUrl" "" $g))) -}}
{{- $_ = set $r "clientID" (required "oauth.authorizationServer.upstream.client.id (or global.identity.clientId) is required when oauth.enabled" ($up.client.id | default $o.dex.clientID | default (dig "clientId" "" $g))) -}}
{{- if $up.client.secretKeyRef.name -}}
{{- $_ = set $r "clientSecret" (dict "name" $up.client.secretKeyRef.name "key" ($up.client.secretKeyRef.key | default "client-secret")) -}}
{{- else -}}
{{- $_ = set $r "clientSecret" (dict "name" (include "workspace-manager.oauthSecretName" .) "key" "dex-client-secret") -}}
{{- end -}}
{{- if $up.certificateAuthority.secretKeyRef.name -}}
{{- $_ = set $r "upstreamCA" (dict "secret" $up.certificateAuthority.secretKeyRef.name "key" ($up.certificateAuthority.secretKeyRef.key | default "ca.crt")) -}}
{{- else if $o.dex.caSecret.name -}}
{{- $_ = set $r "upstreamCA" (dict "secret" $o.dex.caSecret.name "key" ($o.dex.caSecret.key | default "ca.crt")) -}}
{{- else if dig "ca" "secretName" "" $g -}}
{{- $_ = set $r "upstreamCA" (dict "secret" (dig "ca" "secretName" "" $g) "key" (dig "ca" "key" "" $g | default $o.dex.caSecret.key | default "ca.crt")) -}}
{{- end -}}
{{- end -}}
{{- $issuers := list -}}
{{- $mounts := list -}}
{{- range $i, $entry := $rs.trustedIssuers -}}
{{- $out := omit $entry "certificateAuthority" -}}
{{- with $entry.certificateAuthority -}}
{{- $ca := dict "volume" (printf "trusted-issuer-ca-%d" $i) "dir" (printf "/etc/workspace-manager/trusted-issuer-ca/%d" $i) -}}
{{- if .secretKeyRef -}}
{{- $_ := set $ca "secret" (required (printf "oauth.resourceServer.trustedIssuers[%d].certificateAuthority.secretKeyRef.name is required" $i) .secretKeyRef.name) -}}
{{- $_ = set $ca "key" (.secretKeyRef.key | default "ca.crt") -}}
{{- else -}}
{{- $_ := set $ca "configMap" (required (printf "oauth.resourceServer.trustedIssuers[%d].certificateAuthority needs secretKeyRef or configMapKeyRef" $i) (dig "configMapKeyRef" "name" "" .)) -}}
{{- $_ = set $ca "key" (dig "configMapKeyRef" "key" "" . | default "ca.crt") -}}
{{- end -}}
{{- $_ := set $out "caFile" (printf "%s/%s" $ca.dir $ca.key) -}}
{{- $mounts = append $mounts $ca -}}
{{- end -}}
{{- $issuers = append $issuers $out -}}
{{- end -}}
{{- $_ = set $r "trustedIssuers" $issuers -}}
{{- $_ = set $r "trustedIssuerCAs" $mounts -}}
{{- if not $issuers -}}
{{- $_ = set $r "trustedAudiences" (include "workspace-manager.oauthTrustedAudiences" .) -}}
{{- $_ = set $r "jwksHosts" ($o.sso.allowPrivateIPJWKSHosts | default list) -}}
{{- end -}}
{{- if not $as.enabled -}}
{{- if not $issuers -}}
{{- fail "oauth.authorizationServer.enabled false accepts only trusted issuer tokens: set oauth.resourceServer.trustedIssuers" -}}
{{- end -}}
{{- if not $rs.authorizationServers -}}
{{- fail "oauth.authorizationServer.enabled false needs oauth.resourceServer.authorizationServers: MCP clients discover the authorization server from the protected resource metadata (RFC 9728), and this server then runs none" -}}
{{- end -}}
{{- end -}}
{{- toJson $r -}}
{{- end }}

{{/*
Trusted audiences, comma-separated: the OAuth client ids whose Dex id_tokens
this server accepts as bearer tokens. The union, in this order and without
duplicates, of
  - the deprecated oauth.trustedAudiences, else the client people sign in
    with (oauth.authorizationServer.upstream.client.id, else the platform
    client global.identity.clientId)
    -- the client MCP clients and the muster CLI log in with;
  - muster.mcpServer.auth.requiredAudiences -- every token muster forwards to
    this server carries them by construction (muster requests them at login)
    and they are the audiences the kube-apiserver trusts, so a portal
    session's token, which carries them but not the platform client, is
    accepted too.
*/}}
{{- define "workspace-manager.oauthTrustedAudiences" -}}
{{- $g := include "workspace-manager.globalIdentity" . | fromJson -}}
{{- $base := .Values.oauth.trustedAudiences | default (list (.Values.oauth.authorizationServer.upstream.client.id | default (dig "clientId" "" $g))) -}}
{{- $auds := list -}}
{{- range concat $base (.Values.muster.mcpServer.auth.requiredAudiences | default list) -}}
{{- if and . (not (has . $auds)) }}{{ $auds = append $auds . }}{{ end -}}
{{- end -}}
{{- join "," $auds -}}
{{- end }}

{{/*
The OTLP collector the pod exports to, as YAML {namespace, port}: the
namespace of an in-cluster Service host (<svc>.<ns>.svc[.cluster.local]),
empty for any other host; the endpoint's port, else the protocol's default
(4317 gRPC, 4318 HTTP). Empty when no endpoint is set.
*/}}
{{- define "workspace-manager.otlpEgress" -}}
{{- with .Values.observability.otel.endpoint -}}
{{- $url := urlParse (ternary . (printf "grpc://%s" .) (contains "://" .)) -}}
{{- $hostPort := splitList ":" $url.host -}}
{{- $host := first $hostPort -}}
{{- $port := ternary (last $hostPort) "" (gt (len $hostPort) 1) -}}
{{- if not $port -}}
{{- $port = ternary "4318" "4317" (hasPrefix "http/" ($.Values.observability.otel.protocol | default "grpc")) -}}
{{- end -}}
{{- $labels := splitList "." $host -}}
{{- $namespace := "" -}}
{{- if and (ge (len $labels) 3) (eq (index $labels 2) "svc") -}}
{{- $namespace = index $labels 1 -}}
{{- end -}}
namespace: {{ $namespace | quote }}
port: {{ $port }}
{{- end -}}
{{- end -}}
