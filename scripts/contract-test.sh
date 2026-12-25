#!/usr/bin/env bash
# Contract-test the REST API with Schemathesis (property-based testing against apis/openapi.yaml): builds the service,
# boots it against the Postgres named by DATABASE_URL on a loopback port, waits for /readyz, generates valid AND invalid
# requests for every operation, and asserts the responses conform to the spec (status codes, content types, response
# schemas; positive data accepted, negative data rejected).
#
# Mirrors the `contract` job in .github/workflows/ci.yml: same pinned Schemathesis version, same flags, so a local pass
# means a CI pass.
#
# This service has no in-memory mode: cmd/api requires DATABASE_URL (it migrates and serves from Postgres). CI provides
# a postgres:16 service container; for a local run start a disposable one first (credentials and URL shape mirror
# docker-compose.yml and the CI `contract` job's postgres service):
#
#   docker run -d --rm --name em-contract-pg -p 18098:5432 \
#     -e POSTGRES_USER=equipment -e POSTGRES_PASSWORD=equipment -e POSTGRES_DB=equipment postgres:16
#   export DATABASE_URL='postgres://equipment:equipment@localhost:18098/equipment?sslmode=disable'
#
# Requires `st` on PATH:
#   python3 -m pip install --user 'schemathesis==4.28.0'
set -euo pipefail

SCHEMATHESIS_VERSION="4.28.0"
PORT="${CONTRACT_PORT:-18081}"
BASE_URL="http://127.0.0.1:${PORT}"
MAX_EXAMPLES="${CONTRACT_MAX_EXAMPLES:-100}"

if ! command -v st >/dev/null 2>&1; then
  echo "schemathesis (st) is not installed (or not on PATH)."
  echo "Install the exact version CI pins:"
  echo "  python3 -m pip install --user 'schemathesis==${SCHEMATHESIS_VERSION}'"
  exit 1
fi

if [ -z "${DATABASE_URL:-}" ]; then
  echo "DATABASE_URL is not set: this service has no in-memory mode"
  echo "(cmd/api requires Postgres and applies migrations on boot)."
  echo "Start a disposable one and export DATABASE_URL, see the header of this script."
  exit 1
fi

cd "$(dirname "$0")/.."
BIN="$(mktemp -d)/api"
go build -o "$BIN" ./cmd/api

# cmd/api requires KAFKA_BROKERS. This run exercises the REST surface only, so with no broker given it points at a port
# nothing listens on: every command still commits, the events wait in the outbox and the relay logs that it cannot send
# them (the API is ready regardless: /readyz looks at Postgres only). Export KAFKA_BROKERS to run against a real one.
export KAFKA_BROKERS="${KAFKA_BROKERS:-127.0.0.1:1}"

# The boot starts EMPTY (the migrations create the schema and insert no rows), so Schemathesis creates what it needs.
LOG_LEVEL="${LOG_LEVEL:-warn}" HTTP_ADDR="127.0.0.1:${PORT}" "$BIN" &
SERVER_PID=$!
trap 'kill "$SERVER_PID" 2>/dev/null || true' EXIT

# Wait for /readyz: it is 200 only while Postgres answers a ping (up to ~60s: migrations).
for _ in $(seq 1 300); do
  if curl -sf "${BASE_URL}/readyz" >/dev/null 2>&1; then
    break
  fi
  sleep 0.2
done
curl -sf "${BASE_URL}/readyz" >/dev/null # fail loudly if it never became ready

# Idempotency-Key: the hooks file gives every request that carries the header a fresh UUID, like a real client sending
# one per logical request (see scripts/contract_hooks.py).
#
# --generation-allow-x00 false: the schemas cannot say "no U+0000", and PostgreSQL text cannot hold one. The service
# answers a NUL in a body with 400 and in a path with 404 (internal/adapters/inbound/http/nul.go), which Schemathesis
# would report as "API rejected schema-compliant request".
#
# allow_header_conformance is excluded as a CHECK (not an operation): chi answers OPTIONS on a path with the Allow of the
# methods the router knows, and a templated path also matches a concrete one, which the OpenAPI path model cannot say.
export SCHEMATHESIS_HOOKS="scripts/contract_hooks.py"
st run apis/openapi.yaml \
  --url "${BASE_URL}" \
  --max-examples "${MAX_EXAMPLES}" \
  --workers 4 \
  --generation-allow-x00 false \
  --exclude-checks allow_header_conformance
