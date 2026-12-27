#!/usr/bin/env python3
"""Assert that every Service of this chart selects exactly one Deployment.

Why this exists (fleet-wide): `app.kubernetes.io/name` and `instance` are identical on every pod a release creates. A
Service that selects on those two alone selects ALL of them, and a request for the api can be answered by the wrong pod. This
chart has the api Deployment (the outbox relay, the purge loop and the session sweep run inside it) and, behind mcp.enabled
(default off), the read-only MCP server's own Deployment. Every component carries its own `app.kubernetes.io/component` in the
Deployment selector and its pod labels, and every Service pins it.

Run: python3 charts/equipment-management/tests/test_service_selectors.py
Needs: helm, PyYAML.
"""

from __future__ import annotations

import subprocess
import sys
from pathlib import Path

CHART_DIR = Path(__file__).resolve().parents[1]
RELEASE = "equipment-management"
MCP = f"{RELEASE}-mcp"

# Dummy values, no password: the chart refuses to render without a database source and the Kafka brokers.
REQUIRED = ["--set", "database.url=postgres://u@example.invalid:5432/db", "--set", "kafka.brokers=kafka.example.invalid:9092"]
ENABLE_EVERYTHING = REQUIRED + [
    "--set", "autoscaling.enabled=true",
    "--set", "gatewayApi.enabled=true",
    "--set", "gatewayApi.parentRefs[0].name=warehouse-gateway",
    "--set", "gatewayApi.parentRefs[0].namespace=kong",
    "--set", "gatewayApi.hosts[0].path=/api/equipment-management",
    "--set", "kongPlugins.cors.enabled=true",
]
MCP_ON = ["--set", "mcp.enabled=true"]
MCP_ROUTE = MCP_ON + [
    "--set", "mcp.route.enabled=true",
    "--set", "mcp.route.parentRefs[0].name=agent-router", "--set", "mcp.route.parentRefs[0].namespace=envoy-gateway-system",
]


def helm_template(extra_args: list[str]) -> subprocess.CompletedProcess:
    return subprocess.run(["helm", "template", RELEASE, str(CHART_DIR), *extra_args], capture_output=True, text=True)


def render(extra_args: list[str]) -> list[dict]:
    result = helm_template(extra_args)
    if result.returncode != 0:
        raise SystemExit(f"FAIL: helm template {' '.join(extra_args)}:\n{result.stderr}")
    try:
        import yaml  # type: ignore
    except ModuleNotFoundError:  # pragma: no cover - environment guard
        print("SKIP: PyYAML not available; cannot assert selectors", file=sys.stderr)
        raise SystemExit(0)
    return [d for d in yaml.safe_load_all(result.stdout) if d]


def selector_of(doc: dict) -> dict:
    return doc.get("spec", {}).get("selector") or {}


def pod_labels_of(doc: dict) -> dict:
    return doc.get("spec", {}).get("template", {}).get("metadata", {}).get("labels") or {}


def matches(selector: dict, labels: dict) -> bool:
    return bool(selector) and all(labels.get(k) == v for k, v in selector.items())


def check(docs: list[dict], failures: list[str], label: str, names: tuple[str, ...] = (RELEASE,)) -> None:
    services = {d["metadata"]["name"]: d for d in docs if d.get("kind") == "Service"}
    deployments = {d["metadata"]["name"]: d for d in docs if d.get("kind") == "Deployment"}

    if sorted(deployments) != sorted(names):
        failures.append(f"{label}: the chart must render exactly the Deployments {sorted(names)}, got {sorted(deployments)}")
    if sorted(services) != sorted(names):
        failures.append(f"{label}: the chart must render exactly the Services {sorted(names)}, got {sorted(services)}")
    for kind in ("CronJob", "Job", "StatefulSet", "DaemonSet"):
        found = [d["metadata"]["name"] for d in docs if d.get("kind") == kind]
        if found:
            failures.append(f"{label}: this chart has no {kind} (relay and loops run inside the api), got {found}")
    if len(names) > 1:  # every component of a release has its own component label
        comps = [d["spec"]["selector"]["matchLabels"].get("app.kubernetes.io/component") for d in deployments.values()]
        if len(set(comps)) != len(comps):
            failures.append(f"{label}: two Deployments share a component label: {comps}")

    # Every Deployment's own selector must pin a component too, and be satisfied by its pod labels.
    for name, dep in deployments.items():
        match_labels = dep["spec"]["selector"].get("matchLabels") or {}
        if "app.kubernetes.io/component" not in match_labels:
            failures.append(f"{label}: Deployment {name} selector.matchLabels lacks app.kubernetes.io/component")
        if not matches(match_labels, pod_labels_of(dep)):
            failures.append(f"{label}: Deployment {name} pod labels do not satisfy its own selector")

    # The real invariant: each Service selects exactly one Deployment.
    for svc_name, svc in services.items():
        sel = selector_of(svc)
        if "app.kubernetes.io/component" not in sel:
            failures.append(f"{label}: Service {svc_name} selector must pin app.kubernetes.io/component")
        hit = [d for d, dep in deployments.items() if matches(sel, pod_labels_of(dep))]
        if len(hit) != 1:
            failures.append(f"{label}: Service {svc_name} selects {len(hit)} Deployments {sorted(hit)}; expected exactly 1")

    # The HPA scales the api Deployment and owns replicas; the route points at the api Service.
    for hpa in (d for d in docs if d.get("kind") == "HorizontalPodAutoscaler"):
        if hpa["spec"]["scaleTargetRef"]["name"] != RELEASE:
            failures.append(f"{label}: the HPA does not scale the api Deployment")
        if "replicas" in deployments.get(RELEASE, {}).get("spec", {}):
            failures.append(f"{label}: the api Deployment must omit replicas when its HPA owns them")
    for route in (d for d in docs if d.get("kind") == "HTTPRoute"):
        for rule in route["spec"]["rules"]:
            for ref in rule["backendRefs"]:
                if ref["name"] not in services:
                    failures.append(f"{label}: the HTTPRoute points at {ref['name']}, which is not a Service of this chart")


def check_refusals(failures: list[str]) -> None:
    cases = [
        ("without a database source", ["--set", "kafka.brokers=k:9092"], "database.url or database.existingSecret"),
        ("without kafka.brokers", ["--set", "database.url=postgres://u@h/db"], "kafka.brokers"),
        ("with kafka switched off", REQUIRED + ["--set", "kafka.enabled=false"], "Kafka cannot be switched off"),
        ("with EVENT_PUBLISHER through extraEnv", REQUIRED + ["--set", "extraEnv[0].name=EVENT_PUBLISHER", "--set", "extraEnv[0].value=x"], "EVENT_PUBLISHER"),
        ("with a *_MODE through extraEnv", REQUIRED + ["--set", "extraEnv[0].name=DEMAND_MODE", "--set", "extraEnv[0].value=x"], "_MODE"),
        ("with a grace period under the shutdown bound", REQUIRED + ["--set", "terminationGracePeriodSeconds=55"], "terminationGracePeriodSeconds"),
        ("with mcp on and no database source", ["--set", "kafka.brokers=k:9092", "--set", "mcp.enabled=true"], "database.url or database.existingSecret"),
        ("with a grace period under the MCP shutdown bound", REQUIRED + MCP_ON + ["--set", "mcp.terminationGracePeriodSeconds=25"], "mcp.terminationGracePeriodSeconds"),
    ]
    for label, args, needle in cases:
        result = helm_template(args)
        if result.returncode == 0 or needle not in result.stderr:
            failures.append(f"chart rendered (or failed for another reason) {label}")


def main() -> int:
    failures: list[str] = []
    defaults = render(REQUIRED)
    check(defaults, failures, "default values")
    check(render(ENABLE_EVERYTHING), failures, "every optional part on")
    # The MCP server is a second pod: its Service selects only it, the api Service still selects only the api.
    check(render(REQUIRED + MCP_ON), failures, "mcp on", (RELEASE, MCP))
    check(render(ENABLE_EVERYTHING + MCP_ROUTE), failures, "every optional part and the MCP server and its route on", (RELEASE, MCP))
    stray = [d["kind"] for d in defaults if d.get("kind") in {"HorizontalPodAutoscaler", "HTTPRoute", "KongPlugin", "Ingress"}]
    if stray:
        failures.append(f"optional parts rendered with default values: {stray}")
    check_refusals(failures)

    if failures:
        for f in failures:
            print(f"FAIL: {f}")
        return 1
    print("PASS: every Service selects exactly one Deployment (default values, every optional part on, and the MCP server on); the "
          "chart has the api Deployment and, only behind mcp.enabled, the MCP one, and no other workload; the HPA, the routes and the MCP "
          "server are off by default; the chart refuses to render without a database source or brokers, with kafka switched off, with "
          "a mode or publisher switch through extraEnv, or with a grace period under a shutdown bound")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
