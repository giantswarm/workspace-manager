{{/*
The server's Service: the http port, the mcp port while service.mcpPort is
set, the metrics port while observability.metrics.enabled, then
service.extraPorts. Call with the root context.
*/}}
{{- define "helm-mcp-lib.service" -}}
{{- $service := include "helm-mcp-lib.service.values" . | fromJson -}}
{{- $metrics := include "helm-mcp-lib.metrics.values" . | fromJson -}}
{{- $mcpPort := int $service.mcpPort -}}
{{- if $mcpPort -}}
  {{- include "helm-mcp-lib.mcp.validatePort" (dict "port" $mcpPort "service" $service "metrics" $metrics) -}}
  {{- range $index, $port := $service.extraPorts -}}
    {{- if eq $mcpPort (int $port.port) -}}
      {{- fail (printf "service.mcpPort %d conflicts with the port at service.extraPorts[%d]" $mcpPort $index) -}}
    {{- end -}}
    {{- if eq $port.name "mcp" -}}
      {{- fail (printf "service.mcpPort reserves the port name mcp, also used by service.extraPorts[%d]" $index) -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
apiVersion: v1
kind: Service
metadata:
  name: {{ include "helm-mcp-lib.fullname" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" . | nindent 4 }}
spec:
  type: {{ $service.type }}
  ports:
    - name: http
      port: {{ int $service.port }}
      targetPort: http
      protocol: TCP
    {{- if $mcpPort }}
    - name: mcp
      port: {{ $mcpPort }}
      targetPort: mcp
      protocol: TCP
    {{- end }}
    {{- if $metrics.enabled }}
    - name: metrics
      port: {{ int $metrics.port }}
      targetPort: metrics
      protocol: TCP
    {{- end }}
    {{- with $service.extraPorts }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
  selector:
    {{- include "helm-mcp-lib.selectorLabels" . | nindent 4 }}
{{- end -}}

{{/*
Validate the dedicated MCP port against the built-in HTTP and metrics ports.
Both the Service and server container can be rendered independently.
*/}}
{{- define "helm-mcp-lib.mcp.validatePort" -}}
{{- if eq .port (int .service.port) -}}
  {{- fail (printf "service.mcpPort %d conflicts with service.port" .port) -}}
{{- end -}}
{{- if and .metrics.enabled (eq .port (int .metrics.port)) -}}
  {{- fail (printf "service.mcpPort %d conflicts with observability.metrics.port" .port) -}}
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.service. schemas/service.schema.json documents the same
values as its `default`s.
*/}}
{{- define "helm-mcp-lib.service.defaults" -}}
type: ClusterIP
port: 8080
extraPorts: []
{{- end -}}

{{- define "helm-mcp-lib.service.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.service.defaults" . | fromYaml) (.Values.service | default dict)) -}}
{{- end -}}

{{/*
The name of the container port serving MCP. Call with the root context.
*/}}
{{- define "helm-mcp-lib.mcp.portName" -}}
{{- if dig "mcpPort" 0 (.Values.service | default dict) -}}
mcp
{{- else -}}
http
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.observability.metrics. schemas/metrics.schema.json
documents the same values as its `default`s.
*/}}
{{- define "helm-mcp-lib.metrics.defaults" -}}
enabled: true
port: 9464
serviceMonitor:
  enabled: false
  interval: 60s
  labels:
    observability.giantswarm.io/tenant: giantswarm
{{- end -}}

{{- define "helm-mcp-lib.metrics.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.metrics.defaults" . | fromYaml) (dig "metrics" dict (.Values.observability | default dict))) -}}
{{- end -}}
