"""A/B testing and shadow mode (Stage 2C).

Deterministic hash routing (tenant + entity id) between champion and challenger.
Shadow mode scores challenger without affecting decisions.
Comparison reports with honest metric deltas and sample sizes.
"""

from __future__ import annotations

import hashlib
import json
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Callable

import numpy as np
import pandas as pd

from analytics.ml.registry import FileRegistry, RegistryEntry


# ------------------------------------------------------------------ router


@dataclass
class ABConfig:
    challenger_split_pct: float = 10.0   # % traffic to challenger


class ABRouter:
    """Deterministic A/B router with optional shadow scoring."""

    def __init__(
        self,
        registry: FileRegistry,
        config: ABConfig | None = None,
    ) -> None:
        self.registry = registry
        self.config = config or ABConfig()

    def _bucket(self, tenant_id: str, entity_id: str) -> int:
        h = hashlib.sha256(f"{tenant_id}:{entity_id}".encode("utf-8")).hexdigest()
        return int(h, 16) % 100

    def route(
        self,
        tenant_id: str,
        entity_id: str,
        model_name: str,
        shadow: bool = False,
    ) -> dict[str, Any]:
        """Return routing decision.

        If shadow=True, the decision version is champion, but challenger
        is also scored (shadow=True flag returned).
        """
        champion = self.registry.get_production(model_name)
        if champion is None:
            raise ValueError(f"No production model for {model_name}")

        challenger = self.registry.get_staging(model_name)
        bucket = self._bucket(tenant_id, entity_id)
        use_challenger = (bucket < self.config.challenger_split_pct) and (challenger is not None)

        if shadow:
            return {
                "model_name": model_name,
                "decision_version": champion.version,
                "shadow_version": challenger.version if challenger else None,
                "shadow": True,
                "bucket": bucket,
            }

        if use_challenger:
            return {
                "model_name": model_name,
                "decision_version": challenger.version,
                "shadow_version": None,
                "shadow": False,
                "bucket": bucket,
            }

        return {
            "model_name": model_name,
            "decision_version": champion.version,
            "shadow_version": None,
            "shadow": False,
            "bucket": bucket,
        }

    def comparison_report(
        self,
        model_name: str,
        champion_version: str,
        challenger_version: str,
        holdout_df: pd.DataFrame,
        score_fn: Callable[[pd.DataFrame, RegistryEntry], np.ndarray],
        metric_fn: Callable[[np.ndarray, np.ndarray], float],
        y_true: np.ndarray,
    ) -> dict[str, Any]:
        """Score both versions on holdout and compute metric deltas.

        Returns honest sample sizes and delta.
        """
        champion_entry = self.registry.get_version(model_name, champion_version)
        challenger_entry = self.registry.get_version(model_name, challenger_version)

        champion_preds = score_fn(holdout_df, champion_entry)
        challenger_preds = score_fn(holdout_df, challenger_entry)

        champion_metric = metric_fn(y_true, champion_preds)
        challenger_metric = metric_fn(y_true, challenger_preds)

        return {
            "model_name": model_name,
            "champion_version": champion_version,
            "challenger_version": challenger_version,
            "champion_metric": round(champion_metric, 6),
            "challenger_metric": round(challenger_metric, 6),
            "delta": round(challenger_metric - champion_metric, 6),
            "sample_size": len(y_true),
        }
