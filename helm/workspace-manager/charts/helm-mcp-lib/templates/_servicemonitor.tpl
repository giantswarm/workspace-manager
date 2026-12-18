{{/*
The server's ServiceMonitor while observability.metrics.enabled and
observability.metrics.serviceMonitor.enabled: Prometheus scrapes /metrics on the Service's
metrics port. The observability.giantswarm.io/tenant label routes the series
to its tenant, so it is required. Call with the root context.
*/}}
{{- define "helm-mcp-lib.serviceMonitor" -}}
{{- $metrics := include "helm-mcp-lib.metrics.values" . | fromJson -}}
{{- $monitor := $metrics.serviceMonitor -}}
{{- if and $monitor.enabled $metrics.enabled -}}
{{- $tenant := required "observability.metrics.serviceMonitor.labels[observability.giantswarm.io/tenant] must be set" (index $monitor.labels "observability.giantswarm.io/tenant") -}}
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: {{ include "helm-mcp-lib.fullname" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" . | nindent 4 }}
    observability.giantswarm.io/tenant: {{ $tenant | quote }}
    {{- with omit $monitor.labels "observability.giantswarm.io/tenant" }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
spec:
  selector:
    matchLabels:
      {{- include "helm-mcp-lib.selectorLabels" . | nindent 6 }}
  endpoints:
    - port: metrics
      path: /metrics
      {{- with $monitor.interval }}
      interval: {{ . }}
      {{- end }}
{{- end -}}
{{- end -}}
