{{/*
The pod's securityContext, from .Values.podSecurityContext over the library's
defaults, which pass the restricted Pod Security Standard. No user ID is set:
the image's USER applies, and runAsNonRoot refuses one that is root. fsGroup
is a supplementary group of the server, so it reads the 0440 files of the
mounted Secrets whatever its user.
Call with the root context:

  securityContext:
    {{- include "helm-mcp-lib.podSecurityContext" . | nindent 8 }}
*/}}
{{- define "helm-mcp-lib.podSecurityContext" -}}
{{- toYaml (include "helm-mcp-lib.podSecurityContext.values" . | fromJson) -}}
{{- end -}}

{{/*
The defaults of .Values.podSecurityContext.
schemas/podSecurityContext.schema.json documents the same values as its
`default`.
*/}}
{{- define "helm-mcp-lib.podSecurityContext.defaults" -}}
fsGroup: 1000
runAsNonRoot: true
seccompProfile:
  type: RuntimeDefault
{{- end -}}

{{- define "helm-mcp-lib.podSecurityContext.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.podSecurityContext.defaults" . | fromYaml) (.Values.podSecurityContext | default dict)) -}}
{{- end -}}

{{/*
The server container's securityContext, from .Values.securityContext over the
library's defaults, which pass the restricted Pod Security Standard. Call with
the root context:

  securityContext:
    {{- include "helm-mcp-lib.securityContext" . | nindent 12 }}
*/}}
{{- define "helm-mcp-lib.securityContext" -}}
{{- toYaml (include "helm-mcp-lib.securityContext.values" . | fromJson) -}}
{{- end -}}

{{/*
The defaults of .Values.securityContext. schemas/securityContext.schema.json
documents the same values as its `default`.
*/}}
{{- define "helm-mcp-lib.securityContext.defaults" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
runAsNonRoot: true
capabilities:
  drop:
    - ALL
seccompProfile:
  type: RuntimeDefault
{{- end -}}

{{- define "helm-mcp-lib.securityContext.values" -}}
{{- toJson (mergeOverwrite (include "helm-mcp-lib.securityContext.defaults" . | fromYaml) (.Values.securityContext | default dict)) -}}
{{- end -}}

{{/*
The server container's livenessProbe, readinessProbe and startupProbe, each
from the value of the same name over the library's defaults: mcp-toolkit's
health handler, /healthz and /readyz on the container port named http. A
probe that sets exec, tcpSocket or grpc uses that handler instead of httpGet.
Call with the root context, at the container's indentation:

  containers:
    - name: server
      {{- include "helm-mcp-lib.probes" . | nindent 10 }}
*/}}
{{- define "helm-mcp-lib.probes" -}}
livenessProbe:
  {{- include "helm-mcp-lib.livenessProbe.values" . | fromJson | toYaml | nindent 2 }}
readinessProbe:
  {{- include "helm-mcp-lib.readinessProbe.values" . | fromJson | toYaml | nindent 2 }}
startupProbe:
  {{- include "helm-mcp-lib.startupProbe.values" . | fromJson | toYaml | nindent 2 }}
{{- end -}}

{{/*
The defaults of .Values.livenessProbe, .Values.readinessProbe and
.Values.startupProbe. schemas/<probe>.schema.json documents the same values as
its `default`. The startup probe allows 330 seconds before the liveness probe
takes over.
*/}}
{{- define "helm-mcp-lib.livenessProbe.defaults" -}}
httpGet:
  path: /healthz
  port: http
periodSeconds: 10
timeoutSeconds: 5
failureThreshold: 3
{{- end -}}

{{- define "helm-mcp-lib.readinessProbe.defaults" -}}
httpGet:
  path: /readyz
  port: http
periodSeconds: 10
timeoutSeconds: 5
failureThreshold: 3
{{- end -}}

{{- define "helm-mcp-lib.startupProbe.defaults" -}}
httpGet:
  path: /healthz
  port: http
periodSeconds: 10
timeoutSeconds: 5
failureThreshold: 33
{{- end -}}

{{- define "helm-mcp-lib.livenessProbe.values" -}}
{{- include "helm-mcp-lib.probe" (dict "defaults" (include "helm-mcp-lib.livenessProbe.defaults" . | fromYaml) "values" .Values.livenessProbe) -}}
{{- end -}}

{{- define "helm-mcp-lib.readinessProbe.values" -}}
{{- include "helm-mcp-lib.probe" (dict "defaults" (include "helm-mcp-lib.readinessProbe.defaults" . | fromYaml) "values" .Values.readinessProbe) -}}
{{- end -}}

{{- define "helm-mcp-lib.startupProbe.values" -}}
{{- include "helm-mcp-lib.probe" (dict "defaults" (include "helm-mcp-lib.startupProbe.defaults" . | fromYaml) "values" .Values.startupProbe) -}}
{{- end -}}

{{/*
A probe's values over its defaults, as JSON. A Probe takes one handler, so
the default httpGet is dropped when the values set another.
*/}}
{{- define "helm-mcp-lib.probe" -}}
{{- $values := .values | default dict -}}
{{- $probe := mergeOverwrite .defaults $values -}}
{{- if or (hasKey $values "exec") (hasKey $values "tcpSocket") (hasKey $values "grpc") -}}
{{- $probe = omit $probe "httpGet" -}}
{{- end -}}
{{- toJson $probe -}}
{{- end -}}
