{{/*
The server's Gateway API HTTPRoute while httpRoute.enabled: each rule sends
requests to its backendPort or the Service's http port. parentRefs default to the
platform's global.gatewayApi.parentRefs, and hostnames to <fullname>.<global.domain>,
the host the OAuth issuer defaults to. Call with the root context.
*/}}
{{- define "helm-mcp-lib.httpRoute" -}}
{{- $route := include "helm-mcp-lib.httpRoute.values" . | fromJson -}}
{{- if $route.enabled -}}
{{- $service := include "helm-mcp-lib.service.values" . | fromJson -}}
{{- $global := .Values.global | default dict -}}
{{- $parentRefs := $route.parentRefs | default (dig "gatewayApi" "parentRefs" list $global) -}}
{{- if not $parentRefs -}}
{{- fail "httpRoute.parentRefs (or global.gatewayApi.parentRefs) is required when httpRoute.enabled is true" -}}
{{- end -}}
{{- $hostnames := $route.hostnames -}}
{{- with dig "domain" "" $global -}}
{{- $hostnames = $hostnames | default (list (printf "%s.%s" (include "helm-mcp-lib.fullname" $) .)) -}}
{{- end -}}
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: {{ include "helm-mcp-lib.fullname" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" . | nindent 4 }}
    {{- with $route.labels }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
  {{- with $route.annotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  parentRefs:
    {{- toYaml $parentRefs | nindent 4 }}
  {{- with $hostnames }}
  hostnames:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  rules:
    {{- range include "helm-mcp-lib.httpRoute.resolveRules" (dict "rules" $route.rules "service" $service) | fromJsonArray }}
    -
      {{- with .rule.matches }}
      matches:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .rule.filters }}
      filters:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .rule.timeouts }}
      timeouts:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      backendRefs:
        - name: {{ include "helm-mcp-lib.fullname" $ }}
          port: {{ .port }}
    {{- end }}
{{- end -}}
{{- end -}}

{{- define "helm-mcp-lib.httpRoute.resolveRules" -}}
{{- $httpPort := int .service.port -}}
{{- $mcpPort := int .service.mcpPort -}}
{{- $rules := list -}}
{{- range $index, $rule := .rules -}}
  {{- $port := $httpPort -}}
  {{- $portName := "http" -}}
  {{- if hasKey $rule "backendPort" -}}
    {{- $backendPort := toString $rule.backendPort -}}
    {{- if and $mcpPort (eq $backendPort (toString $mcpPort)) -}}
      {{- $port = $mcpPort -}}
      {{- $portName = "mcp" -}}
    {{- else if ne $backendPort (toString $httpPort) -}}
      {{- fail (printf "httpRoute.rules[%d].backendPort must match service.port or service.mcpPort" $index) -}}
    {{- end -}}
  {{- end -}}
  {{- $rules = append $rules (dict "rule" $rule "port" $port "portName" $portName) -}}
{{- end -}}
{{- toJson $rules -}}
{{- end -}}

{{- define "helm-mcp-lib.httpRoute.backendPortNames" -}}
{{- $route := include "helm-mcp-lib.httpRoute.values" . | fromJson -}}
{{- $portNames := list -}}
{{- if $route.enabled -}}
  {{- $service := include "helm-mcp-lib.service.values" . | fromJson -}}
  {{- range include "helm-mcp-lib.httpRoute.resolveRules" (dict "rules" $route.rules "service" $service) | fromJsonArray -}}
    {{- $portNames = append $portNames .portName -}}
  {{- end -}}
{{- end -}}
{{- toJson ($portNames | uniq | sortAlpha) -}}
{{- end -}}

{{/*
The defaults of .Values.httpRoute. schemas/httpRoute.schema.json documents the
same values as its `default`s.
*/}}
{{- define "helm-mcp-lib.httpRoute.defaults" -}}
enabled: false
parentRefs: []
hostnames: []
rules:
  - matches:
      - path:
          type: PathPrefix
          value: /
annotations: {}
labels: {}
{{- end -}}

{{- define "helm-mcp-lib.httpRoute.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.httpRoute.defaults" . | fromYaml) (.Values.httpRoute | default dict)) -}}
{{- end -}}
