{{/*
The defaults of .Values.observability.otel. schemas/otel.schema.json documents
the same values as its `default`s.
*/}}
{{- define "helm-mcp-lib.otel.defaults" -}}
endpoint: ""
protocol: grpc
headers: ""
resourceAttributes: ""
sampler: parentbased_traceidratio
samplerArg: "0.1"
{{- end -}}

{{- define "helm-mcp-lib.otel.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.otel.defaults" . | fromYaml) (dig "otel" dict (.Values.observability | default dict))) -}}
{{- end -}}

{{/*
Container env entries for the OpenTelemetry SDK, which mcp-toolkit's telemetry
module configures from the standard OTEL_* variables.

While observability.otel.endpoint is set: the OTLP exporter's endpoint,
protocol and headers, the trace sampler, and OTEL_RESOURCE_ATTRIBUTES with the
pod's namespace, name and node from the downward API, then
observability.otel.resourceAttributes. The downward-API variables come first:
Kubernetes expands $(VAR) only from variables defined before it.

Always: OTEL_METRICS_EXPORTER, prometheus on 0.0.0.0 and
observability.metrics.port while observability.metrics.enabled, else none.

Call with the root context:

  env:
    {{- include "helm-mcp-lib.observability.env" . | nindent 12 }}
*/}}
{{- define "helm-mcp-lib.observability.env" -}}
{{- $otel := include "helm-mcp-lib.otel.values" . | fromJson -}}
{{- $metrics := include "helm-mcp-lib.metrics.values" . | fromJson -}}
{{- $env := list -}}
{{- with $otel.endpoint -}}
{{- if not (regexMatch "^https?://[^/?#]+" .) -}}
{{- fail (printf "observability.otel.endpoint: %q must be an http or https URL" .) -}}
{{- end -}}
{{- $env = append $env (dict "name" "POD_NAMESPACE" "valueFrom" (dict "fieldRef" (dict "fieldPath" "metadata.namespace"))) -}}
{{- $env = append $env (dict "name" "POD_NAME" "valueFrom" (dict "fieldRef" (dict "fieldPath" "metadata.name"))) -}}
{{- $env = append $env (dict "name" "NODE_NAME" "valueFrom" (dict "fieldRef" (dict "fieldPath" "spec.nodeName"))) -}}
{{- $env = append $env (dict "name" "OTEL_EXPORTER_OTLP_ENDPOINT" "value" .) -}}
{{- $env = append $env (dict "name" "OTEL_EXPORTER_OTLP_PROTOCOL" "value" $otel.protocol) -}}
{{- with $otel.headers -}}
{{- $env = append $env (dict "name" "OTEL_EXPORTER_OTLP_HEADERS" "value" .) -}}
{{- end -}}
{{- with $otel.sampler -}}
{{- $env = append $env (dict "name" "OTEL_TRACES_SAMPLER" "value" .) -}}
{{- end -}}
{{- with $otel.samplerArg -}}
{{- $env = append $env (dict "name" "OTEL_TRACES_SAMPLER_ARG" "value" (toString .)) -}}
{{- end -}}
{{- $attributes := "k8s.namespace.name=$(POD_NAMESPACE),k8s.pod.name=$(POD_NAME),k8s.node.name=$(NODE_NAME)" -}}
{{- with $otel.resourceAttributes -}}
{{- $attributes = printf "%s,%s" $attributes . -}}
{{- end -}}
{{- $env = append $env (dict "name" "OTEL_RESOURCE_ATTRIBUTES" "value" $attributes) -}}
{{- end -}}
{{- if $metrics.enabled -}}
{{- $env = append $env (dict "name" "OTEL_METRICS_EXPORTER" "value" "prometheus") -}}
{{- $env = append $env (dict "name" "OTEL_EXPORTER_PROMETHEUS_HOST" "value" "0.0.0.0") -}}
{{- $env = append $env (dict "name" "OTEL_EXPORTER_PROMETHEUS_PORT" "value" (toString (int $metrics.port))) -}}
{{- else -}}
{{- $env = append $env (dict "name" "OTEL_METRICS_EXPORTER" "value" "none") -}}
{{- end -}}
{{- toYaml $env -}}
{{- end -}}
