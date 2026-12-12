"""Dataset builder (Stage 2A).

Reads synth or extract partitions, produces:
  - train/val/test splits (time-based, no leakage)
  - feature encoders (categorical vocab persisted to JSON,
    numeric scalers persisted)
  - class-weight computation for fraud imbalance

No hard dependency on torch — everything is numpy/pandas/stdlib.
"""

from __future__ import annotations

import json
import math
from dataclasses import dataclass, field
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

import numpy as np
import pandas as pd


# ------------------------------------------------------------------ schema contract

BOOKING_COLS = [
    "id", "tenant_id", "request_id", "quote_id", "state", "source_kind",
    "source_partner_id", "created_at", "hour_of_day", "day_of_week", "month",
    "is_weekend", "zone", "pickup_lat", "pickup_lng", "trip_type",
    "client_segment", "currency", "total_minor", "demand_surge",
    "driver_earnings_minor", "fraud_label", "fraud_archetype", "is_synthetic",
]

PAYMENT_COLS = [
    "id", "tenant_id", "booking_id", "quote_id", "mode", "amount_minor",
    "currency", "psp", "psp_ref", "hosted_url", "state",
    "reward_applied_minor", "idempotency_key", "created_at",
    "fraud_label", "fraud_archetype", "is_synthetic",
]

PAYOUT_COLS = [
    "id", "tenant_id", "partner_id", "booking_id", "amount_minor", "currency",
    "rail", "state", "quote_id", "transfer_id", "fx_rate", "receive_minor",
    "fees_minor", "idempotency_key", "created_at", "updated_at", "is_synthetic",
]

FARM_IN_COLS = [
    "id", "tenant_id", "request_id", "item_id", "quote_id", "booking_id",
    "amount_minor", "currency", "created_at", "is_synthetic",
]


# ------------------------------------------------------------------ loading


def _parse_timestamp(val: Any) -> datetime:
    if isinstance(val, datetime):
        return val.astimezone(timezone.utc) if val.tzinfo else val.replace(tzinfo=timezone.utc)
    if isinstance(val, str):
        # Handle Z suffix
        v = val.replace("Z", "+00:00")
        return datetime.fromisoformat(v)
    if isinstance(val, (int, float)):
        return datetime.fromtimestamp(val, tz=timezone.utc)
    raise ValueError(f"Cannot parse timestamp: {val!r}")


def load_partitions(
    root: Path,
    entity: str,
    source: str = "synth",
    fmt: str = "parquet",
) -> pd.DataFrame:
    """Load all partitions for an entity from the lakehouse.

    `source` is "synth" or "real".
    `fmt` is "parquet" or "jsonl".
    """
    base = root / "ml_extract" / source / entity
    if not base.exists():
        return pd.DataFrame()

    frames: list[pd.DataFrame] = []
    pattern = "*.parquet" if fmt == "parquet" else "*.jsonl"
    for f in sorted(base.rglob(pattern)):
        if fmt == "parquet":
            frames.append(pd.read_parquet(f))
        else:
            rows = []
            for line in f.read_text().splitlines():
                if line.strip():
                    rows.append(json.loads(line))
            if rows:
                frames.append(pd.DataFrame(rows))

    if not frames:
        return pd.DataFrame()
    return pd.concat(frames, ignore_index=True)


# ------------------------------------------------------------------ splits


def time_split(
    df: pd.DataFrame,
    train_frac: float = 0.70,
    val_frac: float = 0.15,
    timestamp_col: str = "created_at",
) -> dict[str, pd.DataFrame]:
    """Time-based split with no timestamp overlap.

    Ordering by timestamp guarantees that val/test never see future data.
    """
    if df.empty:
        return {"train": df.copy(), "val": df.copy(), "test": df.copy()}

    df = df.copy()
    df["_ts"] = df[timestamp_col].apply(_parse_timestamp)
    df = df.sort_values("_ts").reset_index(drop=True)

    n = len(df)
    n_train = int(n * train_frac)
    n_val = int(n * val_frac)

    train = df.iloc[:n_train].drop(columns=["_ts"]).copy()
    val = df.iloc[n_train : n_train + n_val].drop(columns=["_ts"]).copy()
    test = df.iloc[n_train + n_val :].drop(columns=["_ts"]).copy()

    return {"train": train, "val": val, "test": test}


# ------------------------------------------------------------------ encoders


@dataclass
class Encoders:
    """Serializable feature encoders for the training pipeline."""

    categorical_vocab: dict[str, dict[str, int]] = field(default_factory=dict)
    numeric_mean: dict[str, float] = field(default_factory=dict)
    numeric_std: dict[str, float] = field(default_factory=dict)
    numeric_cols: list[str] = field(default_factory=list)
    cat_cols: list[str] = field(default_factory=list)

    def fit(self, df: pd.DataFrame, numeric_cols: list[str], cat_cols: list[str]) -> "Encoders":
        self.numeric_cols = numeric_cols
        self.cat_cols = cat_cols
        for col in numeric_cols:
            self.numeric_mean[col] = float(df[col].mean())
            self.numeric_std[col] = float(df[col].std(ddof=0)) or 1.0
        for col in cat_cols:
            vocab = {"<unk>": 0}
            for val in df[col].dropna().unique():
                vocab[str(val)] = len(vocab)
            self.categorical_vocab[col] = vocab
        return self

    def transform(self, df: pd.DataFrame) -> dict[str, np.ndarray]:
        out: dict[str, np.ndarray] = {}
        for col in self.numeric_cols:
            mu = self.numeric_mean[col]
            sigma = self.numeric_std[col]
            vals = pd.to_numeric(df[col], errors="coerce").fillna(mu).to_numpy()
            out[col] = ((vals - mu) / sigma).astype(np.float64)
        for col in self.cat_cols:
            vocab = self.categorical_vocab.get(col, {"<unk>": 0})
            indices = df[col].fillna("<unk>").apply(lambda x: vocab.get(str(x), 0)).to_numpy()
            out[col] = indices.astype(np.int64)
        return out

    def to_json(self) -> str:
        return json.dumps({
            "categorical_vocab": self.categorical_vocab,
            "numeric_mean": self.numeric_mean,
            "numeric_std": self.numeric_std,
            "numeric_cols": self.numeric_cols,
            "cat_cols": self.cat_cols,
        }, indent=2)

    @classmethod
    def from_json(cls, s: str) -> "Encoders":
        d = json.loads(s)
        return cls(
            categorical_vocab=d.get("categorical_vocab", {}),
            numeric_mean={k: float(v) for k, v in d.get("numeric_mean", {}).items()},
            numeric_std={k: float(v) for k, v in d.get("numeric_std", {}).items()},
            numeric_cols=d.get("numeric_cols", []),
            cat_cols=d.get("cat_cols", []),
        )

    def save(self, path: Path) -> None:
        path.write_text(self.to_json())

    @classmethod
    def load(cls, path: Path) -> "Encoders":
        return cls.from_json(path.read_text())


# ------------------------------------------------------------------ class weights


def compute_class_weights(labels: np.ndarray) -> dict[int, float]:
    """Balanced class weights for binary/multi-class fraud labels.

    weight_i = N / (n_classes * count_i)
    """
    unique, counts = np.unique(labels, return_counts=True)
    n = len(labels)
    n_classes = len(unique)
    weights = {}
    for cls, count in zip(unique, counts):
        weights[int(cls)] = n / (n_classes * count)
    return weights


def fraud_imbalance_ratio(labels: np.ndarray) -> float:
    """Returns minority / majority ratio (e.g. 0.02 for 2% fraud)."""
    unique, counts = np.unique(labels, return_counts=True)
    if len(unique) < 2:
        return 1.0
    return float(min(counts) / max(counts))


# ------------------------------------------------------------------ dataset builder


@dataclass
class DatasetConfig:
    entity: str = "bookings"
    source: str = "synth"          # "synth" or "real"
    fmt: str = "parquet"
    train_frac: float = 0.70
    val_frac: float = 0.15
    numeric_cols: list[str] = field(default_factory=lambda: [
        "hour_of_day", "day_of_week", "month", "pickup_lat", "pickup_lng",
        "total_minor", "demand_surge", "driver_earnings_minor",
    ])
    cat_cols: list[str] = field(default_factory=lambda: [
        "zone", "trip_type", "client_segment", "currency", "state",
    ])
    label_col: str = "fraud_label"


def build_dataset(
    root: Path,
    cfg: DatasetConfig | None = None,
    encoder_out: Path | None = None,
) -> dict[str, Any]:
    """Build train/val/test + encoders + class weights from lakehouse partitions.

    Returns {
        "train": pd.DataFrame,
        "val": pd.DataFrame,
        "test": pd.DataFrame,
        "encoders": Encoders,
        "class_weights": dict[int, float],
        "imbalance_ratio": float,
        "label_distribution": dict[str, int],
    }
    """
    cfg = cfg or DatasetConfig()
    df = load_partitions(root, cfg.entity, source=cfg.source, fmt=cfg.fmt)
    if df.empty:
        empty = {"train": df, "val": df, "test": df,
                 "encoders": Encoders(), "class_weights": {},
                 "imbalance_ratio": 1.0, "label_distribution": {}}
        return empty

    # Ensure numeric cols exist (fill with 0 if missing)
    for col in cfg.numeric_cols:
        if col not in df.columns:
            df[col] = 0.0
    for col in cfg.cat_cols:
        if col not in df.columns:
            df[col] = "<unk>"
    if cfg.label_col not in df.columns:
        df[cfg.label_col] = 0

    splits = time_split(df, train_frac=cfg.train_frac, val_frac=cfg.val_frac)
    train = splits["train"]

    enc = Encoders().fit(train, cfg.numeric_cols, cfg.cat_cols)
    if encoder_out:
        enc.save(encoder_out)

    labels = pd.to_numeric(train[cfg.label_col], errors="coerce").fillna(0).to_numpy().astype(np.int64)
    cw = compute_class_weights(labels)
    ratio = fraud_imbalance_ratio(labels)
    unique, counts = np.unique(labels, return_counts=True)
    dist = {str(k): int(v) for k, v in zip(unique, counts)}

    return {
        "train": train,
        "val": splits["val"],
        "test": splits["test"],
        "encoders": enc,
        "class_weights": cw,
        "imbalance_ratio": ratio,
        "label_distribution": dist,
    }
