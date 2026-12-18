{{/*
The defaults of .Values.autoscaling, .Values.podDisruptionBudget and
.Values.verticalPodAutoscaler. schemas/<key>.schema.json documents the same
values as its `default`s.
*/}}
{{- define "helm-mcp-lib.autoscaling.defaults" -}}
enabled: false
minReplicas: 2
maxReplicas: 6
targetCPUUtilizationPercentage: 70
behavior: {}
{{- end -}}

{{- define "helm-mcp-lib.podDisruptionBudget.defaults" -}}
enabled: true
minAvailable: 1
unhealthyPodEvictionPolicy: AlwaysAllow
{{- end -}}

{{- define "helm-mcp-lib.verticalPodAutoscaler.defaults" -}}
enabled: false
updatePolicy:
  updateMode: Recreate
resourcePolicy:
  containerPolicies:
    - containerName: "*"
      controlledValues: RequestsOnly
recommenders: []
{{- end -}}

{{- define "helm-mcp-lib.autoscaling.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.autoscaling.defaults" . | fromYaml) (.Values.autoscaling | default dict)) -}}
{{- end -}}

{{- define "helm-mcp-lib.podDisruptionBudget.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.podDisruptionBudget.defaults" . | fromYaml) (.Values.podDisruptionBudget | default dict)) -}}
{{- end -}}

{{/*
A list in the chart's values replaces the default list: resourcePolicy's
containerPolicies is taken as a whole, not merged item by item.
*/}}
{{- define "helm-mcp-lib.verticalPodAutoscaler.values" -}}
{{- $values := .Values.verticalPodAutoscaler | default dict -}}
{{- $merged := mergeOverwrite (include "helm-mcp-lib.verticalPodAutoscaler.defaults" . | fromYaml) $values -}}
{{- with $values.resourcePolicy -}}
{{- $_ := set $merged "resourcePolicy" . -}}
{{- end -}}
{{- toJson $merged -}}
{{- end -}}

{{/*
The server's HorizontalPodAutoscaler (autoscaling/v2) while
autoscaling.enabled, scaling the Deployment on the CPU and memory utilization
of its requests. Call with the root context:

  {{ include "helm-mcp-lib.hpa" . }}
*/}}
{{- define "helm-mcp-lib.hpa" -}}
{{- $hpa := include "helm-mcp-lib.autoscaling.values" . | fromJson -}}
{{- if $hpa.enabled -}}
{{- include "helm-mcp-lib.autoscaling.check" . -}}
{{- if lt (int $hpa.maxReplicas) (int $hpa.minReplicas) -}}
{{- fail (printf "autoscaling.maxReplicas (%d) is less than autoscaling.minReplicas (%d)" (int $hpa.maxReplicas) (int $hpa.minReplicas)) -}}
{{- end -}}
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: {{ include "helm-mcp-lib.fullname" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" . | nindent 4 }}
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: {{ include "helm-mcp-lib.fullname" . }}
  minReplicas: {{ int $hpa.minReplicas }}
  maxReplicas: {{ int $hpa.maxReplicas }}
  {{- if or $hpa.targetCPUUtilizationPercentage $hpa.targetMemoryUtilizationPercentage }}
  metrics:
    {{- with $hpa.targetCPUUtilizationPercentage }}
    - type: Resource
      resource:
        name: cpu
        target:
          type: Utilization
          averageUtilization: {{ int . }}
    {{- end }}
    {{- with $hpa.targetMemoryUtilizationPercentage }}
    - type: Resource
      resource:
        name: memory
        target:
          type: Utilization
          averageUtilization: {{ int . }}
    {{- end }}
  {{- end }}
  {{- with $hpa.behavior }}
  behavior:
    {{- toYaml . | nindent 4 }}
  {{- end }}
{{- end -}}
{{- end -}}

{{/*
The server's PodDisruptionBudget (policy/v1) while podDisruptionBudget.enabled
and the Deployment runs more than one replica or autoscales: a budget on a
single replica would block every node drain. Call with the root context:

  {{ include "helm-mcp-lib.podDisruptionBudget" . }}
*/}}
{{- define "helm-mcp-lib.podDisruptionBudget" -}}
{{- $pdb := include "helm-mcp-lib.podDisruptionBudget.values" . | fromJson -}}
{{- $hpa := include "helm-mcp-lib.autoscaling.values" . | fromJson -}}
{{- $replicas := (include "helm-mcp-lib.workload.values" . | fromJson).replicaCount | int -}}
{{- if and $pdb.enabled (or $hpa.enabled (gt $replicas 1)) -}}
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: {{ include "helm-mcp-lib.fullname" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" . | nindent 4 }}
spec:
  {{- if not (kindIs "invalid" $pdb.maxUnavailable) }}
  maxUnavailable: {{ $pdb.maxUnavailable }}
  {{- else }}
  minAvailable: {{ $pdb.minAvailable }}
  {{- end }}
  unhealthyPodEvictionPolicy: {{ $pdb.unhealthyPodEvictionPolicy }}
  selector:
    matchLabels:
      {{- include "helm-mcp-lib.selectorLabels" . | nindent 6 }}
{{- end -}}
{{- end -}}

{{/*
The server's VerticalPodAutoscaler (autoscaling.k8s.io/v1) while
verticalPodAutoscaler.enabled. Call with the root context:

  {{ include "helm-mcp-lib.verticalPodAutoscaler" . }}
*/}}
{{- define "helm-mcp-lib.verticalPodAutoscaler" -}}
{{- $vpa := include "helm-mcp-lib.verticalPodAutoscaler.values" . | fromJson -}}
{{- if $vpa.enabled -}}
{{- include "helm-mcp-lib.autoscaling.check" . -}}
apiVersion: autoscaling.k8s.io/v1
kind: VerticalPodAutoscaler
metadata:
  name: {{ include "helm-mcp-lib.fullname" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" . | nindent 4 }}
spec:
  targetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: {{ include "helm-mcp-lib.fullname" . }}
  {{- with $vpa.updatePolicy }}
  updatePolicy:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- with $vpa.resourcePolicy }}
  resourcePolicy:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- with $vpa.recommenders }}
  recommenders:
    {{- toYaml . | nindent 4 }}
  {{- end }}
{{- end -}}
{{- end -}}

{{/*
Fails while the HorizontalPodAutoscaler scales on a resource the
VerticalPodAutoscaler also sets: both act on the same signal and work against
each other. A VerticalPodAutoscaler whose updateMode is Off only recommends, and
a container policy whose mode is Off sets nothing; either is allowed beside the
HorizontalPodAutoscaler.
*/}}
{{- define "helm-mcp-lib.autoscaling.check" -}}
{{- $hpa := include "helm-mcp-lib.autoscaling.values" . | fromJson -}}
{{- $vpa := include "helm-mcp-lib.verticalPodAutoscaler.values" . | fromJson -}}
{{- if and $hpa.enabled $vpa.enabled (ne (dig "updateMode" "Recreate" ($vpa.updatePolicy | default dict)) "Off") -}}
{{- $scaled := list -}}
{{- if $hpa.targetCPUUtilizationPercentage -}}{{- $scaled = append $scaled "cpu" -}}{{- end -}}
{{- if $hpa.targetMemoryUtilizationPercentage -}}{{- $scaled = append $scaled "memory" -}}{{- end -}}
{{- $policy := dict -}}
{{- $named := false -}}
{{- range (dig "containerPolicies" list ($vpa.resourcePolicy | default dict)) -}}
{{- if eq .containerName $.Chart.Name -}}
{{- $policy = . -}}
{{- $named = true -}}
{{- else if and (eq .containerName "*") (not $named) -}}
{{- $policy = . -}}
{{- end -}}
{{- end -}}
{{- if ne ($policy.mode | default "Auto") "Off" -}}
{{- range ($policy.controlledResources | default (list "cpu" "memory")) -}}
{{- if has . $scaled -}}
{{- fail (printf "autoscaling scales on %s, which verticalPodAutoscaler also sets: drop it from autoscaling, list only the other resource in the container policy's controlledResources, or set verticalPodAutoscaler.updatePolicy.updateMode to Off" .) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
