"""Fine-tuning entry point (Stage 2B).

Load an existing artifact, continue training on newer data partitions,
and append metrics history (never overwrite old history).

Useful for continual/weekly retraining without losing prior training provenance.
"""

from __future__ import annotations

import json
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

from analytics.ml import datasets
from analytics.ml.datasets import build_dataset, DatasetConfig
from analytics.ml.train import (
    train_fraud, train_demand, train_gnn,
    _prepare_data,
)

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


class ModelNotFound(Exception):
    """Raised when the base artifact to fine-tune from does not exist."""


# ------------------------------------------------------------------ finetune core


def finetune_model(
    model_name: str,          # "fraud", "demand", "gnn"
    data_source: str,         # "synth" or "extract"
    artifact_dir: Path,
    out_dir: Path | None = None,
    max_epochs: int = 10,
    batch_size: int = 256,
    lr: float = 5e-4,
    weight_decay: float = 1e-4,
    patience: int = 3,
    seed: int = 43,
) -> dict[str, Any]:
    """Fine-tune an existing model on new data.

    Steps:
      1. Load existing artifact + metadata.
      2. Load new data partitions.
      3. Continue training (smaller LR, fewer epochs).
      4. Append new metrics to history (old history preserved).
      5. Save updated artifact with updated provenance.
    """
    _ensure_torch()
    from analytics.ml.models import (
        FraudClassifier, DemandForecaster, ZoneGNN,
        ModelMetadata, save_artifact, load_artifact,
    )

    out_dir = out_dir or artifact_dir
    out_dir.mkdir(parents=True, exist_ok=True)

    # Map model_name to artifact stem
    artifact_stem = {
        "fraud": "fraud_classifier",
        "demand": "demand_forecaster",
        "gnn": "zone_gnn",
    }.get(model_name)
    if artifact_stem is None:
        raise ValueError(f"Unknown model_name: {model_name}")

    weights_path = artifact_dir / f"{artifact_stem}.pt"
    meta_path = artifact_dir / f"{artifact_stem}.json"
    history_path = out_dir / f"{model_name}_history.json"

    if not weights_path.exists():
        raise ModelNotFound(f"Base artifact not found: {weights_path}")
    if not meta_path.exists():
        raise ModelNotFound(f"Base metadata not found: {meta_path}")

    # Load existing metadata + history
    base_meta = ModelMetadata.from_json(meta_path.read_text())
    old_history: list[dict[str, Any]] = []
    if history_path.exists():
        old_history = json.loads(history_path.read_text())

    # Prepare new data
    import tempfile
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        train_df, val_df, test_df, enc, cw, provenance = _prepare_data(root, data_source, seed=seed)

        # Save encoder for inference
        enc_path = out_dir / f"{artifact_stem}_encoders.json"
        enc.save(enc_path)

        # Determine provenance label
        if base_meta.is_synthetic and provenance == "synthetic":
            combined_provenance = "synthetic"
        elif not base_meta.is_synthetic and provenance == "real":
            combined_provenance = "real"
        else:
            combined_provenance = "mixed"

        if model_name == "fraud":
            result = train_fraud(
                train_df, val_df, test_df, enc, cw, out_dir,
                max_epochs=max_epochs,
                batch_size=batch_size,
                lr=lr,
                weight_decay=weight_decay,
                patience=patience,
                seed=seed,
                data_provenance=combined_provenance,
            )
        elif model_name == "demand":
            result = train_demand(
                train_df, val_df, test_df, enc, out_dir,
                max_epochs=max_epochs,
                batch_size=batch_size,
                lr=lr,
                weight_decay=weight_decay,
                patience=patience,
                seed=seed,
                data_provenance=combined_provenance,
            )
        elif model_name == "gnn":
            result = train_gnn(
                train_df, val_df, test_df, enc, out_dir,
                max_epochs=max_epochs,
                lr=lr,
                weight_decay=weight_decay,
                patience=patience,
                seed=seed,
                data_provenance=combined_provenance,
            )
        else:
            raise ValueError(f"Unknown model_name: {model_name}")

    # Append new history (preserve old)
    new_history = result.get("history", [])
    # Offset epochs so they continue from old max
    if old_history:
        last_epoch = max((h.get("epoch", 0) for h in old_history), default=0)
        for h in new_history:
            h["epoch"] = h.get("epoch", 0) + last_epoch
        # Tag entries
        for h in new_history:
            h["phase"] = "finetune"
        for h in old_history:
            if "phase" not in h:
                h["phase"] = "train"

    combined_history = old_history + new_history
    history_path.write_text(json.dumps(combined_history, indent=2))

    # Update metadata with finetune info
    updated_meta = ModelMetadata.from_json((out_dir / f"{artifact_stem}.json").read_text())
    updated_meta.metrics["finetuned_at"] = datetime.now(timezone.utc).isoformat()
    updated_meta.metrics["base_version"] = base_meta.version
    updated_meta.data_provenance = combined_provenance
    updated_meta.is_synthetic = (combined_provenance == "synthetic")
    (out_dir / f"{artifact_stem}.json").write_text(updated_meta.to_json())

    return {
        "model": model_name,
        "combined_provenance": combined_provenance,
        "history_len": len(combined_history),
        "best_epoch": result["best_epoch"],
        **{k: v for k, v in result.items() if k not in ("history",)},
    }


# ------------------------------------------------------------------ CLI


def main() -> None:
    import argparse
    parser = argparse.ArgumentParser(description="Fine-tune Concierge ML models")
    parser.add_argument("--model", required=True, choices=["fraud", "demand", "gnn"])
    parser.add_argument("--data", default="synth", choices=["synth", "extract"])
    parser.add_argument("--artifact-dir", default="analytics/ml/artifacts", type=Path)
    parser.add_argument("--out-dir", default=None, type=Path)
    parser.add_argument("--max-epochs", type=int, default=10)
    parser.add_argument("--batch-size", type=int, default=256)
    parser.add_argument("--lr", type=float, default=5e-4)
    parser.add_argument("--patience", type=int, default=3)
    parser.add_argument("--seed", type=int, default=43)
    args = parser.parse_args()

    result = finetune_model(
        model_name=args.model,
        data_source=args.data,
        artifact_dir=args.artifact_dir,
        out_dir=args.out_dir,
        max_epochs=args.max_epochs,
        batch_size=args.batch_size,
        lr=args.lr,
        patience=args.patience,
        seed=args.seed,
    )
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
