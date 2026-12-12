"""Model registry (Stage 2C).

File-based default under analytics/ml/registry/:
  models/<name>/<version>/{model.pt, metadata.json, metrics.json}

Immutable versions, promote staging→production with audit log.

Optional MLflow client (lazy import); when MLFLOW_TRACKING_URI unset →
honest MlflowUnavailable. File registry is the honest default.
"""

from __future__ import annotations

import hashlib
import json
import os
import shutil
from dataclasses import dataclass, field
from datetime import datetime, timezone
from pathlib import Path
from typing import Any


# ------------------------------------------------------------------ exceptions


class MlflowUnavailable(Exception):
    """Raised when MLflow is requested but not configured or not installed."""


class RegistryError(Exception):
    """Raised on registry structural errors (missing model, version conflict, etc)."""


# ------------------------------------------------------------------ file registry


@dataclass
class RegistryEntry:
    name: str
    version: str
    model_path: Path
    metadata_path: Path
    metrics_path: Path
    encoder_path: Path | None = None
    stage: str = "staging"          # "staging" | "production"
    created_at: str = ""

    def to_dict(self) -> dict[str, Any]:
        d: dict[str, Any] = {
            "name": self.name,
            "version": self.version,
            "model_path": str(self.model_path),
            "metadata_path": str(self.metadata_path),
            "metrics_path": str(self.metrics_path),
            "stage": self.stage,
            "created_at": self.created_at,
        }
        if self.encoder_path is not None:
            d["encoder_path"] = str(self.encoder_path)
        return d

    @classmethod
    def from_dict(cls, d: dict[str, Any]) -> "RegistryEntry":
        return cls(
            name=d["name"],
            version=d["version"],
            model_path=Path(d["model_path"]),
            metadata_path=Path(d["metadata_path"]),
            metrics_path=Path(d["metrics_path"]),
            encoder_path=Path(d["encoder_path"]) if d.get("encoder_path") else None,
            stage=d.get("stage", "staging"),
            created_at=d.get("created_at", ""),
        )


class FileRegistry:
    """Local file-backed model registry with immutable versions and audit log."""

    def __init__(self, root: Path = Path("analytics/ml/registry")) -> None:
        self.root = root.resolve()
        self.models_dir = self.root / "models"
        self.audit_path = self.root / "audit.log"
        self.models_dir.mkdir(parents=True, exist_ok=True)
        if not self.audit_path.exists():
            self.audit_path.write_text("")

    # ---------------------- internal helpers

    def _model_dir(self, name: str, version: str) -> Path:
        return self.models_dir / name / version

    def _write_audit(self, record: dict[str, Any]) -> None:
        line = json.dumps(record, separators=(",", ":")) + "\n"
        with self.audit_path.open("a") as fh:
            fh.write(line)

    def _read_audit(self) -> list[dict[str, Any]]:
        lines = []
        if self.audit_path.exists():
            for line in self.audit_path.read_text().splitlines():
                if line.strip():
                    lines.append(json.loads(line))
        return lines

    def _read_index(self, name: str) -> dict[str, Any]:
        idx_path = self.models_dir / name / "index.json"
        if idx_path.exists():
            return json.loads(idx_path.read_text())
        return {}

    def _write_index(self, name: str, index: dict[str, Any]) -> None:
        idx_path = self.models_dir / name / "index.json"
        idx_path.parent.mkdir(parents=True, exist_ok=True)
        idx_path.write_text(json.dumps(index, indent=2))

    # ---------------------- public API

    def register(
        self,
        name: str,
        version: str,
        model_path: Path,
        metadata: dict[str, Any],
        metrics: dict[str, Any] | None = None,
        stage: str = "staging",
        encoder_path: Path | None = None,
    ) -> RegistryEntry:
        """Register a new immutable version. Raises RegistryError if version exists."""
        dest_dir = self._model_dir(name, version)
        if dest_dir.exists():
            raise RegistryError(f"Version {version} already exists for {name}")

        dest_dir.mkdir(parents=True, exist_ok=False)

        dest_model = dest_dir / model_path.name
        dest_meta = dest_dir / "metadata.json"
        dest_metrics = dest_dir / "metrics.json"

        shutil.copy2(str(model_path), str(dest_model))
        dest_meta.write_text(json.dumps(metadata, indent=2))
        dest_metrics.write_text(json.dumps(metrics or {}, indent=2))

        dest_enc: Path | None = None
        if encoder_path is not None and encoder_path.exists():
            dest_enc = dest_dir / encoder_path.name
            shutil.copy2(str(encoder_path), str(dest_enc))

        created_at = datetime.now(timezone.utc).isoformat()
        entry = RegistryEntry(
            name=name,
            version=version,
            model_path=dest_model,
            metadata_path=dest_meta,
            metrics_path=dest_metrics,
            encoder_path=dest_enc,
            stage=stage,
            created_at=created_at,
        )

        # Update index
        index = self._read_index(name)
        versions = index.get("versions", {})
        versions[version] = entry.to_dict()
        index["versions"] = versions
        if stage == "production":
            index["production"] = version
        self._write_index(name, index)

        self._write_audit({
            "timestamp": created_at,
            "action": "register",
            "name": name,
            "version": version,
            "stage": stage,
        })
        return entry

    def get_version(self, name: str, version: str) -> RegistryEntry:
        index = self._read_index(name)
        vmap = index.get("versions", {})
        if version not in vmap:
            raise RegistryError(f"Version {version} not found for {name}")
        return RegistryEntry.from_dict(vmap[version])

    def get_production(self, name: str) -> RegistryEntry | None:
        index = self._read_index(name)
        prod = index.get("production")
        if not prod:
            return None
        return self.get_version(name, prod)

    def get_staging(self, name: str) -> RegistryEntry | None:
        index = self._read_index(name)
        versions = index.get("versions", {})
        # Return the most recent non-production version
        prod = index.get("production")
        candidates = [v for v, d in versions.items() if v != prod]
        if not candidates:
            return None
        # Sort lexicographically; semver-like is good enough for tests
        latest = sorted(candidates)[-1]
        return self.get_version(name, latest)

    def promote(self, name: str, version: str, stage: str = "production") -> RegistryEntry:
        """Promote a version to a stage. Records audit."""
        entry = self.get_version(name, version)
        entry.stage = stage
        index = self._read_index(name)
        index["versions"][version] = entry.to_dict()
        if stage == "production":
            index["production"] = version
        self._write_index(name, index)

        self._write_audit({
            "timestamp": datetime.now(timezone.utc).isoformat(),
            "action": "promote",
            "name": name,
            "version": version,
            "stage": stage,
        })
        return entry

    def list_versions(self, name: str) -> list[str]:
        index = self._read_index(name)
        return list(index.get("versions", {}).keys())

    def audit_log(self) -> list[dict[str, Any]]:
        return self._read_audit()

    def bootstrap_from_artifacts(
        self,
        artifact_dir: Path = Path("analytics/ml/artifacts"),
    ) -> dict[str, RegistryEntry]:
        """Register the three existing artifacts as version 1 production."""
        mapping = {
            "fraud_classifier": "FraudClassifier",
            "demand_forecaster": "DemandForecaster",
            "zone_gnn": "ZoneGNN",
        }
        registered: dict[str, RegistryEntry] = {}
        for stem, model_name in mapping.items():
            name = model_name.lower().replace(" ", "_")
            # If already registered, skip
            if self.get_production(name) is not None:
                continue
            pt = artifact_dir / f"{stem}.pt"
            meta = artifact_dir / f"{stem}.json"
            enc = artifact_dir / f"{stem}_encoders.json"
            if not pt.exists() or not meta.exists():
                continue
            metadata = json.loads(meta.read_text())
            metrics = metadata.get("metrics", {})
            entry = self.register(
                name=name,
                version="1",
                model_path=pt,
                metadata=metadata,
                metrics=metrics,
                stage="production",
                encoder_path=enc if enc.exists() else None,
            )
            registered[name] = entry
        return registered


# ------------------------------------------------------------------ mlflow wrapper (optional)


class MlflowRegistry:
    """Thin lazy-import wrapper around MLflow tracking."""

    def __init__(self, tracking_uri: str | None = None) -> None:
        self.tracking_uri = tracking_uri or os.getenv("MLFLOW_TRACKING_URI", "")
        if not self.tracking_uri:
            raise MlflowUnavailable("MLFLOW_TRACKING_URI is not set.")
        self._mlflow: Any = None
        self._ensure_mlflow()

    def _ensure_mlflow(self) -> None:
        if self._mlflow is not None:
            return
        try:
            import mlflow as _ml
            self._mlflow = _ml
            self._mlflow.set_tracking_uri(self.tracking_uri)
        except Exception as exc:
            raise MlflowUnavailable(f"mlflow import failed: {exc}") from exc

    def register(
        self,
        name: str,
        version: str,
        model_path: Path,
        metadata: dict[str, Any],
        metrics: dict[str, Any] | None = None,
        stage: str = "staging",
    ) -> dict[str, Any]:
        self._ensure_mlflow()
        with self._mlflow.start_run():
            self._mlflow.log_params(metadata.get("hyperparams", {}))
            self._mlflow.log_metrics(metrics or {})
            self._mlflow.log_artifact(str(model_path), artifact_path="model")
            self._mlflow.set_tag("model_name", name)
            self._mlflow.set_tag("version", version)
            self._mlflow.set_tag("stage", stage)
        return {"name": name, "version": version, "stage": stage}


# ------------------------------------------------------------------ convenience


def get_registry(root: Path = Path("analytics/ml/registry")) -> FileRegistry:
    """Return the default file registry (bootstrapped)."""
    reg = FileRegistry(root)
    reg.bootstrap_from_artifacts()
    return reg
