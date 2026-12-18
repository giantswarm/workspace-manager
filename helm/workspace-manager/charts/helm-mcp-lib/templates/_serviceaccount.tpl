{{/*
The server's ServiceAccount while serviceAccount.create. Call with the root
context.
*/}}
{{- define "helm-mcp-lib.serviceAccount" -}}
{{- $serviceAccount := include "helm-mcp-lib.serviceAccount.values" . | fromJson -}}
{{- if $serviceAccount.create -}}
apiVersion: v1
kind: ServiceAccount
metadata:
  name: {{ include "helm-mcp-lib.serviceAccountName" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" . | nindent 4 }}
  {{- with $serviceAccount.annotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
automountServiceAccountToken: {{ $serviceAccount.automount }}
{{- end -}}
{{- end -}}

{{/*
The name the pod runs as: serviceAccount.name, else the fullname while the
chart creates the ServiceAccount, else the namespace's default.
*/}}
{{- define "helm-mcp-lib.serviceAccountName" -}}
{{- $serviceAccount := include "helm-mcp-lib.serviceAccount.values" . | fromJson -}}
{{- if $serviceAccount.create -}}
{{- $serviceAccount.name | default (include "helm-mcp-lib.fullname" .) -}}
{{- else -}}
{{- $serviceAccount.name | default "default" -}}
{{- end -}}
{{- end -}}

{{/*
The defaults of .Values.serviceAccount. schemas/serviceAccount.schema.json
documents the same values as its `default`s.
*/}}
{{- define "helm-mcp-lib.serviceAccount.defaults" -}}
create: true
name: ""
annotations: {}
automount: false
{{- end -}}

{{- define "helm-mcp-lib.serviceAccount.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.serviceAccount.defaults" . | fromYaml) (.Values.serviceAccount | default dict)) -}}
{{- end -}}
