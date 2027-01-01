{{- define "eye.fullname" -}}{{ .Release.Name }}-eye{{- end }}

{{- define "eye.databaseDriver" -}}
{{- if or .Values.dependencies.postgres.enabled .Values.server.databaseURL .Values.server.existingDatabaseSecret -}}postgres{{- else -}}sqlite{{- end -}}
{{- end -}}

{{- define "eye.databaseSecret" -}}
{{- default (include "eye.fullname" .) .Values.server.existingDatabaseSecret -}}
{{- end -}}

{{- define "eye.validateDatabase" -}}
{{- if not (has .Values.server.clientSessionMode (list "legacy" "dual" "strict")) -}}
{{- fail "server.clientSessionMode must be legacy, dual or strict" -}}
{{- end -}}
{{- if not (has .Values.server.databaseMigrationMode (list "startup" "external")) -}}
{{- fail "server.databaseMigrationMode must be startup or external; run migration-only separately" -}}
{{- end -}}
{{- if lt (int .Values.server.replicas) 1 -}}
{{- fail "server.replicas must be at least one" -}}
{{- end -}}
{{- if lt (int .Values.server.terminationGracePeriodSeconds) 30 -}}
{{- fail "server.terminationGracePeriodSeconds must be at least 30" -}}
{{- end -}}
{{- if gt (int .Values.server.replicas) 1 -}}
{{- if or .Values.dependencies.postgres.enabled (ne .Values.server.databaseMigrationMode "external") (not .Values.server.enablePostgresRLS) -}}
{{- fail "multiple server replicas require external PostgreSQL, external migration mode and enabled RLS" -}}
{{- end -}}
{{- if not (or .Values.server.existingDatabaseSecret (and .Values.server.databaseURL .Values.server.ingestDatabaseURL)) -}}
{{- fail "multiple server replicas require both runtime and ingestion database credentials" -}}
{{- end -}}
{{- end -}}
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

{{- define "eye.validateAutoscaling" -}}
{{- $hpa := .Values.server.autoscaling -}}
{{- if not (kindIs "bool" $hpa.enabled) -}}
{{- fail "server.autoscaling.enabled must be a boolean" -}}
{{- end -}}
{{- if $hpa.enabled -}}
{{- $min := toString .Values.server.replicas -}}
{{- $max := toString $hpa.maxReplicas -}}
{{- $target := toString $hpa.targetQueuePerReplica -}}
{{- if or (not (regexMatch "^[1-9][0-9]?$" $min)) (not (regexMatch "^[1-9][0-9]?$" $max)) (lt (int $min) 2) (le (int $max) (int $min)) (gt (int $max) 10) -}}
{{- fail "queue autoscaling requires integer 2 <= server.replicas < server.autoscaling.maxReplicas <= 10" -}}
{{- end -}}
{{- if or (not (regexMatch "^[1-9][0-9]{0,6}$" $target)) (gt (int $target) 1000000) -}}
{{- fail "server.autoscaling.targetQueuePerReplica must be an integer from 1 to 1000000" -}}
{{- end -}}
{{- if not (regexMatch "^[a-zA-Z_][a-zA-Z0-9_]{0,62}$" (toString $hpa.externalMetricName)) -}}
{{- fail "server.autoscaling.externalMetricName must identify the release-specific external queue metric" -}}
{{- end -}}
{{- $requests := default (dict) .Values.server.resources.requests -}}
{{- $limits := default (dict) .Values.server.resources.limits -}}
{{- range $resources := list $requests $limits -}}
{{- if or (not (regexMatch "^[1-9][0-9]{0,8}m?$" (toString $resources.cpu))) (not (regexMatch "^[1-9][0-9]{0,8}(Mi|Gi)$" (toString $resources.memory))) -}}
{{- fail "queue autoscaling requires positive CPU (cores or millicores) and memory (Mi or Gi) requests and limits" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
