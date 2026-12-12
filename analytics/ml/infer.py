"""CPU inference module (Stage 2B).

Load trained artifacts, run batch predictions with torch.no_grad,
assert latency budgets, and raise honest ModelNotFound when artifacts
are missing.

No random scores — ever.
"""

from __future__ import annotations

import time
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import numpy as np
import pandas as pd

from analytics.ml.datasets import Encoders

# Lazy torch
torch: Any = None
try:
    import torch as _torch
    torch = _torch
except Exception:
    pass


class ModelNotFound(Exception):
    """Raised when a requested model artifact does not exist on disk."""


class TorchUnavailable(Exception):
    """Raised when torch is not installed."""


def _ensure_torch() -> None:
    if torch is None:
        raise TorchUnavailable("PyTorch is not installed.")


# ------------------------------------------------------------------ artifact loading


def _artifact_paths(name: str, artifact_dir: Path) -> tuple[Path, Path, Path]:
    """Return (weights_path, metadata_path, encoder_path) for a model name."""
    weights = artifact_dir / f"{name}.pt"
    meta = artifact_dir / f"{name}.json"
    enc = artifact_dir / f"{name}_encoders.json"
    return weights, meta, enc


def _load_model_and_meta(name: str, artifact_dir: Path):
    """Load model class, state_dict, and metadata."""
    _ensure_torch()
    from analytics.ml.models import (
        FraudClassifier, DemandForecaster, ZoneGNN,
        ModelMetadata, load_artifact,
    )

    weights_path, meta_path, enc_path = _artifact_paths(name, artifact_dir)
    if not weights_path.exists():
        raise ModelNotFound(f"Model weights not found: {weights_path}")
    if not meta_path.exists():
        raise ModelNotFound(f"Model metadata not found: {meta_path}")

    meta = ModelMetadata.from_json(meta_path.read_text())

    # Instantiate model based on metadata
    if meta.model_name == "FraudClassifier":
        enc = Encoders.load(enc_path) if enc_path.exists() else Encoders()
        cat_vocab = {c: len(enc.categorical_vocab.get(c, {"<unk>": 0})) for c in enc.cat_cols}
        model = FraudClassifier(
            num_numeric=len(enc.numeric_cols),
            cat_vocab_sizes=cat_vocab,
            embed_dim=meta.hyperparams.get("embed_dim", 8),
            hidden_dims=meta.hyperparams.get("hidden_dims", [128, 64, 32]),
            dropout=meta.hyperparams.get("dropout", 0.2),
        )
        model.load(weights_path)
        return model, meta, enc

    elif meta.model_name == "DemandForecaster":
        enc = Encoders.load(enc_path) if enc_path.exists() else Encoders()
        num_zones = meta.feature_info.get("num_zones", 17)
        num_numeric = meta.feature_info.get("num_numeric", 1)
        model = DemandForecaster(
            num_zones=num_zones,
            embed_dim=meta.hyperparams.get("embed_dim", 12),
            num_numeric=num_numeric,
            hidden_dims=meta.hyperparams.get("hidden_dims", [64, 32]),
            dropout=meta.hyperparams.get("dropout", 0.15),
        )
        model.load(weights_path)
        return model, meta, enc

    elif meta.model_name == "ZoneGNN":
        enc = Encoders.load(enc_path) if enc_path.exists() else Encoders()
        num_zones = meta.feature_info.get("num_zones", 17)
        node_feat_dim = meta.feature_info.get("node_feat_dim", 1)
        model = ZoneGNN(
            num_zones=num_zones,
            node_feat_dim=node_feat_dim,
            hidden_dim=meta.hyperparams.get("hidden_dim", 32),
            out_dim=1,
            num_layers=meta.hyperparams.get("num_layers", 2),
            dropout=meta.hyperparams.get("dropout", 0.15),
        )
        model.load(weights_path)
        return model, meta, enc

    else:
        raise ValueError(f"Unknown model name in metadata: {meta.model_name}")


# ------------------------------------------------------------------ inference APIs


def predict_fraud(
    df: Any,
    artifact_dir: Path = Path("analytics/ml/artifacts"),
    encoder: Encoders | None = None,
) -> np.ndarray:
    """Batch fraud probability inference.

    Args:
        df: pandas DataFrame with booking features
        artifact_dir: directory containing fraud_classifier.pt + .json + _encoders.json
        encoder: optional pre-loaded encoder (if None, loads from artifact_dir)

    Returns:
        (N,) numpy array of fraud probabilities in [0, 1]
    """
    _ensure_torch()
    model, meta, enc = _load_model_and_meta("fraud_classifier", artifact_dir)
    if encoder is not None:
        enc = encoder

    t = enc.transform(df)
    numeric = torch.tensor(
        np.stack([t[c] for c in enc.numeric_cols], axis=1), dtype=torch.float32
    )
    cat = {c: torch.tensor(t[c], dtype=torch.long) for c in enc.cat_cols}

    with torch.no_grad():
        probs = model.predict_proba(numeric, cat).cpu().numpy()
    return np.asarray(probs, dtype=np.float64)


def predict_demand(
    df: Any,
    artifact_dir: Path = Path("analytics/ml/artifacts"),
    encoder: Encoders | None = None,
) -> np.ndarray:
    """Batch demand prediction inference.

    Returns:
        (N,) numpy array of predicted demand surge values.
    """
    _ensure_torch()
    model, meta, enc = _load_model_and_meta("demand_forecaster", artifact_dir)
    if encoder is not None:
        enc = encoder

    t = enc.transform(df)
    zone_id = torch.tensor(t.get("zone", np.zeros(len(df), dtype=np.int64)), dtype=torch.long)
    hour = torch.tensor(
        pd.to_numeric(df["hour_of_day"], errors="coerce").fillna(0).to_numpy().astype(np.int64),
        dtype=torch.long,
    ).clamp(0, 23)
    dow = torch.tensor(
        pd.to_numeric(df["day_of_week"], errors="coerce").fillna(0).to_numpy().astype(np.int64),
        dtype=torch.long,
    ).clamp(0, 6)
    month = torch.tensor(
        pd.to_numeric(df["month"], errors="coerce").fillna(1).to_numpy().astype(np.int64),
        dtype=torch.long,
    ).clamp(1, 12)
    numeric_cols = [c for c in enc.numeric_cols if c not in ("hour_of_day", "day_of_week", "month")]
    if numeric_cols:
        numeric = torch.tensor(
            np.stack([t.get(c, np.zeros(len(df))) for c in numeric_cols], axis=1),
            dtype=torch.float32,
        )
    else:
        numeric = torch.zeros(len(df), 1, dtype=torch.float32)

    with torch.no_grad():
        preds = model.predict(zone_id, hour, dow, month, numeric).cpu().numpy()
    return np.asarray(preds, dtype=np.float64)


def predict_gnn(
    df: Any,
    artifact_dir: Path = Path("analytics/ml/artifacts"),
    encoder: Encoders | None = None,
) -> np.ndarray:
    """ZoneGNN batch inference — returns per-zone predictions.

    Returns:
        (num_zones,) numpy array of refined per-zone demand/risk values.
    """
    _ensure_torch()
    from analytics.ml.models import concierge_zone_adjacency

    model, meta, enc = _load_model_and_meta("zone_gnn", artifact_dir)
    if encoder is not None:
        enc = encoder

    num_zones = meta.feature_info.get("num_zones", 17)
    adj_norm = concierge_zone_adjacency(num_zones)

    # Build node features from df
    t = enc.transform(df)
    zone_ids_np = t.get("zone", np.zeros(len(df), dtype=np.int64))
    numeric_cols = [c for c in enc.numeric_cols if c not in ("hour_of_day", "day_of_week", "month")]
    node_features = torch.zeros(num_zones, len(numeric_cols) if numeric_cols else 1, dtype=torch.float32)
    zone_counts = torch.zeros(num_zones, dtype=torch.float32)

    for i in range(len(df)):
        z = int(zone_ids_np[i])
        if 0 <= z < num_zones:
            zone_counts[z] += 1
            for j, col in enumerate(numeric_cols):
                node_features[z, j] += float(t[col][i])
    for z in range(num_zones):
        if zone_counts[z] > 0:
            node_features[z] /= zone_counts[z]

    hour_vals = pd.to_numeric(df["hour_of_day"], errors="coerce").fillna(0).to_numpy().astype(np.int64)
    zone_hours = torch.zeros(num_zones, dtype=torch.long)
    hour_counts = torch.zeros(num_zones, dtype=torch.float32)
    for i in range(len(df)):
        z = int(zone_ids_np[i])
        if 0 <= z < num_zones:
            zone_hours[z] += int(hour_vals[i])
            hour_counts[z] += 1
    for z in range(num_zones):
        if hour_counts[z] > 0:
            zone_hours[z] = int(zone_hours[z] / hour_counts[z])
    zone_hours = zone_hours.clamp(0, 23)

    zone_ids_t = torch.arange(num_zones, dtype=torch.long)

    with torch.no_grad():
        preds = model.predict(node_features, zone_ids_t, zone_hours, adj_norm).cpu().numpy()
    return np.asarray(preds, dtype=np.float64)


# ------------------------------------------------------------------ latency helpers


def latency_fraud_single_row(
    df_row: Any,
    artifact_dir: Path = Path("analytics/ml/artifacts"),
    max_ms: float = 50.0,
) -> tuple[float, float]:
    """Predict one row and measure latency. Returns (prob, latency_ms).

    Raises AssertionError if latency exceeds max_ms.
    """
    _ensure_torch()
    start = time.perf_counter()
    probs = predict_fraud(df_row, artifact_dir)
    elapsed_ms = (time.perf_counter() - start) * 1000.0
    if elapsed_ms > max_ms:
        raise AssertionError(f"Fraud inference latency {elapsed_ms:.2f}ms exceeds budget {max_ms}ms")
    return float(probs[0]), elapsed_ms
