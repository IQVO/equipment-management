{{/*
Expand the name of the chart.
*/}}
{{- define "equipment-management.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "equipment-management.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Chart name and version as used by the chart label.
*/}}
{{- define "equipment-management.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "equipment-management.labels" -}}
helm.sh/chart: {{ include "equipment-management.chart" . }}
{{ include "equipment-management.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels. Shared by every pod this release creates, so the Deployment and the Service ALSO pin
app.kubernetes.io/component (api): a Service selecting on these two alone would select every component a later
change adds (tests/test_service_selectors.py).
*/}}
{{- define "equipment-management.selectorLabels" -}}
app.kubernetes.io/name: {{ include "equipment-management.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "equipment-management.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "equipment-management.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Name of the Secret holding DATABASE_URL: the operator's own (database.existingSecret) or the one this chart creates from
database.url (secret.yaml).
*/}}
{{- define "equipment-management.databaseSecretName" -}}
{{- if .Values.database.existingSecret }}
{{- .Values.database.existingSecret }}
{{- else }}
{{- include "equipment-management.fullname" . }}-database
{{- end }}
{{- end }}

{{/*
Image reference.
*/}}
{{- define "equipment-management.image" -}}
{{ .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}
{{- end }}

{{/*
service.version: serviceVersion when set, else the image tag, else the chart appVersion. Never a literal of its own.
*/}}
{{- define "equipment-management.serviceVersion" -}}
{{- .Values.serviceVersion | default .Values.image.tag | default .Chart.AppVersion -}}
{{- end -}}

{{/*
The observability env: ENVIRONMENT (deployment.environment.name) and SERVICE_VERSION always;
OTEL_EXPORTER_OTLP_ENDPOINT and OTEL_SERVICE_NAME only while otel.enabled (off = the binary keeps its defaults and exports
to nothing reachable, costing telemetry only).
*/}}
{{- define "equipment-management.telemetryEnv" -}}
- name: ENVIRONMENT
  value: {{ .Values.environment | quote }}
- name: SERVICE_VERSION
  value: {{ include "equipment-management.serviceVersion" . | quote }}
{{- if .Values.otel.enabled }}
- name: OTEL_EXPORTER_OTLP_ENDPOINT
  value: {{ .Values.otel.endpoint | quote }}
- name: OTEL_SERVICE_NAME
  value: {{ .Values.otel.serviceName | quote }}
{{- end }}
{{- end -}}

{{/*
MANDATORY: Postgres is the only runtime. cmd/api exits at boot without DATABASE_URL; there is no in-memory mode. Fails the
render naming the values instead of crash-looping.
*/}}
{{- define "equipment-management.requireDatabase" -}}
{{- if not (or .Values.database.url .Values.database.existingSecret) -}}
{{- fail "equipment-management requires database.url or database.existingSecret to be set (DATABASE_URL): the service runs on real Postgres only and exits at boot without it." -}}
{{- end -}}
{{- end -}}

{{/*
MANDATORY: Kafka is the only runtime. cmd/api exits at boot without KAFKA_BROKERS: the outbox relay publishes to it. There is
no default broker, no log sink and no way to switch Kafka off. kafka.enabled is kept only so values written for the sibling
charts still render: it may be true, never false.
*/}}
{{- define "equipment-management.requireKafka" -}}
{{- $_ := required "equipment-management requires kafka.brokers to be set (KAFKA_BROKERS, comma-separated): the service runs on real Kafka only and exits at boot without it." .Values.kafka.brokers -}}
{{- if and (hasKey .Values.kafka "enabled") (or (not .Values.kafka.enabled) (eq (toString .Values.kafka.enabled) "false")) -}}
{{- fail "kafka.enabled is false — Kafka cannot be switched off: the service runs on real Kafka only. Drop the key or set it to true and set kafka.brokers." -}}
{{- end -}}
{{- end -}}

{{/*
extraEnv may not smuggle a different runtime in (EVENT_PUBLISHER or any *_MODE name: the service has none), redefine a
variable the chart owns (ENVIRONMENT, SERVICE_VERSION, OTEL_*), or redefine a variable a dedicated value renders: a second
definition has an undefined winner. `owned` is the list of every variable the chart renders itself.
*/}}
{{- define "equipment-management.requireCleanExtraEnv" -}}
{{- $owned := list "HTTP_ADDR" "LOG_LEVEL" "SHUTDOWN_DRAIN_DELAY" "IDEMPOTENCY_PURGE_INTERVAL" "SESSION_SWEEP_INTERVAL" "KAFKA_BROKERS" "OUTBOX_RELAY_INTERVAL" "OUTBOX_BATCH_SIZE" "OUTBOX_MAX_ATTEMPTS" "OUTBOX_RETENTION" "DATABASE_URL" "MIGRATIONS_DATABASE_URL" "ENVIRONMENT" "SERVICE_VERSION" "OTEL_EXPORTER_OTLP_ENDPOINT" "OTEL_SERVICE_NAME" -}}
{{- range .Values.extraEnv -}}
{{- $name := toString .name -}}
{{- if or (eq $name "EVENT_PUBLISHER") (hasSuffix "_MODE" $name) -}}
{{- fail (printf "extraEnv sets %s — equipment-management has no publisher or mode switch: it runs on real Postgres and real Kafka only." $name) -}}
{{- end -}}
{{- if has $name $owned -}}
{{- fail (printf "extraEnv sets %s — the chart owns it: use the dedicated value (config.*, kafka.brokers, database.*, environment, serviceVersion, otel.*) instead." $name) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
A Go duration ("5s", "1m30s", "500ms", "2h", "0") in whole seconds, rounded up. Only the units the config values use are
read (ms, s, m, h); anything else fails the render naming the value. Call with (dict "name" "<value name>" "raw" "<string>").
*/}}
{{- define "equipment-management.durationSeconds" -}}
{{- $raw := toString .raw -}}
{{- if eq $raw "0" -}}0
{{- else -}}
{{- $parts := regexFindAll "[0-9]+(\\.[0-9]+)?(ms|s|m|h)" $raw -1 -}}
{{- if or (not $parts) (ne (join "" $parts) $raw) -}}
{{- fail (printf "%s is %q — want a Go duration made of ms, s, m and h parts, for example 5s or 1m30s." .name $raw) -}}
{{- end -}}
{{- $total := 0.0 -}}
{{- range $p := $parts -}}
{{- $num := regexFind "^[0-9]+(\\.[0-9]+)?" $p -}}
{{- $unit := trimPrefix $num $p -}}
{{- $n := float64 $num -}}
{{- if eq $unit "ms" }}{{ $total = addf $total (divf $n 1000.0) }}{{ end -}}
{{- if eq $unit "s" }}{{ $total = addf $total $n }}{{ end -}}
{{- if eq $unit "m" }}{{ $total = addf $total (mulf $n 60.0) }}{{ end -}}
{{- if eq $unit "h" }}{{ $total = addf $total (mulf $n 3600.0) }}{{ end -}}
{{- end -}}
{{- $total | ceil | int -}}
{{- end -}}
{{- end -}}

{{/*
The shutdown of cmd/api is sequential, so its bounds ADD UP (cmd/api/main.go and wire.go, ADR 0011 decision 17):

  SHUTDOWN_DRAIN_DELAY        config.shutdownDrainDelay (default 5 s; the binary refuses more than 5 m)
  + 10 s                      the HTTP drain (drainTimeout)
  + 15 s                      the relay stops after the send in flight (the Kafka SendTimeout)
  + 10 s                      the purge loop stops after its pass in flight (one statement, the pool's StatementTimeout)
  + 10 s                      the session sweep stops after its pass in flight (the same bound)
  + 5 s                       the telemetry flush on exit

= drain delay + 50 s, 55 s at the default. A grace period that is not GREATER SIGKILLs the pod while the relay's send is in
flight (the row may be published and not marked: the next start republishes it with the same event id). Prints the sum.
*/}}
{{- define "equipment-management.shutdownBoundSeconds" -}}
{{- $drain := include "equipment-management.durationSeconds" (dict "name" "config.shutdownDrainDelay" "raw" (include "equipment-management.drainDelay" .)) | int -}}
{{- if gt $drain 300 -}}
{{- fail (printf "config.shutdownDrainDelay is %q — the binary refuses a drain delay above 5m at boot." .Values.config.shutdownDrainDelay) -}}
{{- end -}}
{{- add $drain 10 15 10 10 5 -}}
{{- end -}}

{{/*
SHUTDOWN_DRAIN_DELAY as the chart renders it: the value, "5s" (the binary's default) when it is empty. A bare 0 (YAML
number) is a value, not an empty one.
*/}}
{{- define "equipment-management.drainDelay" -}}
{{- $v := .Values.config.shutdownDrainDelay -}}
{{- if or (kindIs "invalid" $v) (eq (toString $v) "") -}}5s{{- else -}}{{- toString $v -}}{{- end -}}
{{- end -}}

{{- define "equipment-management.requireGracePeriod" -}}
{{- $bound := include "equipment-management.shutdownBoundSeconds" . | int -}}
{{- if le (int .Values.terminationGracePeriodSeconds) $bound -}}
{{- fail (printf "terminationGracePeriodSeconds is %v — it must be greater than %v s: the drain delay (%s) + 10 s HTTP drain + 15 s relay send + 10 s purge pass + 10 s sweep pass + 5 s telemetry flush. A shorter grace period SIGKILLs the relay mid-send." .Values.terminationGracePeriodSeconds $bound (include "equipment-management.drainDelay" .)) -}}
{{- end -}}
{{- end -}}

{{/*
Name of the read-only MCP server's Deployment and Service.
*/}}
{{- define "equipment-management.mcpFullname" -}}
{{- printf "%s-mcp" (include "equipment-management.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
The read-only MCP server (cmd/mcp, ADR 0014) is a second pod and shuts down on its own bounds, which ADD UP: the preStop sleep
that lets the endpoint leave the Agent Router first (10 s, the Deployment's lifecycle), the HTTP drain (10 s, shutdownTimeout in
cmd/mcp/main.go) and the telemetry flush (5 s) = 25 s. The grace period must be GREATER, or the pod is SIGKILLed mid-read.
*/}}
{{- define "equipment-management.mcpShutdownBoundSeconds" -}}25{{- end -}}

{{/*
mcp.* refusals, checked whatever mcp.enabled says for the extraEnv list (a value that would be a mistake the day it is switched
on) and, when it is on, for the replica count and the grace period. mcp.extraEnv may not smuggle a mode or publisher switch in,
redefine a variable the chart renders for the pod, or add a Kafka or outbox variable: the binary never dials Kafka.
*/}}
{{- define "equipment-management.requireMcp" -}}
{{- $m := .Values.mcp -}}
{{- if $m.enabled -}}
{{- if lt (int $m.replicaCount) 1 -}}
{{- fail (printf "mcp.replicaCount is %v — it must be at least 1 when mcp.enabled is true." $m.replicaCount) -}}
{{- end -}}
{{- $bound := include "equipment-management.mcpShutdownBoundSeconds" . | int -}}
{{- if le (int $m.terminationGracePeriodSeconds) $bound -}}
{{- fail (printf "mcp.terminationGracePeriodSeconds is %v — it must be greater than %v s: the 10 s preStop sleep + the 10 s HTTP drain + the 5 s telemetry flush. A shorter grace period SIGKILLs the pod mid-read." $m.terminationGracePeriodSeconds $bound) -}}
{{- end -}}
{{- end -}}
{{- $owned := list "DATABASE_URL" "MIGRATIONS_DATABASE_URL" "MCP_ADDR" "LOG_LEVEL" "ENVIRONMENT" "SERVICE_VERSION" "OTEL_EXPORTER_OTLP_ENDPOINT" "OTEL_SERVICE_NAME" -}}
{{- range $m.extraEnv -}}
{{- $name := toString .name -}}
{{- if or (eq $name "EVENT_PUBLISHER") (hasSuffix "_MODE" $name) -}}
{{- fail (printf "mcp.extraEnv sets %s — equipment-management has no publisher or mode switch: it runs on real Postgres only." $name) -}}
{{- end -}}
{{- if or (hasPrefix "KAFKA_" $name) (hasPrefix "OUTBOX_" $name) -}}
{{- fail (printf "mcp.extraEnv sets %s — the MCP server never dials Kafka and writes no outbox row." $name) -}}
{{- end -}}
{{- if has $name $owned -}}
{{- fail (printf "mcp.extraEnv sets %s — the chart owns it: use the dedicated value (config.logLevel, mcp.httpAddr, database.*, environment, serviceVersion, otel.*) instead." $name) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
The observability env of the MCP pod: as the api's, with the service name of its own (<otel.serviceName>-mcp) so the two
Deployments never share one metric series.
*/}}
{{- define "equipment-management.mcpTelemetryEnv" -}}
- name: ENVIRONMENT
  value: {{ .Values.environment | quote }}
- name: SERVICE_VERSION
  value: {{ include "equipment-management.serviceVersion" . | quote }}
{{- if .Values.otel.enabled }}
- name: OTEL_EXPORTER_OTLP_ENDPOINT
  value: {{ .Values.otel.endpoint | quote }}
- name: OTEL_SERVICE_NAME
  value: {{ printf "%s-mcp" .Values.otel.serviceName | quote }}
{{- end }}
{{- end -}}

{{/*
Every render-time requirement of the real runtime, in one include. The Deployment (always rendered) includes it.
*/}}
{{- define "equipment-management.requireRealRuntime" -}}
{{- include "equipment-management.requireDatabase" . -}}
{{- include "equipment-management.requireKafka" . -}}
{{- include "equipment-management.requireCleanExtraEnv" . -}}
{{- include "equipment-management.requireGracePeriod" . -}}
{{- include "equipment-management.requireMcp" . -}}
{{- end -}}

{{/*
The parentRefs of a route (the list passed in), rendered under spec.parentRefs.
*/}}
{{- define "equipment-management.parentRefs" -}}
{{- range . }}
- name: {{ .name }}
  {{- if .namespace }}
  namespace: {{ .namespace }}
  {{- end }}
  {{- if .sectionName }}
  sectionName: {{ .sectionName }}
  {{- end }}
{{- end }}
{{- end -}}

{{/*
Comma-joined names of this chart's enabled KongPlugins, for the konghq.com/plugins annotation on the HTTPRoute. Empty string
(annotation omitted) when none are enabled.
*/}}
{{- define "equipment-management.kongPluginNames" -}}
{{- $names := list -}}
{{- range $name, $cfg := .Values.kongPlugins -}}
{{- if $cfg.enabled -}}
{{- $names = append $names (printf "%s-%s" (include "equipment-management.fullname" $) $name) -}}
{{- end -}}
{{- end -}}
{{- join "," $names -}}
{{- end -}}
