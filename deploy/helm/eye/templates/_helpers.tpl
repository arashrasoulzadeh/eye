{{- define "eye.fullname" -}}{{ .Release.Name }}-eye{{- end }}

{{- define "eye.databaseDriver" -}}
{{- if or .Values.dependencies.postgres.enabled .Values.server.databaseURL .Values.server.existingDatabaseSecret -}}postgres{{- else -}}sqlite{{- end -}}
{{- end -}}

{{- define "eye.databaseSecret" -}}
{{- default (include "eye.fullname" .) .Values.server.existingDatabaseSecret -}}
{{- end -}}

{{- define "eye.validateDatabase" -}}
{{- if and .Values.server.existingDatabaseSecret (or .Values.server.databaseURL .Values.server.ingestDatabaseURL .Values.dependencies.postgres.enabled) -}}
{{- fail "server.existingDatabaseSecret cannot be combined with inline database URLs or bundled PostgreSQL" -}}
{{- end -}}
{{- if and .Values.server.ingestDatabaseURL (or (ne (include "eye.databaseDriver" .) "postgres") (ne .Values.server.databaseMigrationMode "external") (not .Values.server.enablePostgresRLS)) -}}
{{- fail "server.ingestDatabaseURL requires PostgreSQL, external migration mode and enabled RLS" -}}
{{- end -}}
{{- if and (eq .Values.server.databaseMigrationMode "external") (ne (include "eye.databaseDriver" .) "postgres") -}}
{{- fail "external migration mode requires PostgreSQL" -}}
{{- end -}}
{{- end -}}

{{- define "eye.authSecret" -}}
{{- default (include "eye.fullname" .) .Values.server.existingAuthSecret -}}
{{- end -}}

{{- define "eye.validateAuth" -}}
{{- if and .Values.server.existingAuthSecret (or .Values.server.adminKey .Values.server.apiKeySalt) -}}
{{- fail "server.existingAuthSecret cannot be combined with inline adminKey or apiKeySalt" -}}
{{- end -}}
{{- end -}}
