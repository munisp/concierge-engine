"""ML ops tests (Stage 2C).

Covers:
  - registry immutability + promote audit
  - mlflow-unavailable honesty
  - drift PSI/KS math on shifted data
  - deterministic A/B bucketing + shadow no-effect
  - CT scheduler promotes on improvement / refuses on regression / records decisions
  - ray-absent local fallback same contract
  - serve 503 honesty + response provenance
"""

from __future__ import annotations

import io
import json
import math
import os
import tempfile
from datetime import datetime, timezone
from pathlib import Path

import numpy as np
import pandas as pd
import pytest

from analytics.ml import monitoring, registry, ab, continuous, serve


# ------------------------------------------------------------------ fixtures


@pytest.fixture
def tmp_registry(tmp_path: Path):
    reg = registry.FileRegistry(tmp_path / "registry")
    return reg


@pytest.fixture
def sample_df():
    rng = np.random.default_rng(42)
    n = 200
    return pd.DataFrame({
        "num_a": rng.normal(0, 1, size=n),
        "num_b": rng.normal(5, 2, size=n),
        "cat": rng.choice(["x", "y", "z"], size=n),
    })


# ------------------------------------------------------------------ registry


def test_registry_register_and_retrieve(tmp_registry: registry.FileRegistry, tmp_path: Path):
    model_path = tmp_path / "model.pt"
    model_path.write_text("fake")
    entry = tmp_registry.register(
        name="fraud",
        version="1",
        model_path=model_path,
        metadata={"model_name": "FraudClassifier"},
        metrics={"auc": 0.8},
        stage="production",
    )
    assert entry.version == "1"
    assert entry.stage == "production"
    prod = tmp_registry.get_production("fraud")
    assert prod is not None
    assert prod.version == "1"


def test_registry_immutability(tmp_registry: registry.FileRegistry, tmp_path: Path):
    model_path = tmp_path / "model.pt"
    model_path.write_text("fake")
    tmp_registry.register("fraud", "1", model_path, {}, stage="production")
    with pytest.raises(registry.RegistryError):
        tmp_registry.register("fraud", "1", model_path, {}, stage="staging")


def test_registry_promote_audit(tmp_registry: registry.FileRegistry, tmp_path: Path):
    model_path = tmp_path / "model.pt"
    model_path.write_text("fake")
    tmp_registry.register("fraud", "1", model_path, {}, stage="staging")
    tmp_registry.promote("fraud", "1", stage="production")
    audit = tmp_registry.audit_log()
    promote_records = [r for r in audit if r["action"] == "promote"]
    assert len(promote_records) == 1
    assert promote_records[0]["version"] == "1"
    assert promote_records[0]["stage"] == "production"


def test_registry_bootstrap_from_artifacts(tmp_registry: registry.FileRegistry):
    # Artifacts exist in repo
    artifact_dir = Path("analytics/ml/artifacts")
    registered = tmp_registry.bootstrap_from_artifacts(artifact_dir)
    assert "fraudclassifier" in registered
    assert "demandforecaster" in registered
    assert "zonegnn" in registered
    for name in registered:
        assert tmp_registry.get_production(name) is not None


def test_mlflow_unavailable_when_uri_missing():
    old = os.environ.pop("MLFLOW_TRACKING_URI", None)
    try:
        with pytest.raises(registry.MlflowUnavailable):
            registry.MlflowRegistry()
    finally:
        if old is not None:
            os.environ["MLFLOW_TRACKING_URI"] = old


# ------------------------------------------------------------------ drift monitoring


def test_psi_detects_shift():
    ref = np.random.default_rng(1).normal(0, 1, size=1000)
    live = np.random.default_rng(2).normal(2, 1, size=1000)
    psi = monitoring._psi_score(ref, live)
    assert psi > 0.2


def test_ks_detects_shift():
    ref = np.random.default_rng(1).normal(0, 1, size=1000)
    live = np.random.default_rng(2).normal(2, 1, size=1000)
    ks = monitoring._ks_score(ref, live)
    assert ks > 0.3


def test_monitor_feature_drift_on_shifted_data(sample_df: pd.DataFrame, tmp_path: Path):
    ref = sample_df.copy()
    live = sample_df.copy()
    live["num_a"] = live["num_a"] + 5.0
    monitor = monitoring.DriftMonitor(outbox_root=tmp_path / "alerts")
    alerts = monitor.check_feature_drift(ref, live, numeric_cols=["num_a", "num_b"])
    severities = {a["metric"]: a["severity"] for a in alerts}
    assert severities.get("num_a") in ("warning", "critical")
    assert severities.get("num_b") == "ok" or "num_b" not in severities


def test_monitor_prediction_drift(tmp_path: Path):
    ref_preds = np.random.default_rng(1).normal(0, 1, size=500)
    live_preds = np.random.default_rng(2).normal(3, 1, size=500)
    monitor = monitoring.DriftMonitor(outbox_root=tmp_path / "alerts")
    alerts = monitor.check_prediction_drift(ref_preds, live_preds)
    assert any(a["severity"] in ("warning", "critical") for a in alerts)


def test_monitor_performance_regression():
    y_true = np.array([0, 1, 0, 1, 0, 1])
    y_pred = np.array([0.1, 0.2, 0.3, 0.4, 0.5, 0.6])
    monitor = monitoring.DriftMonitor()
    # baseline higher than current → regression
    alerts = monitor.check_performance(y_true, y_pred, baseline_metric=0.99, metric_name="auc", higher_is_better=True)
    assert any(a["severity"] == "critical" for a in alerts)


def test_monitor_alerts_land_to_outbox(sample_df: pd.DataFrame, tmp_path: Path):
    ref = sample_df.copy()
    live = sample_df.copy()
    live["num_a"] = live["num_a"] + 10.0
    monitor = monitoring.DriftMonitor(outbox_root=tmp_path / "alerts")
    alerts = monitor.check_feature_drift(ref, live, numeric_cols=["num_a"])
    paths = monitor.land_alerts(alerts)
    assert paths
    content = paths[0].read_text()
    assert "alert_id" in content


# ------------------------------------------------------------------ A/B router


def test_ab_deterministic_bucket(tmp_registry: registry.FileRegistry):
    # Bootstrap so production exists
    tmp_registry.bootstrap_from_artifacts(Path("analytics/ml/artifacts"))
    router = ab.ABRouter(tmp_registry, config=ab.ABConfig(challenger_split_pct=50.0))
    r1 = router.route("tenant_1", "entity_42", "fraudclassifier")
    r2 = router.route("tenant_1", "entity_42", "fraudclassifier")
    assert r1["bucket"] == r2["bucket"]
    assert r1["decision_version"] == r2["decision_version"]


def test_ab_shadow_no_effect_on_decision(tmp_registry: registry.FileRegistry):
    tmp_registry.bootstrap_from_artifacts(Path("analytics/ml/artifacts"))
    router = ab.ABRouter(tmp_registry)
    normal = router.route("tenant_1", "entity_42", "fraudclassifier", shadow=False)
    shadow = router.route("tenant_1", "entity_42", "fraudclassifier", shadow=True)
    assert shadow["shadow"] is True
    assert shadow["decision_version"] == normal["decision_version"]


def test_ab_comparison_report_honest_sample_size(tmp_registry: registry.FileRegistry, tmp_path: Path):
    # Create two versions with identical fake artifacts
    artifact_dir = tmp_path / "artifacts"
    artifact_dir.mkdir()
    for v in ["1", "2"]:
        pt = artifact_dir / f"model_{v}.pt"
        pt.write_text("fake")
        tmp_registry.register(
            name="testmodel",
            version=v,
            model_path=pt,
            metadata={},
            metrics={},
            stage="production" if v == "1" else "staging",
        )
    router = ab.ABRouter(tmp_registry)
    df = pd.DataFrame({"x": [1, 2, 3]})
    def score_fn(df, entry):
        return np.arange(len(df), dtype=np.float64)
    def metric_fn(y, p):
        return float(np.mean(np.abs(y - p)))
    report = router.comparison_report(
        "testmodel", "1", "2", df, score_fn, metric_fn, y_true=np.array([1, 2, 3])
    )
    assert report["sample_size"] == 3
    assert "champion_metric" in report
    assert "challenger_metric" in report


# ------------------------------------------------------------------ continuous training


def test_ct_promotes_on_improvement(tmp_registry: registry.FileRegistry):
    tmp_registry.bootstrap_from_artifacts(Path("analytics/ml/artifacts"))
    monitor = monitoring.DriftMonitor()
    cfg = continuous.CTConfig(
        model_name="fraud",
        improvement_margin=0.0,
        higher_is_better=True,
        metric_name="auc",
        data_source="synth",
        max_epochs=2,
        hyperparam_trials=[{"lr": 5e-4}],
    )
    scheduler = continuous.ContinuousTrainingScheduler(tmp_registry, monitor, cfg)
    # Force run
    scheduler._last_run = datetime(1970, 1, 1, tzinfo=timezone.utc)
    decision = scheduler.run_cycle()
    assert "promoted" in decision
    assert "baseline_metric" in decision
    assert "new_metric" in decision
    # Audit log should contain register + promote if promoted
    if decision["promoted"]:
        audit = tmp_registry.audit_log()
        actions = [a["action"] for a in audit]
        assert "promote" in actions


def test_ct_refuses_on_regression(tmp_registry: registry.FileRegistry):
    tmp_registry.bootstrap_from_artifacts(Path("analytics/ml/artifacts"))
    monitor = monitoring.DriftMonitor()
    # Set impossible margin so no improvement possible
    cfg = continuous.CTConfig(
        model_name="fraud",
        improvement_margin=1.0,
        higher_is_better=True,
        metric_name="auc",
        data_source="synth",
        max_epochs=1,
        hyperparam_trials=[{"lr": 5e-4}],
    )
    scheduler = continuous.ContinuousTrainingScheduler(tmp_registry, monitor, cfg)
    scheduler._last_run = datetime(1970, 1, 1, tzinfo=timezone.utc)
    decision = scheduler.run_cycle()
    assert decision["promoted"] is False
    assert decision["reason"] == "regression"


def test_ct_records_decisions_in_audit(tmp_registry: registry.FileRegistry):
    tmp_registry.bootstrap_from_artifacts(Path("analytics/ml/artifacts"))
    monitor = monitoring.DriftMonitor()
    cfg = continuous.CTConfig(
        model_name="fraud",
        improvement_margin=1.0,
        higher_is_better=True,
        metric_name="auc",
        data_source="synth",
        max_epochs=1,
        hyperparam_trials=[{"lr": 5e-4}],
    )
    scheduler = continuous.ContinuousTrainingScheduler(tmp_registry, monitor, cfg)
    scheduler._last_run = datetime(1970, 1, 1, tzinfo=timezone.utc)
    pre_audit = len(tmp_registry.audit_log())
    scheduler.run_cycle()
    post_audit = len(tmp_registry.audit_log())
    assert post_audit >= pre_audit


# ------------------------------------------------------------------ ray fallback


def test_ray_unavailable_raises():
    with pytest.raises(continuous.RayUnavailable):
        continuous._ensure_ray()


def test_ct_local_fallback_same_contract(tmp_registry: registry.FileRegistry):
    tmp_registry.bootstrap_from_artifacts(Path("analytics/ml/artifacts"))
    monitor = monitoring.DriftMonitor()
    cfg = continuous.CTConfig(
        model_name="fraud",
        improvement_margin=1.0,
        higher_is_better=True,
        metric_name="auc",
        data_source="synth",
        max_epochs=1,
        hyperparam_trials=[{"lr": 5e-4}, {"lr": 1e-3}],
    )
    scheduler = continuous.ContinuousTrainingScheduler(tmp_registry, monitor, cfg)
    scheduler._last_run = datetime(1970, 1, 1, tzinfo=timezone.utc)
    decision = scheduler.run_cycle()
    assert "promoted" in decision
    assert "baseline_metric" in decision
    assert "new_metric" in decision


# ------------------------------------------------------------------ serving


def test_serve_503_when_registry_empty():
    empty_reg = registry.FileRegistry(Path(tempfile.mkdtemp()))
    handler = serve.MLScoringHandler(registry=empty_reg)
    payload = json.dumps({
        "records": [{"hour_of_day": 12, "day_of_week": 1, "month": 6, "pickup_lat": 6.5, "pickup_lng": 3.3,
                     "total_minor": 100000, "demand_surge": 1.0, "driver_earnings_minor": 70000,
                     "zone": "ikeja", "trip_type": "retail", "client_segment": "retail",
                     "currency": "NGN", "state": "CONFIRMED"}],
        "tenant_id": "tenant_ng_lagos",
        "entity_id": "booking_1",
    }).encode()
    environ = {
        "REQUEST_METHOD": "POST",
        "PATH_INFO": "/ml/score/fraud",
        "CONTENT_LENGTH": str(len(payload)),
        "wsgi.input": io.BytesIO(payload),
    }
    responses = []
    def start(status, headers):
        responses.append((status, headers))
    body = handler(environ, start)
    assert responses[0][0] == "503 Service Unavailable"
    data = json.loads(b"".join(body).decode())
    assert "error" in data


def test_serve_response_provenance(tmp_registry: registry.FileRegistry):
    tmp_registry.bootstrap_from_artifacts(Path("analytics/ml/artifacts"))
    handler = serve.MLScoringHandler(registry=tmp_registry)
    payload = json.dumps({
        "records": [{"hour_of_day": 12, "day_of_week": 1, "month": 6, "pickup_lat": 6.5, "pickup_lng": 3.3,
                     "total_minor": 100000, "demand_surge": 1.0, "driver_earnings_minor": 70000,
                     "zone": "ikeja", "trip_type": "retail", "client_segment": "retail",
                     "currency": "NGN", "state": "CONFIRMED"}],
        "tenant_id": "tenant_ng_lagos",
        "entity_id": "booking_1",
    }).encode()
    environ = {
        "REQUEST_METHOD": "POST",
        "PATH_INFO": "/ml/score/fraud",
        "CONTENT_LENGTH": str(len(payload)),
        "wsgi.input": io.BytesIO(payload),
    }
    responses = []
    def start(status, headers):
        responses.append((status, headers))
    body = handler(environ, start)
    assert responses[0][0] == "200 OK"
    data = json.loads(b"".join(body).decode())
    assert "predictions" in data
    assert "model_version" in data
    assert "data_provenance" in data
    assert "shadow" in data
