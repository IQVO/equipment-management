#!/usr/bin/env bash
# Chart render assertions. Postgres and Kafka are the only runtime, so the mandatory configuration has no silent default,
# no in-memory or permissive mode is ever rendered, and the environment cmd/api reads is the environment the chart
# renders (chart against binary). Run: bash charts/equipment-management/tests/render_test.sh (needs helm).
set -euo pipefail

chart_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
repo_dir="$(cd "$chart_dir/../.." && pwd)"
release=equipment-management
# Dummy values, no password: the chart refuses to render without a database source and the Kafka brokers. None is dialled.
base=(--set database.url=postgres://u@example.invalid:5432/db --set kafka.brokers=kafka.example.invalid:9092)

fail() { echo "FAIL: $*" >&2; exit 1; }
render() { helm template "$release" "$chart_dir" "${base[@]}" "$@"; }
expect_refusal() { # expect_refusal <why> <needle> <helm args...>
  local why="$1" needle="$2" err; shift 2
  if err="$(helm template "$release" "$chart_dir" "$@" 2>&1)"; then fail "the chart must refuse to render: $why"; fi
  grep -qF -- "$needle" <<<"$err" || fail "the refusal for '$why' does not name '$needle':
$err"
}
env_value() { # env_value <rendered> <NAME>: the value of an explicit env entry
  grep -A1 "name: $2\$" <<<"$1" | grep -m1 'value:' | sed -E 's/.*value: "?//; s/"$//'
}
cm_value() { # cm_value <rendered configmap> <NAME>
  grep -m1 "^  $2:" <<<"$1" | sed -E 's/^[^:]*: "?//; s/"$//'
}

# --- the env cmd/api reads, derived from the source ------------------------------------------------------------------
# A variable is a getenv/Getenv/LookupEnv literal anywhere in the non-test Go code of the binary and its adapters, or an
# `envFoo = "NAME"` constant of cmd/api. A new variable fails this test until the chart renders it.
go_sources() { find "$repo_dir/cmd/api" "$repo_dir/internal" -name '*.go' ! -name '*_test.go'; }
scan_env() {
  # shellcheck disable=SC2046
  { grep -ohE '(Getenv|getenv|LookupEnv)\("[A-Z][A-Z0-9_]*"' $(go_sources) | sed -E 's/.*\("//; s/"$//'
    # shellcheck disable=SC2046
    grep -ohE '^[[:space:]]*env[A-Za-z]+[[:space:]]*=[[:space:]]*"[A-Z][A-Z0-9_]*"' $(ls "$repo_dir"/cmd/api/*.go | grep -v '_test\.go$') | sed -E 's/.*"([A-Z0-9_]+)"$/\1/'
    # the endpoint variable is read through a named constant in the telemetry adapter
    grep -ohE 'endpointEnvVar[[:space:]]*=[[:space:]]*"[A-Z][A-Z0-9_]*"' "$repo_dir/internal/adapters/outbound/telemetry/telemetry.go" | sed -E 's/.*"([A-Z0-9_]+)"$/\1/'
  } | sort -u || true
}
# shellcheck disable=SC2207
api_vars=($(scan_env))
(( ${#api_vars[@]} >= 15 )) || fail "found only ${#api_vars[@]} env names in cmd/api and its adapters; the scan is looking in the wrong place"
for must in DATABASE_URL KAFKA_BROKERS OUTBOX_MAX_ATTEMPTS SESSION_SWEEP_INTERVAL ENVIRONMENT; do
  [[ " ${api_vars[*]} " == *" $must "* ]] || fail "the env scan does not see $must"
done
# cmd/api documents the variables it reads in its package comment: a variable the scan finds must be listed there.
for var in "${api_vars[@]}"; do
  grep -qE "^//[[:space:]]+$var[[:space:]]" "$repo_dir/cmd/api/main.go" || fail "cmd/api reads $var but its package comment in main.go does not list it"
done

configmap="$(render --show-only templates/configmap.yaml)"
api_deployment="$(render --show-only templates/deployment.yaml)"
configmap_name="$(awk '/^  name:/ {print $2; exit}' <<<"$configmap")"
[[ -n "$configmap_name" ]] || fail "could not read the ConfigMap name"

# --- envFrom: the ConfigMap is mounted by the only workload that reads it -----------------------------------------------
grep -A3 'envFrom:' <<<"$api_deployment" | grep -q 'configMapRef:' || fail "the Deployment does not mount the ConfigMap via envFrom"
grep -A3 'envFrom:' <<<"$api_deployment" | grep -q "name: $configmap_name" || fail "the Deployment envFrom does not reference ConfigMap $configmap_name"
grep -q 'checksum/config:' <<<"$api_deployment" || fail "the pod template must carry checksum/config so a changed ConfigMap rolls the pod"

# --- every variable cmd/api reads is rendered ---------------------------------------------------------------------------
for var in "${api_vars[@]}"; do
  grep -q "name: $var\$" <<<"$api_deployment" || grep -q "^  $var:" <<<"$configmap" \
    || fail "cmd/api reads $var but neither the Deployment env nor the ConfigMap renders it"
done
# ...and every ConfigMap key is a variable cmd/api reads (no dead keys).
known=" ${api_vars[*]} "
while read -r key; do
  [[ "$known" == *" $key "* ]] || fail "ConfigMap key $key is read by cmd/api nowhere"
done < <(awk '/^data:/ {d=1; next} d && /^  [A-Z]/ {sub(/:.*/, ""); sub(/^  /, ""); print}' <<<"$configmap")
# no variable is set twice on the container (an explicit entry and a second explicit one).
dups="$(grep -oE '^ +- name: [A-Z][A-Z0-9_]*$' <<<"$api_deployment" | sed -E 's/.*name: //' | sort | uniq -d | tr '\n' ' ')"
[[ -z "$dups" ]] || fail "the Deployment renders these env vars twice: $dups"

# --- defaults equal the binary's defaults; each value reaches its variable ----------------------------------------------
declare -a defaults=(HTTP_ADDR=:8080 LOG_LEVEL=info SHUTDOWN_DRAIN_DELAY=5s IDEMPOTENCY_PURGE_INTERVAL=1h SESSION_SWEEP_INTERVAL=1m
  OUTBOX_RELAY_INTERVAL=500ms OUTBOX_BATCH_SIZE=100 OUTBOX_MAX_ATTEMPTS=20 OUTBOX_RETENTION=168h KAFKA_BROKERS=kafka.example.invalid:9092)
for kv in "${defaults[@]}"; do
  [[ "$(cm_value "$configmap" "${kv%%=*}")" == "${kv#*=}" ]] || fail "the ConfigMap must carry ${kv%%=*}=${kv#*=} by default (got '$(cm_value "$configmap" "${kv%%=*}")')"
done
tuned="$(render --set config.httpAddr=:9090 --set config.logLevel=debug --set config.shutdownDrainDelay=7s \
  --set config.idempotencyPurgeInterval=2h --set config.sessionSweepInterval=30s --set config.outboxRelayInterval=2s \
  --set config.outboxBatchSize=250 --set config.outboxMaxAttempts=0 --set config.outboxRetention=24h \
  --set 'kafka.brokers=a:9092\,b:9092' --set service.targetPort=9090 --set terminationGracePeriodSeconds=120 --show-only templates/configmap.yaml)"
for kv in HTTP_ADDR=:9090 LOG_LEVEL=debug SHUTDOWN_DRAIN_DELAY=7s IDEMPOTENCY_PURGE_INTERVAL=2h SESSION_SWEEP_INTERVAL=30s \
  OUTBOX_RELAY_INTERVAL=2s OUTBOX_BATCH_SIZE=250 OUTBOX_MAX_ATTEMPTS=0 OUTBOX_RETENTION=24h KAFKA_BROKERS=a:9092,b:9092; do
  [[ "$(cm_value "$tuned" "${kv%%=*}")" == "${kv#*=}" ]] || fail "config value for ${kv%%=*} does not reach the ConfigMap (0 included: unlimited attempts)"
done

# --- DATABASE_URL: a Secret, never the ConfigMap ------------------------------------------------------------------------
grep -A4 'name: DATABASE_URL$' <<<"$api_deployment" | grep -q 'secretKeyRef:' || fail "DATABASE_URL must come from a Secret (secretKeyRef)"
if grep -qE '^  (MIGRATIONS_)?DATABASE_URL:' <<<"$configmap"; then fail "a DSN must never land in the ConfigMap"; fi
if grep -qE 'postgres(ql)?://' <<<"$configmap"; then fail "a Postgres URL must never land in the ConfigMap"; fi
if grep -A2 'name: DATABASE_URL$' <<<"$api_deployment" | grep -q 'value:'; then fail "DATABASE_URL must not be a literal"; fi
secret="$(render --show-only templates/secret.yaml)"
grep -q 'DATABASE_URL: "postgres://u@example.invalid:5432/db"' <<<"$secret" || fail "database.url must be stored in the chart Secret under DATABASE_URL"
secret_name="$(awk '/^  name:/ {print $2; exit}' <<<"$secret")"
grep -A6 'name: DATABASE_URL$' <<<"$api_deployment" | grep -q "name: $secret_name" || fail "DATABASE_URL must reference the chart Secret $secret_name"
existing="$(helm template "$release" "$chart_dir" --set kafka.brokers=k:9092 --set database.existingSecret=equipment-management-db)"
grep -A6 'name: DATABASE_URL$' <<<"$existing" | grep -q 'name: equipment-management-db' || fail "database.existingSecret must be the Secret DATABASE_URL reads from"
if grep -q '^kind: Secret$' <<<"$existing"; then fail "no Secret may be rendered when database.existingSecret is set"; fi
# MIGRATIONS_DATABASE_URL: a Secret key, optional, and removable.
grep -A6 'name: MIGRATIONS_DATABASE_URL$' <<<"$api_deployment" | grep -q 'optional: true' || fail "MIGRATIONS_DATABASE_URL must be an optional secret key"
no_migrations="$(render --set database.migrationsExistingSecretKey= --show-only templates/deployment.yaml)"
if grep -q 'name: MIGRATIONS_DATABASE_URL' <<<"$no_migrations"; then fail "an empty database.migrationsExistingSecretKey must not render MIGRATIONS_DATABASE_URL"; fi

# --- no mode switch, no in-memory runtime, no consumer, no licence feed -----------------------------------------------
whole="$(render --set gatewayApi.enabled=true --set autoscaling.enabled=true --set kongPlugins.cors.enabled=true)"
if grep -qiE 'EVENT_PUBLISHER|_MODE|permissive|in-memory|CONSUMER_GROUP|LICENCE|LICENSE_FEED' <<<"$whole"$'\n'"$(cat "$chart_dir/templates/NOTES.txt")"; then
  fail "the render or NOTES.txt carries a mode or publisher switch, an in-memory mention, a consumer group or a licence-feed variable"
fi
if grep -qiE 'EVENT_PUBLISHER|_MODE|CONSUMER_GROUP|LICENCE' "$chart_dir/values.yaml"; then fail "values.yaml names a mode switch, a consumer group or a licence-feed variable"; fi
# changed because: the read-only MCP server is a second Deployment and Service behind mcp.enabled (default false, ADR 0014), so
# mcp-deployment, mcp-service and mcp-route now exist; the rest of the list is unchanged (no a2a, no relay or projector pod).
for gone in a2a-deployment a2a-service a2a-route agents-deployment relay-deployment projector-deployment \
  reports-deployment sweeps-cronjob analytics-secret ingress; do
  [[ ! -e "$chart_dir/templates/$gone.yaml" ]] || fail "templates/$gone.yaml must not exist: this chart has the api Deployment (relay and loops in process) and the optional MCP one"
done
for want in mcp-deployment mcp-service mcp-route; do
  [[ -e "$chart_dir/templates/$want.yaml" ]] || fail "templates/$want.yaml must exist: the read-only MCP server is a second pod behind mcp.enabled"
done
kinds="$(render | grep -E '^kind:' | sort | uniq -c | sed -E 's/^ +//' | tr '\n' ';')"
[[ "$kinds" == "1 kind: ConfigMap;1 kind: Deployment;1 kind: Secret;1 kind: Service;1 kind: ServiceAccount;" ]] \
  || fail "the default render must be exactly one ConfigMap, Deployment, Secret, Service and ServiceAccount, got: $kinds"
if grep -qE '^ +(command|args):' <<<"$api_deployment"; then fail "the Deployment runs the image ENTRYPOINT (./api): it must not set a command"; fi

# --- the optional MCP server: the variables cmd/mcp reads are the ones its Deployment renders (shape: test_mcp_component.py) -----
mcp_sources() { find "$repo_dir/cmd/mcp" -name '*.go' ! -name '*_test.go'; }
# shellcheck disable=SC2046
mcp_vars=($({ grep -ohE '(Getenv|getenv|LookupEnv)\("[A-Z][A-Z0-9_]*"\)' $(mcp_sources) | sed -E 's/.*\("//; s/"\)$//'; echo ENVIRONMENT; } | sort -u))
(( ${#mcp_vars[@]} >= 7 )) || fail "found only ${#mcp_vars[@]} env names in cmd/mcp; the scan is looking in the wrong place"
for must in DATABASE_URL MIGRATIONS_DATABASE_URL MCP_ADDR LOG_LEVEL OTEL_SERVICE_NAME; do
  [[ " ${mcp_vars[*]} " == *" $must "* ]] || fail "the cmd/mcp env scan does not see $must"
done
mcp_deployment="$(render --set mcp.enabled=true --show-only templates/mcp-deployment.yaml)"
for var in "${mcp_vars[@]}"; do
  grep -qE "^//[[:space:]]+$var[[:space:]]" "$repo_dir/cmd/mcp/main.go" || fail "cmd/mcp reads $var but its package comment in main.go does not list it"
  grep -q "name: $var\$" <<<"$mcp_deployment" || fail "cmd/mcp reads $var but the MCP Deployment does not render it"
done
if grep -qE 'name: (KAFKA_|OUTBOX_)' <<<"$mcp_deployment"; then fail "the MCP Deployment renders a Kafka or outbox variable: the binary never dials Kafka"; fi
if grep -q 'envFrom:' <<<"$mcp_deployment"; then fail "the MCP Deployment must not mount the api ConfigMap"; fi
grep -q 'command: \["/app/mcp"\]' <<<"$mcp_deployment" || fail "the MCP Deployment must run /app/mcp"
[[ "$(env_value "$mcp_deployment" OTEL_SERVICE_NAME)" == "equipment-management-mcp" ]] || fail "OTEL_SERVICE_NAME of the MCP pod must be equipment-management-mcp"
mcp_notes="$(render --set mcp.enabled=true --show-only templates/NOTES.txt 2>/dev/null || true)"
[[ -z "$mcp_notes" ]] || grep -qiE 'mcp' <<<"$mcp_notes" || fail "NOTES.txt must name the MCP server when it is on"

# --- observability --------------------------------------------------------------------------------------------------------
[[ "$(env_value "$api_deployment" OTEL_SERVICE_NAME)" == "equipment-management" ]] || fail "OTEL_SERVICE_NAME must default to equipment-management"
[[ "$(env_value "$api_deployment" OTEL_EXPORTER_OTLP_ENDPOINT)" == "otel-collector.observability.svc.cluster.local:4317" ]] || fail "OTEL_EXPORTER_OTLP_ENDPOINT must default to the collector"
[[ "$(env_value "$api_deployment" ENVIRONMENT)" == "local" ]] || fail "ENVIRONMENT must default to local"
[[ "$(env_value "$api_deployment" SERVICE_VERSION)" == "local" ]] || fail "SERVICE_VERSION must fall back to image.tag"
fallback="$(render --set image.tag= --show-only templates/deployment.yaml)"
[[ "$(env_value "$fallback" SERVICE_VERSION)" == "$(awk -F'"' '/^appVersion:/ {print $2}' "$chart_dir/Chart.yaml")" ]] || fail "SERVICE_VERSION must fall back to the chart appVersion"
renamed="$(render --set otel.serviceName=em --set otel.endpoint=collector:4317 --set environment=staging --set serviceVersion=1.2.3 --show-only templates/deployment.yaml)"
for want in 'OTEL_SERVICE_NAME em' 'OTEL_EXPORTER_OTLP_ENDPOINT collector:4317' 'ENVIRONMENT staging' 'SERVICE_VERSION 1.2.3'; do
  [[ "$(env_value "$renamed" "${want%% *}")" == "${want#* }" ]] || fail "the render does not carry ${want% *}=${want#* }"
done
quiet="$(render --set otel.enabled=false --show-only templates/deployment.yaml)"
if grep -qE 'name: OTEL_(SERVICE_NAME|EXPORTER_OTLP_ENDPOINT)$' <<<"$quiet"; then fail "otel.enabled=false must not render OTEL_SERVICE_NAME or OTEL_EXPORTER_OTLP_ENDPOINT"; fi
grep -q 'name: SERVICE_VERSION$' <<<"$quiet" || fail "SERVICE_VERSION is rendered whether or not otel is enabled"

# --- hardening (the container writes nothing to disk) ---------------------------------------------------------------------
for want in 'runAsNonRoot: true' 'readOnlyRootFilesystem: true' 'allowPrivilegeEscalation: false' 'type: RuntimeDefault'; do
  grep -q "$want" <<<"$api_deployment" || fail "the pod must set $want"
done
grep -A2 'capabilities:' <<<"$api_deployment" | grep -q 'drop:' || fail "the container must drop capabilities"
grep -A3 'capabilities:' <<<"$api_deployment" | grep -q -- '- ALL' || fail "the container must drop ALL capabilities"
if grep -qE 'privileged: true|runAsUser: 0$|runAsNonRoot: false|readOnlyRootFilesystem: false|allowPrivilegeEscalation: true|hostNetwork|hostPID' <<<"$api_deployment"; then
  fail "the pod weakens the hardening"
fi
grep -qE 'runAsUser: [1-9][0-9]*$' <<<"$api_deployment" || fail "the pod must run as a numeric non-root user"

# --- probes and the port ------------------------------------------------------------------------------------------------
for probe in startupProbe livenessProbe; do
  grep -A3 "$probe:" <<<"$api_deployment" | grep -q 'path: /healthz' || fail "$probe must read /healthz"
done
grep -A3 'readinessProbe:' <<<"$api_deployment" | grep -q 'path: /readyz' || fail "readinessProbe must read /readyz"
grep -q 'containerPort: 8080' <<<"$api_deployment" || fail "the container must expose the HTTP_ADDR port 8080"
[[ "$(awk '/^  replicas:/ {print $2}' <<<"$api_deployment")" == "1" ]] || fail "one replica by default (the relay is written for one pod)"

# --- the grace period -----------------------------------------------------------------------------------------------------
# The shutdown is sequential: SHUTDOWN_DRAIN_DELAY, then the HTTP drain (10 s), then the relay (the send in flight, 15 s), the
# purge loop (a statement in flight, 10 s), the sweep loop (10 s) and the telemetry flush (5 s): drain + 50 s. The chart
# refuses a grace period that is not GREATER than the sum, and its default must clear the default drain delay.
grace_of() { awk '/terminationGracePeriodSeconds:/ {print $2; exit}' <<<"$1"; }
default_grace="$(grace_of "$api_deployment")"
(( default_grace > 5 + 50 )) || fail "the default terminationGracePeriodSeconds ($default_grace) must exceed the default shutdown bound of 55 s"
expect_refusal "a grace period equal to the shutdown bound (drain 5s + 50s)" "terminationGracePeriodSeconds" "${base[@]}" --set terminationGracePeriodSeconds=55
expect_refusal "a grace period of 20s" "terminationGracePeriodSeconds" "${base[@]}" --set terminationGracePeriodSeconds=20
expect_refusal "no grace period" "terminationGracePeriodSeconds" "${base[@]}" --set terminationGracePeriodSeconds=0
render --set terminationGracePeriodSeconds=56 >/dev/null || fail "a grace period one second over the bound must render"
expect_refusal "a longer drain delay with the default grace period" "terminationGracePeriodSeconds" "${base[@]}" --set config.shutdownDrainDelay=1m
render --set config.shutdownDrainDelay=1m --set terminationGracePeriodSeconds=111 >/dev/null || fail "drain 1m + 50 s = 110 s: 111 must render"
expect_refusal "drain 1m + 50 s = 110 s" "terminationGracePeriodSeconds" "${base[@]}" --set config.shutdownDrainDelay=1m --set terminationGracePeriodSeconds=110
render --set config.shutdownDrainDelay=1m30s --set terminationGracePeriodSeconds=141 >/dev/null || fail "drain 1m30s + 50 s = 140 s: 141 must render"
expect_refusal "drain 1m30s + 50 s = 140 s" "terminationGracePeriodSeconds" "${base[@]}" --set config.shutdownDrainDelay=1m30s --set terminationGracePeriodSeconds=140
render --set config.shutdownDrainDelay=500ms --set terminationGracePeriodSeconds=52 >/dev/null || fail "drain 500ms rounds up to 1 s: 52 must render"
expect_refusal "drain 500ms rounds up to 1 s + 50 s" "terminationGracePeriodSeconds" "${base[@]}" --set config.shutdownDrainDelay=500ms --set terminationGracePeriodSeconds=51
render --set config.shutdownDrainDelay=0s --set terminationGracePeriodSeconds=51 >/dev/null || fail "drain 0s + 50 s = 50 s: 51 must render"
render --set config.shutdownDrainDelay=0 --set terminationGracePeriodSeconds=51 >/dev/null || fail "drain 0 + 50 s = 50 s: 51 must render"
expect_refusal "a drain delay that is not a Go duration" "config.shutdownDrainDelay" "${base[@]}" --set config.shutdownDrainDelay=soon
expect_refusal "a drain delay above five minutes (the binary refuses it at boot)" "config.shutdownDrainDelay" "${base[@]}" --set config.shutdownDrainDelay=6m --set terminationGracePeriodSeconds=900
render --set config.shutdownDrainDelay=5m --set terminationGracePeriodSeconds=351 >/dev/null || fail "drain 5m + 50 s = 350 s: 351 must render"
grep -q 'terminationGracePeriodSeconds: 56' <<<"$(render --set terminationGracePeriodSeconds=56 --show-only templates/deployment.yaml)" || fail "the grace period must be rendered from the value"

# --- the topic is a prerequisite, not something the chart creates -----------------------------------------------------------
topic=warehouse.equipment-management.events
grep -qF "$topic" "$chart_dir/templates/NOTES.txt" || fail "NOTES.txt must name the topic $topic that must exist before the first sync"
grep -qF "$topic" "$chart_dir/values.yaml" || fail "values.yaml must name the topic $topic that must exist before the first sync"
grep -qF "$topic" "$repo_dir/docs/operations/runbook.md" || fail "the runbook must name the topic $topic"
if grep -qiE 'kafka-topics|KafkaTopic|kind: Job' <<<"$whole"; then fail "the chart must not create the topic"; fi

# --- required values refuse to render, naming themselves ------------------------------------------------------------------
expect_refusal "no database source" "database.url or database.existingSecret" --set kafka.brokers=k:9092
expect_refusal "no brokers" "kafka.brokers" --set database.url=postgres://u@h/db
expect_refusal "empty brokers" "kafka.brokers" --set database.url=postgres://u@h/db --set kafka.brokers=
expect_refusal "kafka switched off" "Kafka cannot be switched off" "${base[@]}" --set kafka.enabled=false
render --set kafka.enabled=true >/dev/null || fail "kafka.enabled=true (what the platform values carry) must keep rendering"
expect_refusal "EVENT_PUBLISHER through extraEnv" "EVENT_PUBLISHER" "${base[@]}" --set 'extraEnv[0].name=EVENT_PUBLISHER' --set 'extraEnv[0].value=log'
expect_refusal "a *_MODE through extraEnv" "_MODE" "${base[@]}" --set 'extraEnv[0].name=DEMAND_MODE' --set 'extraEnv[0].value=off'
for name in ENVIRONMENT SERVICE_VERSION OTEL_EXPORTER_OTLP_ENDPOINT OTEL_SERVICE_NAME; do
  expect_refusal "$name through extraEnv" "$name" "${base[@]}" --set "extraEnv[0].name=$name" --set "extraEnv[0].value=x"
done
for name in $(printf '%s\n' "${api_vars[@]}" | grep -vE '^(ENVIRONMENT|SERVICE_VERSION|OTEL_.*)$'); do
  expect_refusal "$name through extraEnv (a dedicated value owns it)" "$name" "${base[@]}" --set "extraEnv[0].name=$name" --set "extraEnv[0].value=x"
done
extra="$(render --set 'extraEnv[0].name=GOMAXPROCS' --set 'extraEnv[0].value=2' --show-only templates/deployment.yaml)"
[[ "$(env_value "$extra" GOMAXPROCS)" == "2" ]] || fail "an extraEnv entry that is not chart-owned must be rendered"

# --- the optional parts ---------------------------------------------------------------------------------------------------
if grep -q 'kind: HorizontalPodAutoscaler\|kind: HTTPRoute\|kind: KongPlugin' <<<"$(render)"; then fail "the HPA, the route and the Kong plugins are off by default"; fi
hpa_render="$(render --set autoscaling.enabled=true)"
grep -q 'kind: HorizontalPodAutoscaler' <<<"$hpa_render" || fail "autoscaling.enabled=true must render the HPA"
if grep -q '^  replicas:' <<<"$(render --set autoscaling.enabled=true --show-only templates/deployment.yaml)"; then fail "the HPA owns replicas: the Deployment must omit them"; fi
route="$(render --set gatewayApi.enabled=true --set 'gatewayApi.parentRefs[0].name=warehouse-gateway' --set 'gatewayApi.parentRefs[0].namespace=kong' \
  --set 'gatewayApi.hosts[0].path=/api/equipment-management' --show-only templates/httproute.yaml)"
grep -q 'value: /api/equipment-management' <<<"$route" || fail "the HTTPRoute must match gatewayApi.hosts"
grep -q 'name: warehouse-gateway' <<<"$route" || fail "the HTTPRoute must attach to gatewayApi.parentRefs"
grep -q 'port: 80$' <<<"$route" || fail "the HTTPRoute must point at the api Service port"

# --- alerts live in the infrastructure repository; the rules and the runbook are documented here -----------------------------
for metric in equipment_management_outbox_oldest_unpublished_age_seconds equipment_management_outbox_parked equipment_management_outbox_failed_total; do
  grep -qF "$metric" "$repo_dir/docs/operations/alerts.md" || fail "docs/operations/alerts.md must carry an alert on $metric"
  grep -qF "$metric" "$repo_dir/docs/operations/runbook.md" || fail "docs/operations/runbook.md must say what to do when $metric alerts"
done

echo "PASS: equipment-management chart render assertions"
