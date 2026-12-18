{{/*
The consuming chart's name: nameOverride, else the chart's own name.
*/}}
{{- define "helm-mcp-lib.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
The consuming chart's fullname, computed like `helm create` does.
*/}}
{{- define "helm-mcp-lib.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
The chart name and version for helm.sh/chart. A label value is at most 63
characters and begins and ends alphanumeric: the cut of a long version (a
branch build's version, or the <version>+<digest> helm-controller installs) can
land on any run of ".", "_" (from "+") and "-", so the whole run is trimmed.
*/}}
{{- define "helm-mcp-lib.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimAll "-._" -}}
{{- end -}}

{{/*
The labels a Deployment selects its pods by. A Deployment's selector is
immutable, so these never change.
*/}}
{{- define "helm-mcp-lib.selectorLabels" -}}
app.kubernetes.io/name: {{ include "helm-mcp-lib.name" . | quote }}
app.kubernetes.io/instance: {{ .Release.Name | quote }}
{{- end -}}

{{/*
The labels of every object: the selector labels, the recommended Kubernetes
and Helm labels, and the owning team from the chart's
io.giantswarm.application.team annotation.
*/}}
{{- define "helm-mcp-lib.labels" -}}
{{ include "helm-mcp-lib.selectorLabels" . }}
{{- with .Chart.AppVersion }}
app.kubernetes.io/version: {{ . | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service | quote }}
helm.sh/chart: {{ include "helm-mcp-lib.chart" . | quote }}
{{- with index (.Chart.Annotations | default dict) "io.giantswarm.application.team" }}
application.giantswarm.io/team: {{ . | quote }}
{{- end }}
{{- end -}}
