{{- define "workspace-manager.githubOAuth.direct" -}}
{{- $client := .Values.github.oauth.client -}}
{{- $legacy := .Values.githubOAuth -}}
{{- if or $client.id $client.secretKeyRef.name $client.providerName -}}
{{- if or $legacy.provider $legacy.clientID $legacy.clientSecretRef.name -}}
{{- fail "configure only one of github.oauth.client and githubOAuth" -}}
{{- end -}}
{{- dict "provider" (required "github.oauth.client.providerName is required" $client.providerName) "clientID" (required "github.oauth.client.id is required" $client.id) "clientSecretRef" (dict "name" (required "github.oauth.client.secretKeyRef.name is required" $client.secretKeyRef.name) "key" (required "github.oauth.client.secretKeyRef.key is required" $client.secretKeyRef.key)) | toJson -}}
{{- else -}}
{{- $legacy | toJson -}}
{{- end -}}
{{- end -}}
