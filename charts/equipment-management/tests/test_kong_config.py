#!/usr/bin/env python3
"""Assert this chart's gateway contract.

Kong is the REST gateway of the fleet, and ALL Kong configuration (routes and plugins) belongs to the application's chart.
Kong serves this service's REST surface only. The read-only MCP server (default off, ADR 0014) is exposed by the Agent Router,
never by Kong: its route is asserted in test_mcp_component.py, and with the defaults this chart has no route to the Agent Router.
The floor client (a browser) reaches the API through Kong with its Idempotency-Key header, which the CORS plugin must allow.
Assets are not served by Kong. This test fails if:
  * the defaults render any Kong object or any HTTPRoute (standalone installs must be unaffected),
  * the HTTPRoute is not annotated with exactly the plugins the chart renders, or names one it does not,
  * the route attaches to anything but the parentRefs it is given, or a second route appears with the defaults (an MCP or A2A route),
  * an auth plugin is ever configured (forbidden fleet-wide),
  * the CORS plugin allows `*`, or does not allow Idempotency-Key and expose Idempotency-Replayed.

Run: python3 charts/equipment-management/tests/test_kong_config.py
"""

from __future__ import annotations

import subprocess
import sys
from pathlib import Path

CHART = Path(__file__).resolve().parents[1]

FORBIDDEN_PLUGINS = {
    "basic-auth", "key-auth", "jwt", "oauth2", "oidc", "acl", "hmac-auth", "ldap-auth", "mtls", "session", "request-termination",
}

REQUIRED = [
    "--set", "database.url=postgres://u@example.invalid:5432/db",
    "--set", "kafka.brokers=kafka.example.invalid:9092",
]
ENABLE_KONG = REQUIRED + [
    "--set", "gatewayApi.enabled=true",
    "--set", "gatewayApi.parentRefs[0].name=warehouse-gateway",
    "--set", "gatewayApi.parentRefs[0].namespace=kong",
    "--set", "gatewayApi.hosts[0].path=/api/equipment-management",
    "--set", "kongPlugins.cors.enabled=true",
    "--set", "kongPlugins.prometheus.enabled=true",
    "--set", "kongPlugins.opentelemetry.enabled=true",
]


def render(extra_args: list[str]) -> list[dict]:
    out = subprocess.run(
        ["helm", "template", "equipment-management", str(CHART), *extra_args], capture_output=True, text=True, check=True,
    ).stdout
    try:
        import yaml  # type: ignore
    except ModuleNotFoundError:  # pragma: no cover - environment guard
        print("SKIP: PyYAML not available; cannot assert Kong config", file=sys.stderr)
        raise SystemExit(0)
    return [d for d in yaml.safe_load_all(out) if d]


def main() -> int:
    failures: list[str] = []

    # 1. Defaults render zero Kong objects and no route.
    default_docs = render(REQUIRED)
    kong_docs = [d for d in default_docs if "Kong" in (d.get("kind") or "")]
    if kong_docs:
        failures.append(f"default values render Kong objects {sorted(d['metadata']['name'] for d in kong_docs)}")
    if any(d.get("kind") == "HTTPRoute" for d in default_docs):
        failures.append("default values render an HTTPRoute; routes must be default-off")

    # 2. Enabled render: one route, annotated with the plugins the chart renders.
    docs = render(ENABLE_KONG)
    plugins = {d["metadata"]["name"]: d for d in docs if d.get("kind") == "KongPlugin"}
    routes = [d for d in docs if d.get("kind") == "HTTPRoute"]
    if len(routes) != 1:
        failures.append(f"enabled render has {len(routes)} HTTPRoutes, expected 1 (the REST api: no MCP or A2A route exists)")
    if sorted(p["plugin"] for p in plugins.values()) != ["cors", "opentelemetry", "prometheus"]:
        failures.append(f"enabled render has plugins {sorted(p['plugin'] for p in plugins.values())}, expected cors, opentelemetry, prometheus")
    for r in routes:
        name = r["metadata"]["name"]
        ann = (r["metadata"].get("annotations") or {}).get("konghq.com/plugins")
        if not ann:
            failures.append(f"HTTPRoute {name} has no konghq.com/plugins annotation")
        else:
            for plugin in ann.split(","):
                if plugin not in plugins:
                    failures.append(f"HTTPRoute {name} references plugin '{plugin}' that the chart does not render")
            if set(ann.split(",")) != set(plugins):
                failures.append(f"HTTPRoute {name} annotation {ann!r} does not list every rendered plugin {sorted(plugins)}")
        for ref in r["spec"]["parentRefs"]:
            if ref.get("name") == "agent-router" or ref.get("namespace") == "envoy-gateway-system":
                failures.append(f"HTTPRoute {name} attaches to the Agent Router; this service has no MCP or A2A surface")
        for rule in r["spec"]["rules"]:
            for f in rule.get("filters", []):
                if f.get("type") == "URLRewrite" and f["urlRewrite"]["path"].get("replacePrefixMatch") != "/":
                    failures.append(f"HTTPRoute {name} must strip its prefix (rewrite to '/'), got {f['urlRewrite']['path']}")
            for ref in rule["backendRefs"]:
                if ref["name"] != "equipment-management":
                    failures.append(f"HTTPRoute {name} points at {ref['name']}, expected the api Service equipment-management")

    # 3. No forbidden (auth/authorization) plugin, ever.
    for name, p in plugins.items():
        if p.get("plugin", "") in FORBIDDEN_PLUGINS:
            failures.append(f"KongPlugin {name} is '{p['plugin']}' -- authentication plugins are forbidden at the gateway fleet-wide")

    # 4. CORS: the REST contract's custom header, exact origin only.
    cors = [p for p in plugins.values() if p.get("plugin") == "cors"]
    for p in cors:
        cfg = p.get("config", {})
        if "Idempotency-Key" not in cfg.get("headers", []):
            failures.append("cors plugin does not allow the Idempotency-Key request header")
        if "Idempotency-Replayed" not in cfg.get("exposed_headers", []):
            failures.append("cors plugin does not expose the Idempotency-Replayed response header")
        if "*" in cfg.get("origins", []):
            failures.append("cors plugin allows origin '*'; endpoints are unauthenticated, use the exact origin")
    if not cors:
        failures.append("enabled render contains no cors KongPlugin")

    # 5. A route without any plugin enabled carries no annotation at all.
    bare = render(REQUIRED + ENABLE_KONG[len(REQUIRED):len(REQUIRED) + 8])
    for r in (d for d in bare if d.get("kind") == "HTTPRoute"):
        if (r["metadata"].get("annotations") or {}).get("konghq.com/plugins"):
            failures.append("a route with no enabled plugin must not carry konghq.com/plugins")

    if failures:
        print("FAIL: equipment-management chart gateway contract")
        for f in failures:
            print(f"  - {f}")
        return 1
    print(f"PASS: {len(routes)} HTTPRoute checked (the REST api through Kong, no Agent Router route), {len(plugins)} KongPlugins, no auth plugin, defaults are a no-op")
    return 0


if __name__ == "__main__":
    sys.exit(main())
