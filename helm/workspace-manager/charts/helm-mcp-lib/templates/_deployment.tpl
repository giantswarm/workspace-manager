{{/*
The server's Deployment, from the chart's values over the library's defaults.
Call with the root context:

  {{ include "helm-mcp-lib.deployment" . }}

or, to add what the chart computes itself, with a dict holding the root
context as ctx and any of these keys, each added after the library's own
entries and before the values of the same kind:

  env, envFrom, args, ports, volumeMounts, volumes, initContainers,
  containers, podAnnotations, podLabels

  {{ include "helm-mcp-lib.deployment" (dict "ctx" . "env" $env "volumes" $volumes) }}

The fragments below take the same argument, so a chart that writes its own
Deployment calls them one by one.
*/}}
{{- define "helm-mcp-lib.deployment" -}}
{{- $root := . -}}
{{- if hasKey . "ctx" -}}
{{- $root = .ctx -}}
{{- end -}}
{{- $workload := include "helm-mcp-lib.workload.values" $root | fromJson -}}
{{- $autoscaling := dig "enabled" false ($root.Values.autoscaling | default dict) -}}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "helm-mcp-lib.fullname" $root }}
  namespace: {{ $root.Release.Namespace }}
  labels:
    {{- include "helm-mcp-lib.labels" $root | nindent 4 }}
spec:
  {{- if not $autoscaling }}
  replicas: {{ int $workload.replicaCount }}
  {{- end }}
  revisionHistoryLimit: {{ int $workload.revisionHistoryLimit }}
  {{- with $workload.strategy }}
  strategy:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  selector:
    matchLabels:
      {{- include "helm-mcp-lib.selectorLabels" $root | nindent 6 }}
  template:
    {{- include "helm-mcp-lib.podTemplate" . | nindent 4 }}
{{- end -}}

{{/*
The Deployment's pod template: metadata and spec. Takes the root context or
the dict helm-mcp-lib.deployment takes.
*/}}
{{- define "helm-mcp-lib.podTemplate" -}}
{{- $root := . -}}
{{- $add := dict -}}
{{- if hasKey . "ctx" -}}
{{- $root = .ctx -}}
{{- $add = omit . "ctx" -}}
{{- end -}}
{{- $value := include "helm-mcp-lib.workload.values" $root | fromJson -}}
{{- $initContainers := concat ($add.initContainers | default list) $value.initContainers -}}
{{- $extraContainers := concat ($add.containers | default list) $value.extraContainers -}}
{{- $mcpPort := int (dig "mcpPort" 0 ($root.Values.service | default dict)) -}}
{{- if $mcpPort -}}
  {{- range $kind, $containers := dict "containers" $extraContainers "initContainers" $initContainers -}}
    {{- range $container := $containers -}}
      {{- $runsWithServer := or (eq $kind "containers") (eq $container.restartPolicy "Always") -}}
      {{- range $container.ports -}}
        {{- if eq .name "mcp" -}}
          {{- fail (printf "service.mcpPort reserves the container port name mcp, also used by container %q" $container.name) -}}
        {{- end -}}
        {{- if and $runsWithServer (eq $mcpPort (int .containerPort)) (eq (.protocol | default "TCP") "TCP") -}}
          {{- fail (printf "service.mcpPort %d conflicts with the TCP port in container %q" $mcpPort $container.name) -}}
        {{- end -}}
      {{- end -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- $annotations := dict -}}
{{- with (include "helm-mcp-lib.oauth.encryptionKey" $root | fromJson).checksum -}}
{{- $_ := set $annotations "checksum/oauth-encryption-key" . -}}
{{- end -}}
{{- $annotations = mergeOverwrite $annotations ($add.podAnnotations | default dict) $value.podAnnotations -}}
metadata:
  {{- with $annotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  labels:
    {{- include "helm-mcp-lib.labels" $root | nindent 4 }}
    {{- with mergeOverwrite (dict) ($add.podLabels | default dict) $value.podLabels }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
spec:
  serviceAccountName: {{ include "helm-mcp-lib.serviceAccountName" $root }}
  {{- with $value.imagePullSecrets }}
  imagePullSecrets:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- with $value.priorityClassName }}
  priorityClassName: {{ . }}
  {{- end }}
  {{- if not (kindIs "invalid" $value.terminationGracePeriodSeconds) }}
  terminationGracePeriodSeconds: {{ int $value.terminationGracePeriodSeconds }}
  {{- end }}
  securityContext:
    {{- include "helm-mcp-lib.podSecurityContext" $root | nindent 4 }}
  {{- with $initContainers }}
  initContainers:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  containers:
    - {{ include "helm-mcp-lib.container" . | nindent 6 | trim }}
    {{- with $extraContainers }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
  {{- with include "helm-mcp-lib.volumes" . | fromYamlArray }}
  volumes:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- with $value.nodeSelector }}
  nodeSelector:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- with $value.affinity }}
  affinity:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- with $value.tolerations }}
  tolerations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- with $value.topologySpreadConstraints }}
  topologySpreadConstraints:
    {{- toYaml . | nindent 4 }}
  {{- end }}
{{- end -}}

{{/*
The server container, named after the chart as in helm create. Its http port
is service.port. While service.mcpPort is set, the container also has an mcp
port. The Service targets both by name.
*/}}
{{- define "helm-mcp-lib.container" -}}
{{- $root := . -}}
{{- $add := dict -}}
{{- if hasKey . "ctx" -}}
{{- $root = .ctx -}}
{{- $add = omit . "ctx" -}}
{{- end -}}
{{- $workload := include "helm-mcp-lib.workload.values" $root | fromJson -}}
{{- $image := $workload.image -}}
{{- $service := include "helm-mcp-lib.service.values" $root | fromJson -}}
{{- $metrics := include "helm-mcp-lib.metrics.values" $root | fromJson -}}
{{- $args := concat $workload.args ($add.args | default list) $workload.extraArgs -}}
{{- $envFrom := concat ($add.envFrom | default list) $workload.extraEnvFrom -}}
{{- $resources := $workload.resources -}}
{{- $lifecycle := $workload.lifecycle -}}
name: {{ $root.Chart.Name }}
image: {{ include "helm-mcp-lib.image" $root | quote }}
imagePullPolicy: {{ $image.pullPolicy }}
{{- with $args }}
args:
  {{- toYaml . | nindent 2 }}
{{- end }}
ports:
  - name: http
    containerPort: {{ int $service.port }}
    protocol: TCP
  {{- if $service.mcpPort }}
    {{- $mcpPort := int $service.mcpPort }}
    {{- include "helm-mcp-lib.mcp.validatePort" (dict "port" $mcpPort "service" $service "metrics" $metrics) }}
    {{- range $index, $port := $add.ports }}
      {{- if eq $port.name "mcp" }}
        {{- fail (printf "service.mcpPort reserves the container port name mcp, also used by ports[%d]" $index) }}
      {{- end }}
      {{- if eq $mcpPort (int $port.containerPort) }}
        {{- fail (printf "service.mcpPort %d conflicts with the container port at ports[%d]" $mcpPort $index) }}
      {{- end }}
    {{- end }}
  - name: mcp
    containerPort: {{ $mcpPort }}
    protocol: TCP
  {{- end }}
  {{- if $metrics.enabled }}
  - name: metrics
    containerPort: {{ int $metrics.port }}
    protocol: TCP
  {{- end }}
  {{- with $add.ports }}
  {{- toYaml . | nindent 2 }}
  {{- end }}
{{- with include "helm-mcp-lib.container.env" . | fromYamlArray }}
env:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with $envFrom }}
envFrom:
  {{- toYaml . | nindent 2 }}
{{- end }}
securityContext:
  {{- include "helm-mcp-lib.securityContext" $root | nindent 2 }}
{{ include "helm-mcp-lib.probes" $root }}
{{- with $resources }}
resources:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with $lifecycle }}
lifecycle:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with include "helm-mcp-lib.volumeMounts" . | fromYamlArray }}
volumeMounts:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- end -}}

{{/*
The server's image reference: image.registry, image.repository (the chart's
name below giantswarm/ while empty), image.tag (the chart's appVersion while
empty) and, while set, image.digest. Call with the root context.
*/}}
{{- define "helm-mcp-lib.image" -}}
{{- $image := (include "helm-mcp-lib.workload.values" . | fromJson).image -}}
{{- $repository := $image.repository | default (printf "giantswarm/%s" .Chart.Name) -}}
{{- $reference := printf "%s:%s" $repository ($image.tag | default .Chart.AppVersion | toString) -}}
{{- with $image.registry -}}
{{- $reference = printf "%s/%s" . $reference -}}
{{- end -}}
{{- with $image.digest -}}
{{- if not (regexMatch "^sha256:[a-f0-9]{64}$" .) -}}
{{- fail (printf "image.digest: %q must be sha256:<64 hex digits>" .) -}}
{{- end -}}
{{- $reference = printf "%s@%s" $reference . -}}
{{- end -}}
{{- $reference -}}
{{- end -}}

{{/*
The server container's env: the pod's namespace, name and node from the
downward API, then mcp-oauth's, mcp-toolkit's, the OpenTelemetry SDK's and the
Go runtime's variables, then the chart's own, then extraEnv. A variable is rendered once,
where it is first defined; a name in extraEnv replaces the earlier variable of
that name, so an installation overrides any of them. Takes the root context
or the dict helm-mcp-lib.deployment takes.
*/}}
{{- define "helm-mcp-lib.container.env" -}}
{{- $root := . -}}
{{- $add := dict -}}
{{- if hasKey . "ctx" -}}
{{- $root = .ctx -}}
{{- $add = omit . "ctx" -}}
{{- end -}}
{{- $base := list
  (dict "name" "POD_NAMESPACE" "valueFrom" (dict "fieldRef" (dict "fieldPath" "metadata.namespace")))
  (dict "name" "POD_NAME" "valueFrom" (dict "fieldRef" (dict "fieldPath" "metadata.name")))
  (dict "name" "NODE_NAME" "valueFrom" (dict "fieldRef" (dict "fieldPath" "spec.nodeName")))
-}}
{{- $base = concat $base (include "helm-mcp-lib.oauth.env" $root | fromYamlArray) (include "helm-mcp-lib.mcp.env" $root | fromYamlArray) (include "helm-mcp-lib.observability.env" $root | fromYamlArray) (include "helm-mcp-lib.go.env" $root | fromYamlArray) ($add.env | default list) -}}
{{- $extra := (include "helm-mcp-lib.workload.values" $root | fromJson).extraEnv -}}
{{- $overridden := dict -}}
{{- range $extra -}}
{{- $_ := set $overridden .name true -}}
{{- end -}}
{{- $seen := dict -}}
{{- $env := list -}}
{{- range $base -}}
{{- if not (or (hasKey $seen .name) (hasKey $overridden .name)) -}}
{{- $_ := set $seen .name true -}}
{{- $env = append $env . -}}
{{- end -}}
{{- end -}}
{{- with concat $env $extra -}}
{{- toYaml . -}}
{{- end -}}
{{- end -}}

{{/*
The server container's volumeMounts: mcp-oauth's files, /tmp, the chart's own,
then volumeMounts. /tmp is an emptyDir, since the root filesystem is read-only
by default; it is left out while another mount uses that path. Takes the root
context or the dict helm-mcp-lib.deployment takes.
*/}}
{{- define "helm-mcp-lib.volumeMounts" -}}
{{- $root := . -}}
{{- $add := dict -}}
{{- if hasKey . "ctx" -}}
{{- $root = .ctx -}}
{{- $add = omit . "ctx" -}}
{{- end -}}
{{- $workload := include "helm-mcp-lib.workload.values" $root | fromJson -}}
{{- $own := concat ($add.volumeMounts | default list) $workload.volumeMounts -}}
{{- $mounts := include "helm-mcp-lib.oauth.volumeMounts" $root | fromYamlArray -}}
{{- if eq (include "helm-mcp-lib.tmp.enabled" $own) "true" -}}
{{- $mounts = append $mounts (dict "name" "tmp" "mountPath" "/tmp") -}}
{{- end -}}
{{- with concat $mounts $own -}}
{{- toYaml . -}}
{{- end -}}
{{- end -}}

{{/*
The pod's volumes: mcp-oauth's files, the /tmp emptyDir while
helm-mcp-lib.volumeMounts mounts it, the chart's own, then volumes. Takes the
root context or the dict helm-mcp-lib.deployment takes.
*/}}
{{- define "helm-mcp-lib.volumes" -}}
{{- $root := . -}}
{{- $add := dict -}}
{{- if hasKey . "ctx" -}}
{{- $root = .ctx -}}
{{- $add = omit . "ctx" -}}
{{- end -}}
{{- $workload := include "helm-mcp-lib.workload.values" $root | fromJson -}}
{{- $own := concat ($add.volumeMounts | default list) $workload.volumeMounts -}}
{{- $volumes := include "helm-mcp-lib.oauth.volumes" $root | fromYamlArray -}}
{{- if eq (include "helm-mcp-lib.tmp.enabled" $own) "true" -}}
{{- $volumes = append $volumes (dict "name" "tmp" "emptyDir" dict) -}}
{{- end -}}
{{- with concat $volumes ($add.volumes | default list) $workload.volumes -}}
{{- toYaml . -}}
{{- end -}}
{{- end -}}

{{/*
"true" while none of the given volumeMounts uses /tmp.
*/}}
{{- define "helm-mcp-lib.tmp.enabled" -}}
{{- $free := true -}}
{{- range . -}}
{{- if eq (trimSuffix "/" .mountPath) "/tmp" -}}
{{- $free = false -}}
{{- end -}}
{{- end -}}
{{- $free -}}
{{- end -}}

{{/*
The defaults of the workload's values, one key each. schemas/<key>.schema.json
documents the same value as its `default`.
*/}}
{{- define "helm-mcp-lib.workload.defaults" -}}
replicaCount: 1
revisionHistoryLimit: 3
strategy: {}
image:
  registry: gsoci.azurecr.io
  repository: ""
  tag: ""
  digest: ""
  pullPolicy: IfNotPresent
imagePullSecrets: []
podAnnotations: {}
podLabels: {}
resources:
  requests:
    cpu: 50m
    memory: 128Mi
    ephemeral-storage: 64Mi
  limits:
    cpu: 500m
    memory: 256Mi
    ephemeral-storage: 256Mi
goSettings:
  goMemLimitFactor: 0.85
  gogc: 80
nodeSelector: {}
tolerations: []
affinity: {}
topologySpreadConstraints: []
priorityClassName: ""
terminationGracePeriodSeconds: null
lifecycle: {}
args: []
extraArgs: []
extraEnv: []
extraEnvFrom: []
volumes: []
volumeMounts: []
initContainers: []
extraContainers: []
{{- end -}}

{{/*
The workload's values over their defaults, as one JSON object: a map is merged
over the default map, any other value replaces it. Call with the root context.
*/}}
{{- define "helm-mcp-lib.workload.values" -}}
{{- $values := .Values -}}
{{- $merged := dict -}}
{{- range $key, $default := include "helm-mcp-lib.workload.defaults" . | fromYaml -}}
{{- $value := $default -}}
{{- if hasKey $values $key -}}
{{- $set := get $values $key -}}
{{- if and (kindIs "map" $default) (kindIs "map" $set) -}}
{{- $value = mergeOverwrite (deepCopy $default) $set -}}
{{- else if not (kindIs "invalid" $set) -}}
{{- $value = $set -}}
{{- end -}}
{{- end -}}
{{- $_ := set $merged $key $value -}}
{{- end -}}
{{- toJson $merged -}}
{{- end -}}

{{/*
One workload value over its default, as JSON. Call with a dict of the root
context as ctx and the value's key.
*/}}
{{- define "helm-mcp-lib.workload.value" -}}
{{- toJson (get (include "helm-mcp-lib.workload.values" .ctx | fromJson) .key) -}}
{{- end -}}

{{/*
The Go runtime's GOMEMLIMIT and GOGC, as tempo-distributed sets them: GOMEMLIMIT
is goSettings.goMemLimitFactor of the server container's memory limit, so the
garbage collector works harder before the kernel kills the container, and GOGC
is goSettings.gogc. 0 leaves either out, as does a memory limit that is not set.
GOMAXPROCS needs nothing: Go 1.25 and later read the container's CPU limit.
Call with the root context.
*/}}
{{- define "helm-mcp-lib.go.env" -}}
{{- $workload := include "helm-mcp-lib.workload.values" . | fromJson -}}
{{- $go := $workload.goSettings | default dict -}}
{{- $env := list -}}
{{- $factor := $go.goMemLimitFactor | default 0 | float64 -}}
{{- with dig "limits" "memory" "" ($workload.resources | default dict) -}}
{{- if gt $factor 0.0 -}}
{{- $mib := include "helm-mcp-lib.quantityToMiB" . | int -}}
{{- $env = append $env (dict "name" "GOMEMLIMIT" "value" (printf "%dMiB" (mulf $mib $factor | floor | int))) -}}
{{- end -}}
{{- end -}}
{{- with $go.gogc | default 0 | int -}}
{{- $env = append $env (dict "name" "GOGC" "value" (toString .)) -}}
{{- end -}}
{{- with $env -}}
{{- toYaml . -}}
{{- end -}}
{{- end -}}

{{/*
A Kubernetes memory quantity in MiB, rounded down: a plain number of bytes, or
one with a decimal (k, M, G, T) or binary (Ki, Mi, Gi, Ti) suffix.
*/}}
{{- define "helm-mcp-lib.quantityToMiB" -}}
{{- if not (kindIs "string" .) -}}
{{- divf (float64 .) 1048576.0 | floor | int -}}
{{- else -}}
{{- $quantity := . -}}
{{- $match := regexFindAll "^([0-9]+(?:\\.[0-9]+)?)(Ki|Mi|Gi|Ti|k|M|G|T)?$" $quantity 1 -}}
{{- if not $match -}}
{{- fail (printf "resources.limits.memory: %q is not a memory quantity the library reads (bytes, or k, M, G, T, Ki, Mi, Gi, Ti)" $quantity) -}}
{{- end -}}
{{- $number := regexReplaceAll "[A-Za-z]+$" $quantity "" | float64 -}}
{{- $unit := regexReplaceAll "^[0-9.]+" $quantity "" -}}
{{- $bytes := dict "" 1.0 "k" 1000.0 "M" 1000000.0 "G" 1000000000.0 "T" 1000000000000.0 "Ki" 1024.0 "Mi" 1048576.0 "Gi" 1073741824.0 "Ti" 1099511627776.0 -}}
{{- divf (mulf $number (get $bytes $unit)) 1048576.0 | floor | int -}}
{{- end -}}
{{- end -}}
