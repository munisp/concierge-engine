"""Training loops for FraudClassifier, DemandForecaster, ZoneGNN (Stage 2B).

Proper training with:
  - AdamW + cosine/plateau LR
  - Early stopping on val metric (AUC fraud, MAE demand)
  - Gradient clipping
  - Checkpoint best weights
  - Metrics logged to JSON with honest provenance

CLI:
  python3 -m analytics.ml.train --model fraud|demand|gnn --data synth|extract --out analytics/ml/artifacts/
"""

from __future__ import annotations

import argparse
import json
import math
import random
import time
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

import numpy as np
import pandas as pd

from analytics.ml import datasets
from analytics.ml.datasets import DatasetConfig, build_dataset, Encoders
from analytics.ml.synth import SynthConfig, run_synth

# Lazy torch
torch: Any = None
try:
    import torch as _torch
    torch = _torch
except Exception:
    pass


def _ensure_torch() -> None:
    if torch is None:
        raise ImportError("PyTorch is not installed.")


def _set_seed(seed: int = 42) -> None:
    random.seed(seed)
    np.random.seed(seed)
    if torch is not None:
        torch.manual_seed(seed)
        if hasattr(torch, "set_num_threads"):
            torch.set_num_threads(2)


# ------------------------------------------------------------------ data prep


def _build_fraud_tensors(
    df: pd.DataFrame,
    enc: Encoders,
) -> tuple[torch.Tensor, dict[str, torch.Tensor], torch.Tensor]:
    """Convert DataFrame → (numeric, categorical, label) tensors for fraud model."""
    _ensure_torch()
    t = enc.transform(df)
    numeric = torch.tensor(
        np.stack([t[c] for c in enc.numeric_cols], axis=1), dtype=torch.float32
    )
    cat = {c: torch.tensor(t[c], dtype=torch.long) for c in enc.cat_cols}
    labels = torch.tensor(
        pd.to_numeric(df["fraud_label"], errors="coerce").fillna(0).to_numpy(),
        dtype=torch.float32,
    )
    return numeric, cat, labels


def _build_demand_tensors(
    df: pd.DataFrame,
    enc: Encoders,
) -> tuple[torch.Tensor, torch.Tensor, torch.Tensor, torch.Tensor, torch.Tensor, torch.Tensor]:
    """Convert DataFrame → (zone_id, hour, dow, month, numeric, target) for demand model."""
    _ensure_torch()
    t = enc.transform(df)
    zone_id = torch.tensor(t.get("zone", np.zeros(len(df), dtype=np.int64)), dtype=torch.long)
    # Use RAW integer values for embeddings (not normalized)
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

    # Target: demand_surge (continuous)
    target = torch.tensor(
        pd.to_numeric(df["demand_surge"], errors="coerce").fillna(1.0).to_numpy(),
        dtype=torch.float32,
    )
    return zone_id, hour, dow, month, numeric, target


def _build_gnn_tensors(
    df: pd.DataFrame,
    enc: Encoders,
    adj_norm: torch.Tensor,
) -> tuple[torch.Tensor, torch.Tensor, torch.Tensor, torch.Tensor, torch.Tensor]:
    """Aggregate per-zone features for GNN.

    Returns node_features, zone_ids, hour, target, adj_norm.
    """
    _ensure_torch()
    num_zones = adj_norm.size(0)
    # Aggregate per-zone: mean of numeric features per zone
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

    # Average
    for z in range(num_zones):
        if zone_counts[z] > 0:
            node_features[z] /= zone_counts[z]

    # Use mean hour across bookings per zone as node hour (RAW, not normalized)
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

    # Target: mean demand_surge per zone
    demand_vals = pd.to_numeric(df["demand_surge"], errors="coerce").fillna(1.0).to_numpy()
    target = torch.zeros(num_zones, dtype=torch.float32)
    for i in range(len(df)):
        z = int(zone_ids_np[i])
        if 0 <= z < num_zones:
            target[z] += float(demand_vals[i])
    for z in range(num_zones):
        if zone_counts[z] > 0:
            target[z] /= zone_counts[z]

    return node_features, zone_ids_t, zone_hours, target, adj_norm


# ------------------------------------------------------------------ metrics


def _auc_score(y_true: np.ndarray, y_pred: np.ndarray) -> float:
    """Compute ROC-AUC using sklearn if available, else fallback."""
    try:
        from sklearn.metrics import roc_auc_score
        if len(np.unique(y_true)) < 2:
            return float("nan")
        return float(roc_auc_score(y_true, y_pred))
    except Exception:
        return float("nan")


def _mae_score(y_true: np.ndarray, y_pred: np.ndarray) -> float:
    return float(np.mean(np.abs(y_true - y_pred)))


def _rmse_score(y_true: np.ndarray, y_pred: np.ndarray) -> float:
    return float(np.sqrt(np.mean((y_true - y_pred) ** 2)))


# ------------------------------------------------------------------ training loops


def train_fraud(
    train_df: pd.DataFrame,
    val_df: pd.DataFrame,
    test_df: pd.DataFrame,
    enc: Encoders,
    class_weights: dict[int, float],
    out_dir: Path,
    max_epochs: int = 30,
    batch_size: int = 256,
    lr: float = 1e-3,
    weight_decay: float = 1e-4,
    patience: int = 5,
    clip_grad: float = 1.0,
    seed: int = 42,
    data_provenance: str = "synthetic",
) -> dict[str, Any]:
    """Train FraudClassifier. Early stop on val AUC."""
    _ensure_torch()
    from analytics.ml.models import FraudClassifier, ModelMetadata, save_artifact

    _set_seed(seed)
    device = torch.device("cpu")

    # Build vocab sizes from encoder
    cat_vocab_sizes = {c: len(enc.categorical_vocab.get(c, {"<unk>": 0})) for c in enc.cat_cols}

    model = FraudClassifier(
        num_numeric=len(enc.numeric_cols),
        cat_vocab_sizes=cat_vocab_sizes,
        embed_dim=8,
        hidden_dims=[128, 64, 32],
        dropout=0.2,
    ).to(device)

    pos_weight = torch.tensor(class_weights.get(1, 1.0) / class_weights.get(0, 1.0), dtype=torch.float32)
    criterion = torch.nn.BCEWithLogitsLoss(pos_weight=pos_weight)
    optimizer = torch.optim.AdamW(model.parameters(), lr=lr, weight_decay=weight_decay)
    scheduler = torch.optim.lr_scheduler.CosineAnnealingLR(optimizer, T_max=max_epochs)

    # Tensors
    train_num, train_cat, train_y = _build_fraud_tensors(train_df, enc)
    val_num, val_cat, val_y = _build_fraud_tensors(val_df, enc)
    test_num, test_cat, test_y = _build_fraud_tensors(test_df, enc)

    best_auc = -1.0
    best_epoch = 0
    patience_counter = 0
    history: list[dict[str, Any]] = []

    n_train = len(train_y)
    for epoch in range(1, max_epochs + 1):
        model.train()
        perm = torch.randperm(n_train)
        epoch_losses = []
        for i in range(0, n_train, batch_size):
            idx = perm[i : i + batch_size]
            num_b = train_num[idx]
            cat_b = {k: v[idx] for k, v in train_cat.items()}
            y_b = train_y[idx].unsqueeze(-1)
            optimizer.zero_grad()
            logits = model(num_b, cat_b)
            loss = criterion(logits, y_b.unsqueeze(-1) if y_b.ndim == 1 else y_b)
            loss.backward()
            torch.nn.utils.clip_grad_norm_(model.parameters(), clip_grad)
            optimizer.step()
            epoch_losses.append(loss.item())

        scheduler.step()

        # Validation
        model.eval()
        with torch.no_grad():
            val_logits = model(val_num, val_cat).squeeze().cpu().numpy()
            val_probs = 1.0 / (1.0 + np.exp(-val_logits))
        val_auc = _auc_score(val_y.cpu().numpy(), val_probs)
        val_loss = float(criterion(torch.tensor(val_logits, dtype=torch.float32).unsqueeze(-1), val_y.unsqueeze(-1)).item())

        epoch_metrics = {
            "epoch": epoch,
            "train_loss": float(np.mean(epoch_losses)),
            "val_loss": val_loss,
            "val_auc": val_auc,
        }
        history.append(epoch_metrics)

        # Early stopping
        if val_auc > best_auc:
            best_auc = val_auc
            best_epoch = epoch
            patience_counter = 0
            # Save best
            artifact_path = out_dir / "fraud_classifier.pt"
            # Save encoder alongside artifact
            enc_path = out_dir / "fraud_classifier_encoders.json"
            enc.save(enc_path)
            meta = ModelMetadata(
                model_name="FraudClassifier",
                version="1.0.0",
                trained_at=datetime.now(timezone.utc).isoformat(),
                data_provenance=data_provenance,
                is_synthetic=(data_provenance == "synthetic"),
                metrics={"val_auc": val_auc, "val_loss": val_loss},
                hyperparams={
                    "max_epochs": max_epochs,
                    "batch_size": batch_size,
                    "lr": lr,
                    "weight_decay": weight_decay,
                    "hidden_dims": [128, 64, 32],
                    "embed_dim": 8,
                    "dropout": 0.2,
                },
                param_count=sum(p.numel() for p in model.parameters()),
                feature_info={"numeric_cols": enc.numeric_cols, "cat_cols": enc.cat_cols},
            )
            save_artifact(model, artifact_path, meta)
        else:
            patience_counter += 1
            if patience_counter >= patience:
                break

    # Final test eval
    model.eval()
    with torch.no_grad():
        test_logits = model(test_num, test_cat).squeeze().cpu().numpy()
        test_probs = 1.0 / (1.0 + np.exp(-test_logits))
    test_auc = _auc_score(test_y.cpu().numpy(), test_probs)

    # Update metadata with test metrics
    meta_path = out_dir / "fraud_classifier.json"
    if meta_path.exists():
        from analytics.ml.models import ModelMetadata
        meta = ModelMetadata.from_json(meta_path.read_text())
        meta.metrics["test_auc"] = test_auc
        meta.metrics["best_epoch"] = best_epoch
        meta.metrics["final_epochs"] = epoch
        meta_path.write_text(meta.to_json())

    return {
        "best_epoch": best_epoch,
        "best_val_auc": best_auc,
        "test_auc": test_auc,
        "history": history,
        "artifact": str(out_dir / "fraud_classifier.pt"),
    }


def train_demand(
    train_df: pd.DataFrame,
    val_df: pd.DataFrame,
    test_df: pd.DataFrame,
    enc: Encoders,
    out_dir: Path,
    max_epochs: int = 30,
    batch_size: int = 256,
    lr: float = 1e-3,
    weight_decay: float = 1e-4,
    patience: int = 5,
    clip_grad: float = 1.0,
    seed: int = 42,
    data_provenance: str = "synthetic",
) -> dict[str, Any]:
    """Train DemandForecaster. Early stop on val MAE."""
    _ensure_torch()
    from analytics.ml.models import DemandForecaster, ModelMetadata, save_artifact

    _set_seed(seed)
    device = torch.device("cpu")

    num_zones = max(
        len(enc.categorical_vocab.get("zone", {"<unk>": 0})),
        int(train_df["zone"].nunique()) + 1 if "zone" in train_df.columns else 17,
    )

    # Determine actual numeric dim from the data tensors
    _, _, _, _, train_numeric, _ = _build_demand_tensors(train_df, enc)
    actual_num_numeric = train_numeric.shape[1]

    model = DemandForecaster(
        num_zones=num_zones,
        embed_dim=12,
        num_numeric=actual_num_numeric,
        hidden_dims=[64, 32],
        dropout=0.15,
    ).to(device)

    criterion = torch.nn.MSELoss()
    optimizer = torch.optim.AdamW(model.parameters(), lr=lr, weight_decay=weight_decay)
    scheduler = torch.optim.lr_scheduler.ReduceLROnPlateau(optimizer, mode="min", patience=3, factor=0.5)

    train_z, train_h, train_d, train_m, train_n, train_y = _build_demand_tensors(train_df, enc)
    val_z, val_h, val_d, val_m, val_n, val_y = _build_demand_tensors(val_df, enc)
    test_z, test_h, test_d, test_m, test_n, test_y = _build_demand_tensors(test_df, enc)

    best_mae = float("inf")
    best_epoch = 0
    patience_counter = 0
    history: list[dict[str, Any]] = []

    n_train = len(train_y)
    for epoch in range(1, max_epochs + 1):
        model.train()
        perm = torch.randperm(n_train)
        epoch_losses = []
        for i in range(0, n_train, batch_size):
            idx = perm[i : i + batch_size]
            optimizer.zero_grad()
            pred = model(train_z[idx], train_h[idx], train_d[idx], train_m[idx], train_n[idx]).squeeze()
            loss = criterion(pred, train_y[idx])
            loss.backward()
            torch.nn.utils.clip_grad_norm_(model.parameters(), clip_grad)
            optimizer.step()
            epoch_losses.append(loss.item())

        # Validation
        model.eval()
        with torch.no_grad():
            val_pred = model(val_z, val_h, val_d, val_m, val_n).squeeze().cpu().numpy()
        val_mae = _mae_score(val_y.cpu().numpy(), val_pred)
        val_rmse = _rmse_score(val_y.cpu().numpy(), val_pred)

        scheduler.step(val_mae)

        epoch_metrics = {
            "epoch": epoch,
            "train_loss": float(np.mean(epoch_losses)),
            "val_mae": val_mae,
            "val_rmse": val_rmse,
        }
        history.append(epoch_metrics)

        if val_mae < best_mae:
            best_mae = val_mae
            best_epoch = epoch
            patience_counter = 0
            enc_path = out_dir / "demand_forecaster_encoders.json"
            enc.save(enc_path)
            artifact_path = out_dir / "demand_forecaster.pt"
            meta = ModelMetadata(
                model_name="DemandForecaster",
                version="1.0.0",
                trained_at=datetime.now(timezone.utc).isoformat(),
                data_provenance=data_provenance,
                is_synthetic=(data_provenance == "synthetic"),
                metrics={"val_mae": val_mae, "val_rmse": val_rmse},
                hyperparams={
                    "max_epochs": max_epochs,
                    "batch_size": batch_size,
                    "lr": lr,
                    "weight_decay": weight_decay,
                    "hidden_dims": [64, 32],
                    "embed_dim": 12,
                    "dropout": 0.15,
                },
                param_count=sum(p.numel() for p in model.parameters()),
                feature_info={"num_zones": num_zones, "num_numeric": actual_num_numeric},
            )
            save_artifact(model, artifact_path, meta)
        else:
            patience_counter += 1
            if patience_counter >= patience:
                break

    # Test eval
    model.eval()
    with torch.no_grad():
        test_pred = model(test_z, test_h, test_d, test_m, test_n).squeeze().cpu().numpy()
    test_mae = _mae_score(test_y.cpu().numpy(), test_pred)
    test_rmse = _rmse_score(test_y.cpu().numpy(), test_pred)

    meta_path = out_dir / "demand_forecaster.json"
    if meta_path.exists():
        from analytics.ml.models import ModelMetadata
        meta = ModelMetadata.from_json(meta_path.read_text())
        meta.metrics["test_mae"] = test_mae
        meta.metrics["test_rmse"] = test_rmse
        meta.metrics["best_epoch"] = best_epoch
        meta.metrics["final_epochs"] = epoch
        meta_path.write_text(meta.to_json())

    return {
        "best_epoch": best_epoch,
        "best_val_mae": best_mae,
        "test_mae": test_mae,
        "test_rmse": test_rmse,
        "history": history,
        "artifact": str(out_dir / "demand_forecaster.pt"),
    }


def train_gnn(
    train_df: pd.DataFrame,
    val_df: pd.DataFrame,
    test_df: pd.DataFrame,
    enc: Encoders,
    out_dir: Path,
    max_epochs: int = 30,
    lr: float = 1e-3,
    weight_decay: float = 1e-4,
    patience: int = 5,
    clip_grad: float = 1.0,
    seed: int = 42,
    data_provenance: str = "synthetic",
) -> dict[str, Any]:
    """Train ZoneGNN. Early stop on val MAE."""
    _ensure_torch()
    from analytics.ml.models import (
        ZoneGNN, ModelMetadata, save_artifact, concierge_zone_adjacency,
    )

    _set_seed(seed)
    device = torch.device("cpu")

    num_zones = max(
        len(enc.categorical_vocab.get("zone", {"<unk>": 0})),
        int(train_df["zone"].nunique()) + 1 if "zone" in train_df.columns else 17,
    )
    adj_norm = concierge_zone_adjacency(num_zones).to(device)

    # Determine actual node feature dim from data tensors
    train_nf, _, _, _, _ = _build_gnn_tensors(train_df, enc, adj_norm)
    actual_node_feat_dim = train_nf.shape[1]

    model = ZoneGNN(
        num_zones=num_zones,
        node_feat_dim=actual_node_feat_dim,
        hidden_dim=32,
        out_dim=1,
        num_layers=2,
        dropout=0.15,
    ).to(device)

    criterion = torch.nn.MSELoss()
    optimizer = torch.optim.AdamW(model.parameters(), lr=lr, weight_decay=weight_decay)
    scheduler = torch.optim.lr_scheduler.ReduceLROnPlateau(optimizer, mode="min", patience=3, factor=0.5)

    train_nf, train_zid, train_h, train_y, _ = _build_gnn_tensors(train_df, enc, adj_norm)
    val_nf, val_zid, val_h, val_y, _ = _build_gnn_tensors(val_df, enc, adj_norm)
    test_nf, test_zid, test_h, test_y, _ = _build_gnn_tensors(test_df, enc, adj_norm)

    best_mae = float("inf")
    best_epoch = 0
    patience_counter = 0
    history: list[dict[str, Any]] = []

    for epoch in range(1, max_epochs + 1):
        model.train()
        optimizer.zero_grad()
        pred = model(train_nf, train_zid, train_h, adj_norm).squeeze()
        loss = criterion(pred, train_y)
        loss.backward()
        torch.nn.utils.clip_grad_norm_(model.parameters(), clip_grad)
        optimizer.step()

        # Validation
        model.eval()
        with torch.no_grad():
            val_pred = model(val_nf, val_zid, val_h, adj_norm).squeeze().cpu().numpy()
        val_mae = _mae_score(val_y.cpu().numpy(), val_pred)
        val_rmse = _rmse_score(val_y.cpu().numpy(), val_pred)

        scheduler.step(val_mae)

        epoch_metrics = {
            "epoch": epoch,
            "train_loss": loss.item(),
            "val_mae": val_mae,
            "val_rmse": val_rmse,
        }
        history.append(epoch_metrics)

        if val_mae < best_mae:
            best_mae = val_mae
            best_epoch = epoch
            patience_counter = 0
            enc_path = out_dir / "zone_gnn_encoders.json"
            enc.save(enc_path)
            artifact_path = out_dir / "zone_gnn.pt"
            meta = ModelMetadata(
                model_name="ZoneGNN",
                version="1.0.0",
                trained_at=datetime.now(timezone.utc).isoformat(),
                data_provenance=data_provenance,
                is_synthetic=(data_provenance == "synthetic"),
                metrics={"val_mae": val_mae, "val_rmse": val_rmse},
                hyperparams={
                    "max_epochs": max_epochs,
                    "lr": lr,
                    "weight_decay": weight_decay,
                    "hidden_dim": 32,
                    "num_layers": 2,
                    "dropout": 0.15,
                },
                param_count=sum(p.numel() for p in model.parameters()),
                feature_info={"num_zones": num_zones, "node_feat_dim": actual_node_feat_dim},
            )
            save_artifact(model, artifact_path, meta)
        else:
            patience_counter += 1
            if patience_counter >= patience:
                break

    # Test eval
    model.eval()
    with torch.no_grad():
        test_pred = model(test_nf, test_zid, test_h, adj_norm).squeeze().cpu().numpy()
    test_mae = _mae_score(test_y.cpu().numpy(), test_pred)
    test_rmse = _rmse_score(test_y.cpu().numpy(), test_pred)

    meta_path = out_dir / "zone_gnn.json"
    if meta_path.exists():
        from analytics.ml.models import ModelMetadata
        meta = ModelMetadata.from_json(meta_path.read_text())
        meta.metrics["test_mae"] = test_mae
        meta.metrics["test_rmse"] = test_rmse
        meta.metrics["best_epoch"] = best_epoch
        meta.metrics["final_epochs"] = epoch
        meta_path.write_text(meta.to_json())

    return {
        "best_epoch": best_epoch,
        "best_val_mae": best_mae,
        "test_mae": test_mae,
        "test_rmse": test_rmse,
        "history": history,
        "artifact": str(out_dir / "zone_gnn.pt"),
    }


# ------------------------------------------------------------------ CLI


def _prepare_data(
    root: Path,
    data_source: str,
    seed: int = 42,
) -> tuple[pd.DataFrame, pd.DataFrame, pd.DataFrame, Encoders, dict[int, float], str]:
    """Generate/load data and return train/val/test + encoders + weights + provenance."""
    if data_source == "synth":
        cfg = SynthConfig(n_bookings=20_000, seed=seed, fraud_base_rate=0.02)
        run_synth(root, cfg=cfg, fmt="parquet")
        provenance = "synthetic"
    else:
        provenance = "real"

    dcfg = DatasetConfig(entity="bookings", source=data_source, fmt="parquet")
    result = build_dataset(root, cfg=dcfg)
    return (
        result["train"],
        result["val"],
        result["test"],
        result["encoders"],
        result.get("class_weights", {}),
        provenance,
    )


def main() -> None:
    parser = argparse.ArgumentParser(description="Train Concierge ML models")
    parser.add_argument("--model", required=True, choices=["fraud", "demand", "gnn"])
    parser.add_argument("--data", default="synth", choices=["synth", "extract"])
    parser.add_argument("--out", default="analytics/ml/artifacts", type=Path)
    parser.add_argument("--max-epochs", type=int, default=30)
    parser.add_argument("--batch-size", type=int, default=256)
    parser.add_argument("--lr", type=float, default=1e-3)
    parser.add_argument("--patience", type=int, default=5)
    parser.add_argument("--seed", type=int, default=42)
    args = parser.parse_args()

    out_dir = Path(args.out)
    out_dir.mkdir(parents=True, exist_ok=True)

    # Use a temp root for synth generation
    import tempfile
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        train_df, val_df, test_df, enc, cw, provenance = _prepare_data(root, args.data, seed=args.seed)

        if args.model == "fraud":
            result = train_fraud(
                train_df, val_df, test_df, enc, cw, out_dir,
                max_epochs=args.max_epochs,
                batch_size=args.batch_size,
                lr=args.lr,
                patience=args.patience,
                seed=args.seed,
                data_provenance=provenance,
            )
        elif args.model == "demand":
            result = train_demand(
                train_df, val_df, test_df, enc, out_dir,
                max_epochs=args.max_epochs,
                batch_size=args.batch_size,
                lr=args.lr,
                patience=args.patience,
                seed=args.seed,
                data_provenance=provenance,
            )
        elif args.model == "gnn":
            result = train_gnn(
                train_df, val_df, test_df, enc, out_dir,
                max_epochs=args.max_epochs,
                lr=args.lr,
                patience=args.patience,
                seed=args.seed,
                data_provenance=provenance,
            )
        else:
            raise ValueError(f"Unknown model: {args.model}")

    # Save metrics history JSON
    history_path = out_dir / f"{args.model}_history.json"
    history_path.write_text(json.dumps(result["history"], indent=2))

    print(f"Training complete for {args.model}")
    print(json.dumps({k: v for k, v in result.items() if k != "history"}, indent=2))


if __name__ == "__main__":
    main()
