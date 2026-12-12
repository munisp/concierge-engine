"""Drift + degradation monitoring (Stage 2C).

PSI/KS feature drift between reference (training) and live batches,
prediction-distribution drift, performance tracking when labels arrive.

Thresholds produce alert records written to the outbox pattern
(analytics/ml/alerts/ partitioned JSONL) — honest records, never prints.
"""

from __future__ import annotations

import json
import math
import uuid
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from typing import Any, Callable

import numpy as np
import pandas as pd


# ------------------------------------------------------------------ exceptions


class DriftCheckError(Exception):
    """Raised when a drift check cannot be computed (e.g., empty input)."""


# ------------------------------------------------------------------ PSI / KS helpers


def _psi_score(reference: np.ndarray, live: np.ndarray, n_bins: int = 10) -> float:
    """Population Stability Index."""
    ref = np.asarray(reference, dtype=np.float64)
    liv = np.asarray(live, dtype=np.float64)
    if len(ref) == 0 or len(liv) == 0:
        raise DriftCheckError("Empty input for PSI")

    # Use reference quantile bins
    bins = np.percentile(ref, np.linspace(0, 100, n_bins + 1))
    bins = np.unique(bins)
    if len(bins) < 2:
        return 0.0

    ref_counts, _ = np.histogram(ref, bins=bins)
    liv_counts, _ = np.histogram(liv, bins=bins)

    if ref_counts.sum() == 0 or liv_counts.sum() == 0:
        return 0.0

    ref_pct = ref_counts / ref_counts.sum()
    liv_pct = liv_counts / liv_counts.sum()

    psi = 0.0
    for rp, lp in zip(ref_pct, liv_pct):
        if rp == 0 and lp == 0:
            continue
        # Smooth zero bins
        rp = max(rp, 1e-10)
        lp = max(lp, 1e-10)
        psi += (lp - rp) * math.log(lp / rp)
    return float(psi)


def _ks_score(reference: np.ndarray, live: np.ndarray) -> float:
    """Two-sample Kolmogorov-Smirnov statistic (manual ECDF)."""
    ref = np.asarray(reference, dtype=np.float64)
    liv = np.asarray(live, dtype=np.float64)
    if len(ref) == 0 or len(liv) == 0:
        raise DriftCheckError("Empty input for KS")

    combined = np.sort(np.unique(np.concatenate([ref, liv])))
    ref_cdf = np.searchsorted(np.sort(ref), combined, side="right") / len(ref)
    liv_cdf = np.searchsorted(np.sort(liv), combined, side="right") / len(liv)
    return float(np.max(np.abs(ref_cdf - liv_cdf)))


# ------------------------------------------------------------------ drift monitor


@dataclass
class DriftThresholds:
    psi_warning: float = 0.1
    psi_critical: float = 0.25
    ks_warning: float = 0.1
    ks_critical: float = 0.25
    mae_regression_pct: float = 0.05
    auc_regression_abs: float = 0.01


class DriftMonitor:
    """Compute drift checks and emit alert records."""

    def __init__(
        self,
        thresholds: DriftThresholds | None = None,
        outbox_root: Path = Path("analytics/ml/alerts"),
    ) -> None:
        self.thresholds = thresholds or DriftThresholds()
        self.outbox_root = outbox_root

    # ---------------------- feature drift

    def check_feature_drift(
        self,
        reference_df: pd.DataFrame,
        live_df: pd.DataFrame,
        numeric_cols: list[str] | None = None,
    ) -> list[dict[str, Any]]:
        """Return alert records for each numeric feature that drifts."""
        if reference_df.empty or live_df.empty:
            raise DriftCheckError("Reference or live DataFrame is empty")

        numeric_cols = numeric_cols or []
        if not numeric_cols:
            # Infer numeric columns
            numeric_cols = [
                c for c in reference_df.columns
                if pd.api.types.is_numeric_dtype(reference_df[c])
            ]

        alerts: list[dict[str, Any]] = []
        for col in numeric_cols:
            ref_vals = reference_df[col].dropna().to_numpy(dtype=np.float64)
            live_vals = live_df[col].dropna().to_numpy(dtype=np.float64)
            if len(ref_vals) == 0 or len(live_vals) == 0:
                continue

            psi = _psi_score(ref_vals, live_vals)
            ks = _ks_score(ref_vals, live_vals)

            severity = "ok"
            if psi >= self.thresholds.psi_critical or ks >= self.thresholds.ks_critical:
                severity = "critical"
            elif psi >= self.thresholds.psi_warning or ks >= self.thresholds.ks_warning:
                severity = "warning"

            if severity != "ok":
                alerts.append(self._make_alert(
                    check_type="feature_drift",
                    metric=col,
                    values={"psi": round(psi, 6), "ks": round(ks, 6)},
                    severity=severity,
                ))
        return alerts

    # ---------------------- prediction drift

    def check_prediction_drift(
        self,
        reference_preds: np.ndarray,
        live_preds: np.ndarray,
    ) -> list[dict[str, Any]]:
        """Return alert records if prediction distribution drifts."""
        if len(reference_preds) == 0 or len(live_preds) == 0:
            raise DriftCheckError("Empty predictions for drift check")

        psi = _psi_score(reference_preds, live_preds)
        ks = _ks_score(reference_preds, live_preds)

        severity = "ok"
        if psi >= self.thresholds.psi_critical or ks >= self.thresholds.ks_critical:
            severity = "critical"
        elif psi >= self.thresholds.psi_warning or ks >= self.thresholds.ks_warning:
            severity = "warning"

        if severity == "ok":
            return []
        return [self._make_alert(
            check_type="prediction_drift",
            metric="prediction_distribution",
            values={"psi": round(psi, 6), "ks": round(ks, 6)},
            severity=severity,
        )]

    # ---------------------- performance tracking

    def check_performance(
        self,
        y_true: np.ndarray,
        y_pred: np.ndarray,
        baseline_metric: float,
        metric_name: str,
        higher_is_better: bool = True,
    ) -> list[dict[str, Any]]:
        """Return alert records if performance regresses vs baseline."""
        if len(y_true) == 0 or len(y_pred) == 0:
            raise DriftCheckError("Empty labels/predictions for performance check")

        if metric_name == "auc":
            try:
                from sklearn.metrics import roc_auc_score
                if len(np.unique(y_true)) < 2:
                    current = float("nan")
                else:
                    current = float(roc_auc_score(y_true, y_pred))
            except Exception:
                current = float("nan")
        elif metric_name == "mae":
            current = float(np.mean(np.abs(y_true - y_pred)))
        elif metric_name == "rmse":
            current = float(np.sqrt(np.mean((y_true - y_pred) ** 2)))
        else:
            raise DriftCheckError(f"Unsupported metric: {metric_name}")

        if math.isnan(current):
            return [self._make_alert(
                check_type="performance",
                metric=metric_name,
                values={"current": None, "baseline": baseline_metric},
                severity="warning",
            )]

        # Determine regression
        if higher_is_better:
            regressed = (baseline_metric - current) >= self.thresholds.auc_regression_abs
        else:
            regressed = (current - baseline_metric) >= self.thresholds.mae_regression_pct * baseline_metric

        severity = "critical" if regressed else "ok"
        if severity != "ok":
            return [self._make_alert(
                check_type="performance",
                metric=metric_name,
                values={"current": round(current, 6), "baseline": round(baseline_metric, 6)},
                severity=severity,
            )]
        return []

    # ---------------------- outbox landing

    def land_alerts(self, alerts: list[dict[str, Any]]) -> list[Path]:
        """Write alert records to partitioned JSONL outbox."""
        if not alerts:
            return []
        now = datetime.now(timezone.utc)
        dt = now.strftime("%Y-%m-%d")
        part = self.outbox_root / f"dt={dt}"
        part.mkdir(parents=True, exist_ok=True)
        ts_ms = int(now.timestamp() * 1000)
        path = part / f"alerts-{ts_ms}.jsonl"
        with path.open("w") as fh:
            for a in alerts:
                fh.write(json.dumps(a, separators=(",", ":")) + "\n")
        return [path]

    # ---------------------- internal

    def _make_alert(
        self,
        check_type: str,
        metric: str,
        values: dict[str, Any],
        severity: str,
    ) -> dict[str, Any]:
        return {
            "alert_id": str(uuid.uuid4()),
            "timestamp": datetime.now(timezone.utc).isoformat(),
            "check_type": check_type,
            "metric": metric,
            "values": values,
            "severity": severity,
        }


# ------------------------------------------------------------------ convenience


def get_monitor(
    thresholds: DriftThresholds | None = None,
    outbox_root: Path = Path("analytics/ml/alerts"),
) -> DriftMonitor:
    return DriftMonitor(thresholds=thresholds, outbox_root=outbox_root)
