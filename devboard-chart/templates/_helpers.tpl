{{/* Common labels on every object. */}}
{{- define "devboard.labels" -}}
app.kubernetes.io/part-of: devboard
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end }}

{{/* Database host: the in-cluster Service, or the external server. */}}
{{- define "devboard.dbHost" -}}
{{- if eq .Values.database.mode "external" -}}
{{- required "database.host is required when database.mode=external" .Values.database.host -}}
{{- else -}}
postgres
{{- end -}}
{{- end }}

{{/* Everything in POSTGRES_URL except the credentials. */}}
{{- define "devboard.dbTarget" -}}
{{ include "devboard.dbHost" . }}:{{ .Values.database.port }}/{{ .Values.database.name }}?sslmode={{ .Values.database.sslmode }}
{{- end }}

{{/* Restricted pod security context (backend, frontend). */}}
{{- define "devboard.podSecurityContext" -}}
{{- if .Values.securityContext.enabled }}
securityContext:
  runAsNonRoot: true
  seccompProfile:
    type: RuntimeDefault
{{- end }}
{{- end }}

{{/* Restricted container security context. Pass the uid as an int. */}}
{{- define "devboard.containerSecurityContext" -}}
securityContext:
  runAsUser: {{ . }}
  runAsGroup: {{ . }}
  allowPrivilegeEscalation: false
  readOnlyRootFilesystem: true
  capabilities:
    drop: ["ALL"]
{{- end }}
