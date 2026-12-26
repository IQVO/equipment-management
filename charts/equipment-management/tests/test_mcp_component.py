#!/usr/bin/env python3
"""Assert the optional read-only MCP server of this chart (ADR 0014): a second Deployment and Service, default OFF.

The api pod is one Deployment that also runs the outbox relay, the purge and the session sweep. The MCP server is a SEPARATE
binary (/app/mcp, cmd/mcp) in the same image and a SECOND pod: it reads Postgres only, so it gets no Kafka or outbox
variable and no ConfigMap, and its route is the Agent Router's, never Kong's. This test fails if:
  * the defaults render any MCP object (default off),
  * the pod renders a variable cmd/mcp does not read, or misses one it reads (derived from the Go sources),
  * a Kafka, outbox or relay variable reaches the pod, or the api ConfigMap is mounted into it,
  * the DSNs are not Secret references (the migrations one optional), or the command is not /app/mcp,
  * the pod hardening differs from the api pod's, a probe is not /healthz, or the grace period is not above the shutdown bound,
  * the route renders without gatewayApi.enabled, mcp.enabled and mcp.route.enabled, falls back to the Kong parentRefs, renders
    without its own parentRefs, carries a Kong annotation, or does not rewrite its prefix to /mcp,
  * mcp.extraEnv may redefine a variable the chart owns, a Kafka or outbox variable, or a mode or publisher switch.

Run: python3 charts/equipment-management/tests/test_mcp_component.py
Needs: helm, PyYAML.
"""

from __future__ import annotations

import re
import subprocess
import sys
from pathlib import Path

CHART = Path(__file__).resolve().parents[1]
REPO = CHART.parents[1]
FIXTURES = CHART / "tests" / "fixtures"
RELEASE = "equipment-management"
MCP = f"{RELEASE}-mcp"

REQUIRED = ["--set", "database.url=postgres://u@example.invalid:5432/db", "--set", "kafka.brokers=kafka.example.invalid:9092"]
MCP_ON = REQUIRED + ["--set", "mcp.enabled=true"]
ROUTE_ON = MCP_ON + [
    "--set", "gatewayApi.enabled=true", "--set", "gatewayApi.parentRefs[0].name=warehouse-gateway", "--set", "gatewayApi.parentRefs[0].namespace=kong",
    "--set", "mcp.route.enabled=true",
]
# warehouse-infra supplies the Agent Router anchor from helm-values/_platform.yaml (develop ec09459, copied byte for byte into
# fixtures/platform-values.yaml); ArgoCD layers it under the app file, so it is the first -f here.
PLATFORM = ["-f", str(FIXTURES / "platform-values.yaml")]

# Variables the api owns: none of them reaches the MCP pod.
API_ONLY = re.compile(r"^(KAFKA_|OUTBOX_|SESSION_SWEEP|IDEMPOTENCY_|SHUTDOWN_DRAIN|HTTP_ADDR)")


def helm(extra: list[str]) -> subprocess.CompletedProcess:
    return subprocess.run(["helm", "template", RELEASE, str(CHART), *extra], capture_output=True, text=True)


def render(extra: list[str]) -> list[dict]:
    result = helm(extra)
    if result.returncode != 0:
        raise SystemExit(f"FAIL: helm template {' '.join(extra)}:\n{result.stderr}")
    try:
        import yaml  # type: ignore
    except ModuleNotFoundError:  # pragma: no cover - environment guard
        print("SKIP: PyYAML not available; cannot assert the MCP component", file=sys.stderr)
        raise SystemExit(0)
    return [d for d in yaml.safe_load_all(result.stdout) if d]


def by_kind(docs: list[dict], kind: str, name: str) -> dict:
    found = next((d for d in docs if d.get("kind") == kind and d["metadata"]["name"] == name), None)
    if found is None:
        raise SystemExit(f"FAIL: the render has no {kind} named {name}: {sorted((d['kind'], d['metadata']['name']) for d in docs)}")
    return found


def has(docs: list[dict], kind: str, name: str) -> bool:
    return any(d.get("kind") == kind and d["metadata"]["name"] == name for d in docs)


def sources_env() -> set[str]:
    """Every variable cmd/mcp reads (getenv literals of its non-test files) plus the ones the telemetry adapter reads."""
    names: set[str] = set()
    for path in sorted((REPO / "cmd" / "mcp").glob("*.go")):
        if not path.name.endswith("_test.go"):
            names |= set(re.findall(r'(?:Getenv|getenv|LookupEnv)\("([A-Z][A-Z0-9_]*)"\)', path.read_text()))
    telemetry = (REPO / "internal" / "adapters" / "outbound" / "telemetry" / "telemetry.go").read_text()
    names |= set(re.findall(r'(?:Getenv|LookupEnv)\("([A-Z][A-Z0-9_]*)"\)', telemetry))
    return names


def container(dep: dict) -> dict:
    return dep["spec"]["template"]["spec"]["containers"][0]


def check_defaults_are_off(failures: list[str]) -> None:
    mcp_objects = [f"{d['kind']}/{d['metadata']['name']}" for d in render(REQUIRED) if d["metadata"]["name"].endswith("-mcp")]
    if mcp_objects:
        failures.append(f"default values render MCP objects {mcp_objects}; mcp.enabled must default to false")
    docs = render(MCP_ON)
    kinds = sorted(f"{d['kind']}/{d['metadata']['name']}" for d in docs if d["metadata"]["name"].endswith("-mcp"))
    if kinds != [f"Deployment/{MCP}", f"Service/{MCP}"]:
        failures.append(f"mcp.enabled=true alone must render exactly a Deployment and a Service, got {kinds}")
    if any(d["kind"] == "HTTPRoute" for d in docs):
        failures.append("mcp.enabled=true alone rendered an HTTPRoute: the route needs gatewayApi.enabled and mcp.route.enabled")


def check_env(docs: list[dict], failures: list[str]) -> None:
    c = container(by_kind(docs, "Deployment", MCP))
    rendered = {e["name"]: e for e in c.get("env", [])}
    expected = sources_env()
    if len(expected) < 7 or set(rendered) != expected:
        failures.append(f"the MCP container renders {sorted(rendered)}, cmd/mcp reads {sorted(expected)}")
    leaked = sorted(n for n in rendered if API_ONLY.match(n))
    if leaked:
        failures.append(f"the MCP container gets api variables {leaked}")
    if "envFrom" in c:
        failures.append("the MCP container mounts an env ConfigMap: the api ConfigMap carries Kafka and outbox variables")
    if c.get("command") != ["/app/mcp"]:
        failures.append(f"the MCP container command is {c.get('command')}, want /app/mcp (the image ENTRYPOINT is the api)")
    for name in ("DATABASE_URL", "MIGRATIONS_DATABASE_URL"):
        if "secretKeyRef" not in rendered.get(name, {}).get("valueFrom", {}) or "value" in rendered[name]:
            failures.append(f"MCP {name} must be a secretKeyRef, got {rendered.get(name)}")
    if not rendered.get("MIGRATIONS_DATABASE_URL", {}).get("valueFrom", {}).get("secretKeyRef", {}).get("optional"):
        failures.append("MCP MIGRATIONS_DATABASE_URL must be an optional secret key")
    for name, want in (("MCP_ADDR", ":8090"), ("OTEL_SERVICE_NAME", "equipment-management-mcp"), ("LOG_LEVEL", "info"),
                       ("ENVIRONMENT", "local"), ("SERVICE_VERSION", "local")):
        if rendered.get(name, {}).get("value") != want:
            failures.append(f"MCP {name} is {rendered.get(name)}, want {want}")


def check_secret_follows_database_source(failures: list[str]) -> None:
    for source, secret in ((["--set", "database.url=postgres://u@h/db"], f"{RELEASE}-database"),
                           (["--set", "database.existingSecret=existing-db"], "existing-db")):
        env = {e["name"]: e for e in container(by_kind(render(["--set", "kafka.brokers=k:9092", "--set", "mcp.enabled=true", *source]), "Deployment", MCP))["env"]}
        for name in ("DATABASE_URL", "MIGRATIONS_DATABASE_URL"):
            ref = env[name]["valueFrom"]["secretKeyRef"]
            if ref["name"] != secret or ref["key"] != name:
                failures.append(f"MCP {name} reads {ref}, want {secret}/{name}")


def check_pod(docs: list[dict], failures: list[str]) -> None:
    api, mcp = by_kind(docs, "Deployment", RELEASE), by_kind(docs, "Deployment", MCP)
    if api["spec"]["template"]["spec"]["securityContext"] != mcp["spec"]["template"]["spec"]["securityContext"]:
        failures.append("the MCP pod securityContext differs from the api pod's")
    if container(api)["securityContext"] != container(mcp)["securityContext"]:
        failures.append("the MCP container securityContext differs from the api container's (hardening)")
    sc = container(mcp)["securityContext"]
    if not (sc.get("readOnlyRootFilesystem") and sc.get("allowPrivilegeEscalation") is False and sc.get("capabilities", {}).get("drop") == ["ALL"]):
        failures.append(f"the MCP container is not hardened: {sc}")
    c = container(mcp)
    for probe in ("startupProbe", "livenessProbe", "readinessProbe"):
        if c.get(probe, {}).get("httpGet", {}).get("path") != "/healthz":
            failures.append(f"MCP {probe} must read /healthz (the binary has no /readyz), got {c.get(probe)}")
    if [p["containerPort"] for p in c["ports"]] != [8090]:
        failures.append(f"the MCP container must expose 8090, got {c['ports']}")
    if c.get("lifecycle", {}).get("preStop", {}).get("sleep", {}).get("seconds") != 10:
        failures.append("the MCP container needs a 10 s preStop sleep (endpoint-removal drain before the listener closes)")
    if mcp["spec"]["replicas"] != 1:
        failures.append(f"one MCP replica by default, got {mcp['spec']['replicas']}")
    labels = mcp["spec"]["template"]["metadata"]["labels"]
    if labels.get("app.kubernetes.io/component") != "mcp" or mcp["spec"]["selector"]["matchLabels"].get("app.kubernetes.io/component") != "mcp":
        failures.append("the MCP Deployment must pin app.kubernetes.io/component: mcp in its selector and pod labels")
    if mcp["spec"]["template"]["spec"]["terminationGracePeriodSeconds"] <= 25:
        failures.append("the MCP grace period must exceed preStop 10 s + HTTP drain 10 s + telemetry flush 5 s = 25 s")
    if mcp["spec"]["template"]["spec"]["serviceAccountName"] != api["spec"]["template"]["spec"]["serviceAccountName"]:
        failures.append("the MCP pod must run as the release's ServiceAccount")
    if "checksum/config" in (mcp["spec"]["template"]["metadata"].get("annotations") or {}):
        failures.append("the MCP pod carries checksum/config but mounts no ConfigMap")


def check_service(docs: list[dict], failures: list[str]) -> None:
    svc = by_kind(docs, "Service", MCP)
    port = svc["spec"]["ports"][0]
    if port["port"] != 8090 or port["targetPort"] != "http" or svc["spec"]["type"] != "ClusterIP":
        failures.append(f"the MCP Service must be ClusterIP 8090 -> http, got {svc['spec']}")
    if svc["spec"]["selector"].get("app.kubernetes.io/component") != "mcp":
        failures.append(f"the MCP Service must select component mcp, got {svc['spec']['selector']}")
    if by_kind(docs, "Service", RELEASE)["spec"]["selector"].get("app.kubernetes.io/component") != "api":
        failures.append("the api Service must still select component api")


def check_route(failures: list[str]) -> None:
    import yaml  # type: ignore

    docs = render(ROUTE_ON + PLATFORM)
    if not has(docs, "HTTPRoute", MCP):
        failures.append("gatewayApi.enabled, mcp.enabled and mcp.route.enabled must render the MCP HTTPRoute")
        return
    route = by_kind(docs, "HTTPRoute", MCP)
    platform = yaml.safe_load((FIXTURES / "platform-values.yaml").read_text())
    if route["spec"]["parentRefs"] != platform["mcp"]["route"]["parentRefs"]:
        failures.append(f"the MCP route parentRefs {route['spec']['parentRefs']} are not the platform's Agent Router {platform['mcp']['route']['parentRefs']}")
    if any(r.get("name") == "warehouse-gateway" for r in route["spec"]["parentRefs"]):
        failures.append("the MCP route attached to the Kong gateway")
    if any(k.startswith("konghq.com") for k in route["metadata"].get("annotations") or {}):
        failures.append("the MCP route carries a Kong annotation: Kong serves REST only")
    rule = route["spec"]["rules"][0]
    if rule["matches"][0]["path"]["value"] != "/api/mcp/equipment-management":
        failures.append(f"the MCP route path is {rule['matches'][0]['path']}, want /api/mcp/equipment-management")
    if rule["filters"][0]["urlRewrite"]["path"].get("replacePrefixMatch") != "/mcp":
        failures.append(f"the MCP route must rewrite its prefix to /mcp, got {rule['filters'][0]['urlRewrite']['path']}")
    if rule.get("timeouts", {}).get("request") != "0s":
        failures.append(f"the MCP route must disable the 15 s request timeout (streamed responses), got {rule.get('timeouts')}")
    if rule["backendRefs"] != [{"name": MCP, "port": 8090}]:
        failures.append(f"the MCP route must point at {MCP}:8090, got {rule['backendRefs']}")
    # The REST route stays Kong's: the plugin annotation belongs to it alone.
    both = render(ROUTE_ON + PLATFORM + ["--set", "gatewayApi.hosts[0].path=/api/equipment-management", "--set", "kongPlugins.cors.enabled=true"])
    routes = {d["metadata"]["name"]: d for d in both if d.get("kind") == "HTTPRoute"}
    if sorted(routes) != sorted([RELEASE, MCP]):
        failures.append(f"the REST and the MCP routes must both render, got {sorted(routes)}")
    elif "konghq.com/plugins" in (routes[MCP]["metadata"].get("annotations") or {}) or "konghq.com/plugins" not in routes[RELEASE]["metadata"]["annotations"]:
        failures.append("the Kong plugin annotation belongs to the REST route only")
    if any(d["kind"] == "HTTPRoute" for d in render(MCP_ON + ["--set", "mcp.route.enabled=true"])):
        failures.append("gatewayApi.enabled=false must render no HTTPRoute, the MCP route included")
    if has(render(MCP_ON + PLATFORM + ["--set", "gatewayApi.enabled=true"]), "HTTPRoute", MCP):
        failures.append("mcp.route.enabled=false must render no MCP route")
    if has(render(REQUIRED + PLATFORM + ["--set", "gatewayApi.enabled=true", "--set", "mcp.route.enabled=true"]), "HTTPRoute", MCP):
        failures.append("mcp.enabled=false must render no MCP route")


def check_no_parent_fallback(failures: list[str]) -> None:
    # No parentRefs of its own: the route refuses to render. It must NOT fall back to gatewayApi.parentRefs (the Kong Gateway).
    result = helm(ROUTE_ON)
    if result.returncode == 0 or "mcp.route.parentRefs" not in result.stderr:
        failures.append("the MCP route rendered without mcp.route.parentRefs (it must refuse, never fall back to the Kong parentRefs)")
    own = render(ROUTE_ON + ["--set", "mcp.route.parentRefs[0].name=router", "--set", "mcp.route.parentRefs[0].namespace=gw-ns"])
    if [r["name"] for r in by_kind(own, "HTTPRoute", MCP)["spec"]["parentRefs"]] != ["router"]:
        failures.append("the MCP route ignored its own parentRefs")


def check_refusals(failures: list[str]) -> None:
    cases = [
        ("no database source with mcp on", ["--set", "kafka.brokers=k:9092", "--set", "mcp.enabled=true"], "database.url or database.existingSecret"),
        ("zero MCP replicas", MCP_ON + ["--set", "mcp.replicaCount=0"], "mcp.replicaCount"),
        ("a grace period equal to the MCP shutdown bound", MCP_ON + ["--set", "mcp.terminationGracePeriodSeconds=25"], "mcp.terminationGracePeriodSeconds"),
        ("EVENT_PUBLISHER through mcp.extraEnv", MCP_ON + ["--set", "mcp.extraEnv[0].name=EVENT_PUBLISHER", "--set", "mcp.extraEnv[0].value=x"], "EVENT_PUBLISHER"),
        ("a *_MODE through mcp.extraEnv", MCP_ON + ["--set", "mcp.extraEnv[0].name=DEMAND_MODE", "--set", "mcp.extraEnv[0].value=x"], "_MODE"),
        ("a *_MODE through extraEnv with mcp on", MCP_ON + ["--set", "extraEnv[0].name=DEMAND_MODE", "--set", "extraEnv[0].value=x"], "_MODE"),
    ]
    for owned in ("DATABASE_URL", "MIGRATIONS_DATABASE_URL", "MCP_ADDR", "LOG_LEVEL", "ENVIRONMENT", "SERVICE_VERSION", "OTEL_SERVICE_NAME",
                  "OTEL_EXPORTER_OTLP_ENDPOINT", "KAFKA_BROKERS", "OUTBOX_RELAY_INTERVAL"):
        cases.append((f"{owned} through mcp.extraEnv", MCP_ON + ["--set", f"mcp.extraEnv[0].name={owned}", "--set", "mcp.extraEnv[0].value=x"], f"mcp.extraEnv sets {owned}"))
    for label, args, needle in cases:
        result = helm(args)
        if result.returncode == 0 or needle not in result.stderr:
            failures.append(f"the chart rendered (or failed for another reason) with {label}: {result.stderr.strip()[:160]}")
    harmless = render(MCP_ON + ["--set", "mcp.extraEnv[0].name=GOMAXPROCS", "--set", "mcp.extraEnv[0].value=2"])
    if "GOMAXPROCS" not in {e["name"] for e in container(by_kind(harmless, "Deployment", MCP)).get("env", [])}:
        failures.append("a harmless mcp.extraEnv entry is not rendered")


def main() -> int:
    failures: list[str] = []
    check_defaults_are_off(failures)
    docs = render(MCP_ON)
    check_env(docs, failures)
    check_secret_follows_database_source(failures)
    check_pod(docs, failures)
    check_service(docs, failures)
    check_route(failures)
    check_no_parent_fallback(failures)
    check_refusals(failures)
    if failures:
        print("FAIL: equipment-management chart MCP component")
        for f in failures:
            print(f"  - {f}")
        return 1
    print("PASS: the read-only MCP server is a second Deployment and Service, off by default, with exactly the variables cmd/mcp reads and "
          "none of the api's, the api pod's hardening, /healthz probes, its own grace period, a route to the Agent Router only (never Kong, "
          "no fallback parentRefs) and the chart's refusals")
    return 0


if __name__ == "__main__":
    sys.exit(main())
