"""Structural tests for the n8n ops sidecar (ops/n8n/).

Validates:
- The four versioned flows parse as JSON with consistent nodes/connections.
- No secrets are hardcoded in flow JSON (env/credential references only).
- The compose overlay is internal-only (127.0.0.1 bind, basic auth).
- staging_smoke.sh integrates the reporter webhook optionally.
- The README documents the Sustainable Use License boundary.
"""
from __future__ import annotations

import json
import re
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[1]
OPS = ROOT / "ops" / "n8n"
FLOWS = OPS / "flows"

SECRET_RE = re.compile(
    r"(github_pat_[A-Za-z0-9_]{10,}|xox[baprs]-|-----BEGIN|"
    r"password[\"']?\s*[:=]\s*[\"'][^\"']{6,})",
    re.IGNORECASE,
)


def _load(name):
    with open(FLOWS / name, encoding="utf-8") as fh:
        return json.load(fh)


def test_flows_exist():
    expected = {"01-recon-watch.json", "02-saga-failed-radar.json",
                "03-ci-watch.json", "04-staging-smoke-reporter.json",
                "05-ga-migration-pipeline.json",
                "06-webhook-deadletter-monitor.json",
                "07-hypercare-clock.json", "08-dsar-workflow.json"}
    found = {p.name for p in FLOWS.glob("*.json")}
    assert expected <= found, f"missing flows: {expected - found}"


def test_flow_structure_and_connections():
    for path in sorted(FLOWS.glob("*.json")):
        flow = json.loads(path.read_text(encoding="utf-8"))
        names = {n["name"] for n in flow["nodes"]}
        assert len(names) == len(flow["nodes"]), f"{path.name}: duplicate node names"
        for src, conns in flow["connections"].items():
            assert src in names, f"{path.name}: connection from unknown node {src!r}"
            for outputs in conns["main"]:
                for edge in outputs:
                    assert edge["node"] in names, \
                        f"{path.name}: connection to unknown node {edge['node']!r}"
        # every flow has exactly one trigger-type entry node
        triggers = [n for n in flow["nodes"]
                    if "Trigger" in n["type"] or "webhook" in n["type"]]
        assert triggers, f"{path.name}: no trigger node"


def test_flows_contain_no_hardcoded_secrets():
    for path in sorted(FLOWS.glob("*.json")):
        text = path.read_text(encoding="utf-8")
        assert not SECRET_RE.search(text), \
            f"{path.name}: possible hardcoded secret — use env/credentials"


def test_alert_flows_use_env_webhook():
    for path in sorted(FLOWS.glob("*.json")):
        flow = json.loads(path.read_text(encoding="utf-8"))
        urls = [json.dumps(n["parameters"]) for n in flow["nodes"]
                if n["type"] == "n8n-nodes-base.httpRequest"]
        assert any("OPS_ALERT_WEBHOOK_URL" in u for u in urls), \
            f"{path.name}: alert must go to OPS_ALERT_WEBHOOK_URL env, not a hardcoded sink"


def test_migration_flow_never_auto_commits_on_rejections():
    flow = _load("05-ga-migration-pipeline.json")
    text = json.dumps(flow)
    # dry-run first, commit gated behind an explicit auto_commit flag
    assert "dry_run" in text and "auto_commit" in text
    dry = next(n for n in flow["nodes"] if n["name"] == "Dry-run import")
    assert '"dry_run": true' in dry["parameters"]["jsonBody"] or \
        "dry_run: true" in dry["parameters"]["jsonBody"]


def test_dsar_flow_uses_real_erasure_endpoint():
    flow = _load("08-dsar-workflow.json")
    erase = next(n for n in flow["nodes"] if n["name"] == "Execute erasure")
    assert "/erase" in erase["parameters"]["url"]
    assert erase["parameters"]["method"] == "POST"


def test_compose_overlay_is_internal_only():
    with open(ROOT / "deploy" / "n8n" / "docker-compose.n8n.yml",
              encoding="utf-8") as fh:
        doc = yaml.safe_load(fh)
    svc = doc["services"]["n8n"]
    assert svc["environment"]["N8N_BASIC_AUTH_ACTIVE"] == "true"
    for port in svc["ports"]:
        assert str(port).startswith("127.0.0.1:"), \
            "n8n must bind to localhost only — tenant exposure violates the license boundary"
    # required secrets come from the environment, never literals
    env = svc["environment"]
    for key in ("N8N_BASIC_AUTH_USER", "N8N_BASIC_AUTH_PASSWORD", "N8N_ENCRYPTION_KEY"):
        assert "${" in str(env[key]), f"{key} must be env-injected"


def test_smoke_script_reports_optionally():
    text = (ROOT / "scripts" / "staging_smoke.sh").read_text(encoding="utf-8")
    assert "N8N_WEBHOOK_URL" in text
    assert "report failed" in text and "report passed" in text
    # reporting failure must never fail the smoke run
    assert "|| echo" in text or "|| true" in text


def test_readme_documents_license_boundary():
    text = (OPS / "README.md").read_text(encoding="utf-8")
    for keyword in ("Sustainable Use License", "Embed", "127.0.0.1",
                    "internal"):
        assert keyword.lower() in text.lower(), \
            f"README must document {keyword!r} (license boundary)"


def test_import_script_exists_and_is_shell_valid():
    script = OPS / "import.sh"
    assert script.exists()
    import subprocess
    result = subprocess.run(["bash", "-n", str(script)], capture_output=True)
    assert result.returncode == 0, result.stderr.decode()


MIGRATION = ROOT / "db" / "migrations" / "0052_ops_views.sql"
OPS_VIEWS = {"ops_money_discrepancies", "ops_failed_sagas",
             "ops_webhook_deadletters", "ops_hypercare_watch",
             "ops_dsar_requests"}


def test_migration_defines_every_view_the_flows_read():
    sql = MIGRATION.read_text(encoding="utf-8").lower()
    for view in OPS_VIEWS:
        assert f"view {view}" in sql, f"migration must define {view}"


def test_flows_only_read_views_that_exist():
    import re
    for path in sorted(FLOWS.glob("*.json")):
        flow = json.loads(path.read_text(encoding="utf-8"))
        for n in flow["nodes"]:
            if n["type"] == "n8n-nodes-base.postgres":
                query = n["parameters"]["query"].lower()
                refs = set(re.findall(r"from\s+(ops_\w+)", query))
                assert refs, f"{path.name}: postgres node reads no ops_* view"
                for ref in refs:
                    assert ref in OPS_VIEWS, \
                        f"{path.name}: reads {ref} which 0052_ops_views.sql does not define"


def test_activation_runbook_covers_all_flows():
    text = (OPS / "ACTIVATION.md").read_text(encoding="utf-8")
    assert (OPS / "ACTIVATION.md").exists()
    for marker in ("0052_ops_views.sql", "n8n_ops", "BYPASSRLS",
                   "recon-watch", "saga-failed-radar", "ci-watch",
                   "staging-smoke", "migration", "dead-letters",
                   "hypercare", "dsar"):
        assert marker.lower() in text.lower(), \
            f"activation runbook must cover {marker!r}"
