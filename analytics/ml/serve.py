"""Scoring service glue (Stage 2C).

Small WSGI handler exposing:
  /ml/score/{fraud,demand,gnn}

Reads production artifacts via registry, CPU inference through infer.py,
champion/challenger routing via ab.py, provenance in every response.
Honest 503 when registry empty.
"""

from __future__ import annotations

import json
import shutil
import tempfile
import urllib.parse
from pathlib import Path
from typing import Any

import numpy as np
import pandas as pd

from analytics.ml.ab import ABRouter
from analytics.ml.registry import FileRegistry, get_registry

# Lazy torch
_torch: Any = None
try:
    import torch as _t
    _torch = _t
except Exception:
    pass


# ------------------------------------------------------------------ helpers


def _json_response(status: str, body: dict[str, Any]) -> tuple[str, list[tuple[str, str]], bytes]:
    code = {"ok": "200 OK", "bad_request": "400 Bad Request", "not_found": "404 Not Found",
            "service_unavailable": "503 Service Unavailable"}[status]
    headers = [("Content-Type", "application/json")]
    data = json.dumps(body).encode("utf-8")
    return code, headers, data


def _records_to_df(records: list[dict[str, Any]]) -> pd.DataFrame:
    return pd.DataFrame(records)


# ------------------------------------------------------------------ WSGI app


class MLScoringHandler:
    """WSGI handler for ML scoring endpoints."""

    def __init__(
        self,
        registry: FileRegistry | None = None,
        ab_router: ABRouter | None = None,
    ) -> None:
        self.registry = registry or get_registry()
        self.ab_router = ab_router or ABRouter(self.registry)

    def __call__(self, environ: dict[str, Any], start_response: Any) -> list[bytes]:
        method = environ.get("REQUEST_METHOD", "GET")
        path = environ.get("PATH_INFO", "")

        if method != "POST":
            code, headers, body = _json_response("bad_request", {"error": "POST required"})
            start_response(code, headers)
            return [body]

        # Path: /ml/score/<model_type>
        parts = [p for p in path.split("/") if p]
        if len(parts) != 3 or parts[0] != "ml" or parts[1] != "score":
            code, headers, body = _json_response("not_found", {"error": "Unknown endpoint"})
            start_response(code, headers)
            return [body]

        model_type = parts[2]
        if model_type not in ("fraud", "demand", "gnn"):
            code, headers, body = _json_response("not_found", {"error": f"Unknown model type: {model_type}"})
            start_response(code, headers)
            return [body]

        # Read body
        try:
            length = int(environ.get("CONTENT_LENGTH", 0))
            raw = environ["wsgi.input"].read(length).decode("utf-8")
            payload = json.loads(raw)
        except Exception as exc:
            code, headers, body = _json_response("bad_request", {"error": f"Invalid JSON: {exc}"})
            start_response(code, headers)
            return [body]

        records = payload.get("records", [])
        if not records:
            code, headers, body = _json_response("bad_request", {"error": "No records provided"})
            start_response(code, headers)
            return [body]

        tenant_id = payload.get("tenant_id", "")
        entity_id = payload.get("entity_id", "")
        shadow = payload.get("shadow", False)

        result = self._score(model_type, records, tenant_id, entity_id, shadow)
        status = "ok" if "predictions" in result else "service_unavailable"
        code, headers, body = _json_response(status, result)
        start_response(code, headers)
        return [body]

    def _score(
        self,
        model_type: str,
        records: list[dict[str, Any]],
        tenant_id: str,
        entity_id: str,
        shadow: bool,
    ) -> dict[str, Any]:
        registry_name = self._registry_name(model_type)
        prod = self.registry.get_production(registry_name)
        if prod is None:
            return {"error": "No production model available", "model_type": model_type}

        routing = self.ab_router.route(tenant_id, entity_id, registry_name, shadow=shadow)
        version = routing["decision_version"]
        entry = self.registry.get_version(registry_name, version)

        df = _records_to_df(records)

        # Prepare a temporary artifact dir with infer.py naming convention
        stem = {"fraud": "fraud_classifier", "demand": "demand_forecaster", "gnn": "zone_gnn"}[model_type]
        with tempfile.TemporaryDirectory() as tmp:
            artifact_dir = Path(tmp)
            shutil.copy2(str(entry.model_path), str(artifact_dir / f"{stem}.pt"))
            shutil.copy2(str(entry.metadata_path), str(artifact_dir / f"{stem}.json"))
            enc_src = entry.encoder_path or (entry.model_path.parent / f"{stem}_encoders.json")
            if enc_src is not None and enc_src.exists():
                shutil.copy2(str(enc_src), str(artifact_dir / f"{stem}_encoders.json"))

            from analytics.ml.infer import predict_fraud, predict_demand, predict_gnn
            if model_type == "fraud":
                preds = predict_fraud(df, artifact_dir=artifact_dir)
            elif model_type == "demand":
                preds = predict_demand(df, artifact_dir=artifact_dir)
            else:
                preds = predict_gnn(df, artifact_dir=artifact_dir)

        metadata = json.loads(entry.metadata_path.read_text()) if entry.metadata_path.exists() else {}
        provenance = metadata.get("data_provenance", "unknown")

        response: dict[str, Any] = {
            "predictions": preds.tolist(),
            "model_version": version,
            "data_provenance": provenance,
            "shadow": routing.get("shadow", False),
        }

        if routing.get("shadow") and routing.get("shadow_version"):
            shadow_entry = self.registry.get_version(registry_name, routing["shadow_version"])
            with tempfile.TemporaryDirectory() as tmp:
                shadow_dir = Path(tmp)
                shutil.copy2(str(shadow_entry.model_path), str(shadow_dir / f"{stem}.pt"))
                shutil.copy2(str(shadow_entry.metadata_path), str(shadow_dir / f"{stem}.json"))
                enc_src = shadow_entry.encoder_path or (shadow_entry.model_path.parent / f"{stem}_encoders.json")
                if enc_src is not None and enc_src.exists():
                    shutil.copy2(str(enc_src), str(shadow_dir / f"{stem}_encoders.json"))
                from analytics.ml.infer import predict_fraud, predict_demand, predict_gnn
                if model_type == "fraud":
                    shadow_preds = predict_fraud(df, artifact_dir=shadow_dir)
                elif model_type == "demand":
                    shadow_preds = predict_demand(df, artifact_dir=shadow_dir)
                else:
                    shadow_preds = predict_gnn(df, artifact_dir=shadow_dir)
            response["shadow_scores"] = shadow_preds.tolist()
            response["shadow_version"] = routing["shadow_version"]

        return response

    def _registry_name(self, model_type: str) -> str:
        mapping = {
            "fraud": "fraudclassifier",
            "demand": "demandforecaster",
            "gnn": "zonegnn",
        }
        return mapping.get(model_type, model_type)


# Convenience WSGI app instance
app = MLScoringHandler()
