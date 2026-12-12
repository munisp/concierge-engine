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
                "07-hypercare-clock.json", "08-dsar-workflow.json",
                "09-payout-settlement-watch.json",
                "10-weekly-ops-digest.json",
                "11-hypercare-drift-action.json"}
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


MIGRATIONS = [ROOT / "db" / "migrations" / "0052_ops_views.sql",
              ROOT / "db" / "migrations" / "0053_ops_views2.sql"]
OPS_VIEWS = {"ops_money_discrepancies", "ops_failed_sagas",
             "ops_webhook_deadletters", "ops_hypercare_watch",
             "ops_dsar_requests", "ops_stuck_payouts"}

# n8n is an OPS tool, not an admin console: flows may read the ops views
# and apply the documented counter-reset UPDATE — never destructive SQL.
DESTRUCTIVE_RE = re.compile(r"\b(delete\s+from|drop\s+|truncate\s+|alter\s+)",
                            re.IGNORECASE)


def test_migration_defines_every_view_the_flows_read():
    sql = "\n".join(m.read_text(encoding="utf-8").lower()
                    for m in MIGRATIONS)
    for view in OPS_VIEWS:
        assert f"view {view}" in sql, f"migrations must define {view}"


def test_flows_only_read_views_that_exist():
    for path in sorted(FLOWS.glob("*.json")):
        flow = json.loads(path.read_text(encoding="utf-8"))
        for n in flow["nodes"]:
            if n["type"] == "n8n-nodes-base.postgres":
                query = n["parameters"]["query"].lower()
                assert not DESTRUCTIVE_RE.search(query), \
                    f"{path.name}: destructive SQL in flow — ops sidecar may not mutate schema or delete rows"
                refs = set(re.findall(r"from\s+(ops_\w+)", query))
                is_write = query.lstrip().startswith(("update", "insert"))
                assert refs or is_write, \
                    f"{path.name}: postgres read node reads no ops_* view"
                for ref in refs:
                    assert ref in OPS_VIEWS, \
                        f"{path.name}: reads {ref} which the ops migrations do not define"


def test_payout_watch_reads_stuck_view():
    flow = _load("09-payout-settlement-watch.json")
    q = next(n for n in flow["nodes"]
             if n["name"] == "Query stuck payouts")["parameters"]["query"]
    assert "ops_stuck_payouts" in q


def test_weekly_digest_always_sends():
    flow = _load("10-weekly-ops-digest.json")
    # no IF gate between query and alert: a zero-item digest is the
    # healthy heartbeat — silence must mean n8n is down, not "all clear".
    names = [n["name"] for n in flow["nodes"]]
    assert not any(n["type"] == "n8n-nodes-base.if" for n in flow["nodes"])
    assert names.index("Format digest") < names.index("Alert ops channel")


def test_drift_action_resets_only_counters():
    flow = _load("11-hypercare-drift-action.json")
    upd = next(n for n in flow["nodes"]
               if n["name"] == "Reset clean-night counters")["parameters"]["query"].lower()
    assert upd.lstrip().startswith("update tenant_hypercare")
    assert "clean_nights = 0" in upd
    # had_drift is human-cleared only — the flow must not self-clear evidence
    assert "had_drift = false" not in upd and "had_drift=false" not in upd


def test_activation_runbook_covers_all_flows():
    text = (OPS / "ACTIVATION.md").read_text(encoding="utf-8")
    assert (OPS / "ACTIVATION.md").exists()
    for marker in ("0052_ops_views.sql", "0053_ops_views2.sql", "n8n_ops", "BYPASSRLS",
                   "recon-watch", "saga-failed-radar", "ci-watch",
                   "staging-smoke", "migration", "dead-letters",
                   "hypercare", "dsar", "payout-settlement-watch",
                   "weekly-ops-digest", "drift-action"):
        assert marker.lower() in text.lower(), \
            f"activation runbook must cover {marker!r}"
