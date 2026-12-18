{{/*
The server's muster MCPServer while muster.mcpServer.enabled: muster connects
to the Service at mcp.path over streamable HTTP, using service.mcpPort when
set and service.port otherwise. Other spec fields come from muster.mcpServer.
spec.auth renders while oauth.enabled: forwardToken unless an
authorizationServer or tokenExchange replaces it, and requiredAudiences
defaulting to the platform's global.identity.kubernetes.audiences.
Call with the root context or a dict holding ctx and optional labels and auth
maps that override the corresponding values.
For a remote registration, pass registration with the resolved connection and
metadata. Authentication for that registration is independent of oauth.enabled.
*/}}
{{- define "helm-mcp-lib.musterMCPServer" -}}
{{- if hasKey . "registration" -}}
{{- include "helm-mcp-lib.musterMCPServer.render" .registration -}}
{{- else -}}
{{- $root := . -}}
{{- $add := dict -}}
{{- if hasKey . "ctx" -}}
{{- $root = .ctx -}}
{{- $add = omit . "ctx" -}}
{{- end -}}
{{- $server := include "helm-mcp-lib.musterMCPServer.values" $root | fromJson -}}
{{- if $server.enabled -}}
{{- $service := include "helm-mcp-lib.service.values" $root | fromJson -}}
{{- $oauth := include "helm-mcp-lib.oauth.values" $root | fromJson -}}
{{- $name := $server.name | default (include "helm-mcp-lib.name" $root) -}}
{{- $labels := mergeOverwrite (include "helm-mcp-lib.labels" $root | fromYaml) (dict "muster.giantswarm.io/type" $name) $server.labels ($add.labels | default dict) -}}
{{- $mcp := include "helm-mcp-lib.mcp.values" $root | fromJson -}}
{{- $_ := set $server "name" $name -}}
{{- $_ = set $server "namespace" ($server.namespace | default $root.Release.Namespace) -}}
{{- $_ = set $server "labels" $labels -}}
{{- $_ = set $server "type" "streamable-http" -}}
{{- $_ = set $server "url" (printf "http://%s.%s.svc.cluster.local:%d%s" (include "helm-mcp-lib.fullname" $root) $root.Release.Namespace ($service.mcpPort | default $service.port | int) $mcp.path) -}}
{{- $_ = set $server "timeout" ($server.timeout | int) -}}
{{- if $oauth.enabled -}}
  {{- $auth := $server.auth -}}
  {{- $computedAuth := $add.auth | default dict -}}
  {{- include "helm-mcp-lib.musterMCPServer.overlayAuth" (dict "auth" $auth "computed" $computedAuth) -}}
  {{- if and (empty $auth.requiredAudiences) (not (hasKey $computedAuth "requiredAudiences")) -}}
    {{- $_ = set $auth "requiredAudiences" (dig "identity" "kubernetes" "audiences" list ($root.Values.global | default dict)) -}}
  {{- end -}}
  {{- if or $auth.authorizationServer (dig "enabled" false ($auth.tokenExchange | default dict)) -}}
    {{- $_ = unset $auth "forwardToken" -}}
  {{- end -}}
{{- else -}}
  {{- $_ = unset $server "auth" -}}
{{- end -}}
{{- include "helm-mcp-lib.musterMCPServer.render" $server -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "helm-mcp-lib.musterMCPServer.render" -}}
{{- $annotations := .annotations | default dict -}}
{{- with .displayName -}}
  {{- $annotations = mergeOverwrite (dict) $annotations (dict "ui.giantswarm.io/display-name" .) -}}
{{- end -}}
apiVersion: muster.giantswarm.io/v1alpha1
kind: MCPServer
metadata:
  name: {{ .name | quote }}
  namespace: {{ .namespace | quote }}
  labels:
    {{- toYaml .labels | nindent 4 }}
  {{- with $annotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  type: {{ .type | quote }}
  url: {{ .url | quote }}
  autoStart: {{ .autoStart }}
  {{- if .suspended }}
  suspended: true
  {{- end }}
  {{- with .timeout }}
  timeout: {{ . }}
  {{- end }}
  {{- range $key := list "description" "toolPrefix" "approval" "family" "headers" "headersFrom" "requestMeta" "progress" }}
  {{- with index $ $key }}
  {{- if kindIs "string" . }}
  {{ $key }}: {{ . | quote }}
  {{- else }}
  {{ $key }}:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- end }}
  {{- end }}
  {{- with .auth }}
  auth:
    type: {{ .type | quote }}
    {{- if hasKey . "forwardToken" }}
    forwardToken: {{ .forwardToken }}
    {{- end }}
    {{- if .forwardIdentity }}
    forwardIdentity: true
    {{- end }}
    {{- $auth := . }}
    {{- range $key := list "requiredAudiences" "providerApps" "authorizationServer" "grantScope" "principalAudience" "tokenExchange" "sigv4" }}
    {{- with index $auth $key }}
    {{- if kindIs "string" . }}
    {{ $key }}: {{ . | quote }}
    {{- else }}
    {{ $key }}:
      {{- toYaml . | nindent 6 }}
    {{- end }}
    {{- end }}
    {{- end }}
  {{- end }}
{{- end -}}

{{/*
Merge computed auth into the render's local values map. An explicit empty
map removes that field, including optional fields nested inside auth.
*/}}
{{- define "helm-mcp-lib.musterMCPServer.overlayAuth" -}}
{{- $auth := .auth -}}
{{- range $key, $value := .computed -}}
  {{- if not (kindIs "map" $value) -}}
    {{- $_ := set $auth $key $value -}}
  {{- else if empty $value -}}
    {{- $_ := unset $auth $key -}}
  {{- else -}}
    {{- $child := get $auth $key -}}
    {{- if not (kindIs "map" $child) -}}
      {{- $child = dict -}}
      {{- $_ := set $auth $key $child -}}
    {{- end -}}
    {{- include "helm-mcp-lib.musterMCPServer.overlayAuth" (dict "auth" $child "computed" $value) -}}
  {{- end -}}
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.muster.mcpServer. schemas/musterMCPServer.schema.json
documents the same values as its `default`s.
*/}}
{{- define "helm-mcp-lib.musterMCPServer.defaults" -}}
enabled: false
name: ""
namespace: ""
displayName: ""
labels: {}
description: ""
autoStart: true
suspended: false
timeout: 0
toolPrefix: ""
approval: {}
family: {}
headers: {}
headersFrom: []
requestMeta: {}
progress: {}
auth:
  type: oauth
  forwardToken: true
  forwardIdentity: false
  requiredAudiences: []
  providerApps: []
  authorizationServer: {}
  grantScope: ""
  principalAudience: ""
  tokenExchange: {}
  sigv4: {}
{{- end -}}

{{- define "helm-mcp-lib.musterMCPServer.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.musterMCPServer.defaults" . | fromYaml) (dig "mcpServer" dict (.Values.muster | default dict))) -}}
{{- end -}}

{{/*
The defaults of .Values.mcp. schemas/mcp.schema.json documents the same values
as its `default`s.
*/}}
{{- define "helm-mcp-lib.mcp.defaults" -}}
path: /mcp
allowedHosts: []
allowedOrigins: []
{{- end -}}

{{- define "helm-mcp-lib.mcp.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.mcp.defaults" . | fromYaml) (.Values.mcp | default dict)) -}}
{{- end -}}

{{/*
Container env entries for mcp-toolkit's httpx.OriginPolicyFromEnv:
MCP_ALLOWED_HOSTS and MCP_ALLOWED_ORIGINS, comma-separated, from mcp.allowedHosts and
mcp.allowedOrigins, each only while set. Call with the root context:

  env:
    {{- include "helm-mcp-lib.mcp.env" . | nindent 12 }}
*/}}
{{- define "helm-mcp-lib.mcp.env" -}}
{{- $mcp := include "helm-mcp-lib.mcp.values" . | fromJson -}}
{{- $env := list -}}
{{- with $mcp.allowedHosts -}}
{{- $env = append $env (dict "name" "MCP_ALLOWED_HOSTS" "value" (join "," .)) -}}
{{- end -}}
{{- with $mcp.allowedOrigins -}}
{{- range . -}}
{{- if not (regexMatch "^https?://[^/?#]+$" .) -}}
{{- fail (printf "mcp.allowedOrigins: %q must be scheme://host[:port] with scheme http or https" .) -}}
{{- end -}}
{{- end -}}
{{- $env = append $env (dict "name" "MCP_ALLOWED_ORIGINS" "value" (join "," .)) -}}
{{- end -}}
{{- with $env -}}
{{- toYaml . -}}
{{- end -}}
{{- end -}}
