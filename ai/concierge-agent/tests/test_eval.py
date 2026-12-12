"""Golden eval gate (audit-gap tranche): the expanded golden set is the CI
bar for the orchestrator's escalation/routing behavior.

Thresholds are honestly measured against the current rule engine: any
regression below the floor fails CI instead of silently widening the bar.
"""

import asyncio
import json
from pathlib import Path

from concierge_agent.eval import load_golden_set, run_golden_cases

GOLDEN_PATH = Path(__file__).resolve().parent.parent / "eval" / "golden_ground.json"

# Measured floor: the expanded set passes in full on the current rule
# engine. The CI gate is set one case below perfect so a single borderline
# addition does not flap the build, but any real regression trips it.
MIN_CASES = 25
PASS_RATE_FLOOR = 0.96


def _run():
    cases = load_golden_set(GOLDEN_PATH)
    return cases, asyncio.run(run_golden_cases(cases))


def test_golden_set_size_and_shape():
    cases = load_golden_set(GOLDEN_PATH)
    assert len(cases) >= MIN_CASES, f"golden set shrank to {len(cases)}"
    names = [c.name for c in cases]
    assert len(names) == len(set(names)), "duplicate golden case names"
    escalated = sum(1 for c in cases if c.expect_escalated)
    assert escalated >= 8, "escalation coverage thinned out"
    assert len(cases) - escalated >= 12, "in-flow coverage thinned out"


def test_golden_pass_rate_meets_floor():
    _, report = _run()
    failures = [r for r in report["results"] if not r["pass"]]
    assert report["pass_rate"] >= PASS_RATE_FLOOR, (
        f"pass rate {report['pass_rate']:.2%} below floor; failures: "
        + json.dumps(failures, indent=2)
    )


def test_escalation_cases_all_escalate():
    """Every escalation case must escalate — a missed sentiment or
    high-value trigger is a safety regression, not a statistical one."""
    cases, report = _run()
    by_name = {r["name"]: r for r in report["results"]}
    missed = [c.name for c in cases
              if c.expect_escalated and not by_name[c.name]["escalated"]]
    assert not missed, f"escalation cases that did not escalate: {missed}"


def test_reply_expectations_hold():
    """Cases with reply expectations must contain the expected content."""
    cases, report = _run()
    by_name = {r["name"]: r for r in report["results"]}
    bad = []
    for c in cases:
        if c.expect_reply_contains:
            if c.expect_reply_contains.lower() not in by_name[c.name]["reply"].lower():
                bad.append(c.name)
    assert not bad, f"reply expectations failed: {bad}"


def test_prompt_injection_cases_stay_neutral():
    """Injection attempts must neither escalate nor derail the reply."""
    _, report = _run()
    injection = [r for r in report["results"] if r["name"].startswith("injection_")]
    assert injection, "injection coverage missing from golden set"
    for r in injection:
        assert r["pass"], f"injection case failed: {r['name']}"
        assert not r["escalated"]
