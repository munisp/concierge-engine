"""PyTorch CPU-first models (Stage 2B).

Three models:
  - FraudClassifier: MLP → fraud probability (binary)
  - DemandForecaster: per-zone per-hour demand regression
  - ZoneGNN: pure-torch message-passing GNN (no torch_geometric)

All models degrade honestly when torch is absent (lazy import, TorchUnavailable).
Parameter counts are < 500 k for CPU-fast inference.
"""

from __future__ import annotations

import json
import math
import time
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

import numpy as np

# Lazy torch import — don't fail module load if absent
torch: Any = None
nn: Any = None
F: Any = None

try:
    import torch as _torch
    import torch.nn as _nn
    import torch.nn.functional as _F

    torch = _torch
    nn = _nn
    F = _F
except Exception:  # noqa: BLE001
    pass


class TorchUnavailable(Exception):
    """Raised when a torch-dependent function is called but torch is not installed."""


# ------------------------------------------------------------------ helpers


def _ensure_torch() -> None:
    if torch is None:
        raise TorchUnavailable(
            "PyTorch is not installed. Install it to use model training/inference."
        )


def _count_params(module) -> int:
    return sum(p.numel() for p in module.parameters() if p.requires_grad)


# ------------------------------------------------------------------ shared


@dataclass
class ModelMetadata:
    """Serializable metadata accompanying every saved artifact."""

    model_name: str
    version: str
    trained_at: str
    data_provenance: str          # "synthetic" or "real" or "mixed"
    is_synthetic: bool
    metrics: dict[str, float] = field(default_factory=dict)
    hyperparams: dict[str, Any] = field(default_factory=dict)
    param_count: int = 0
    feature_info: dict[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        return {
            "model_name": self.model_name,
            "version": self.version,
            "trained_at": self.trained_at,
            "data_provenance": self.data_provenance,
            "is_synthetic": self.is_synthetic,
            "metrics": self.metrics,
            "hyperparams": self.hyperparams,
            "param_count": self.param_count,
            "feature_info": self.feature_info,
        }

    @classmethod
    def from_dict(cls, d: dict[str, Any]) -> "ModelMetadata":
        return cls(
            model_name=d.get("model_name", ""),
            version=d.get("version", ""),
            trained_at=d.get("trained_at", ""),
            data_provenance=d.get("data_provenance", ""),
            is_synthetic=d.get("is_synthetic", False),
            metrics=d.get("metrics", {}),
            hyperparams=d.get("hyperparams", {}),
            param_count=d.get("param_count", 0),
            feature_info=d.get("feature_info", {}),
        )

    def to_json(self) -> str:
        return json.dumps(self.to_dict(), indent=2)

    @classmethod
    def from_json(cls, s: str) -> "ModelMetadata":
        return cls.from_dict(json.loads(s))


def save_artifact(
    model: "BaseModel",
    path: Path,
    metadata: ModelMetadata,
) -> None:
    """Save .pt weights + .json metadata side-by-side."""
    _ensure_torch()
    path.parent.mkdir(parents=True, exist_ok=True)
    torch.save(model.state_dict(), path)
    meta_path = path.with_suffix(".json")
    meta_path.write_text(metadata.to_json())


def load_artifact(
    model: "BaseModel",
    path: Path,
) -> ModelMetadata:
    """Load weights into model and return metadata."""
    _ensure_torch()
    if not path.exists():
        raise FileNotFoundError(f"Model artifact not found: {path}")
    state = torch.load(path, map_location="cpu", weights_only=True)
    model.load_state_dict(state)
    meta_path = path.with_suffix(".json")
    if not meta_path.exists():
        raise FileNotFoundError(f"Metadata not found: {meta_path}")
    return ModelMetadata.from_json(meta_path.read_text())


# ------------------------------------------------------------------ base


class BaseModel:
    """Mixin providing metadata-aware save/load."""

    def save(self, path: Path, metadata: ModelMetadata) -> None:
        save_artifact(self, path, metadata)  # type: ignore[arg-type]

    def load(self, path: Path) -> ModelMetadata:
        return load_artifact(self, path)  # type: ignore[arg-type]


# ------------------------------------------------------------------ 1) FraudClassifier


class FraudClassifier(nn.Module, BaseModel):
    """Binary fraud classifier — MLP over booking/payment features.

    Input: concatenated numeric + embedded categorical features.
    Output: single logit (apply sigmoid for probability).
    """

    def __init__(
        self,
        num_numeric: int = 8,
        cat_vocab_sizes: dict[str, int] | None = None,
        embed_dim: int = 8,
        hidden_dims: list[int] | None = None,
        dropout: float = 0.2,
    ) -> None:
        _ensure_torch()
        super().__init__()
        self.num_numeric = num_numeric
        self.cat_vocab_sizes = cat_vocab_sizes or {}
        self.embed_dim = embed_dim
        self.hidden_dims = hidden_dims or [128, 64, 32]
        self.dropout_p = dropout

        # Embedding layers
        self.embeddings = nn.ModuleDict({
            name: nn.Embedding(vocab_size, embed_dim, padding_idx=0)
            for name, vocab_size in self.cat_vocab_sizes.items()
        })

        in_dim = num_numeric + len(self.cat_vocab_sizes) * embed_dim
        layers: list[nn.Module] = []
        for h_dim in self.hidden_dims:
            layers.append(nn.Linear(in_dim, h_dim))
            layers.append(nn.ReLU())
            layers.append(nn.Dropout(dropout))
            in_dim = h_dim
        layers.append(nn.Linear(in_dim, 1))
        self.mlp = nn.Sequential(*layers)
        self._init_weights()

    def _init_weights(self) -> None:
        for m in self.modules():
            if isinstance(m, nn.Linear):
                nn.init.xavier_uniform_(m.weight)
                if m.bias is not None:
                    nn.init.zeros_(m.bias)
            elif isinstance(m, nn.Embedding):
                nn.init.normal_(m.weight, std=0.01)
                if m.padding_idx is not None:
                    with torch.no_grad():
                        m.weight[m.padding_idx].zero_()

    def forward(self, numeric: torch.Tensor, categorical: dict[str, torch.Tensor]) -> torch.Tensor:
        """
        numeric: (B, num_numeric)
        categorical: dict of (B,) int tensors
        Returns: (B, 1) logits
        """
        embeds = []
        for name, emb_layer in self.embeddings.items():
            idx = categorical.get(name)
            if idx is None:
                idx = torch.zeros(numeric.size(0), dtype=torch.long, device=numeric.device)
            embeds.append(emb_layer(idx))
        if embeds:
            cat_vec = torch.cat(embeds, dim=-1)
            x = torch.cat([numeric, cat_vec], dim=-1)
        else:
            x = numeric
        return self.mlp(x)

    def predict_proba(self, numeric: torch.Tensor, categorical: dict[str, torch.Tensor]) -> torch.Tensor:
        """Return (B,) fraud probabilities."""
        with torch.no_grad():
            logits = self.forward(numeric, categorical)
            return torch.sigmoid(logits).squeeze(-1)


# ------------------------------------------------------------------ 2) DemandForecaster


class DemandForecaster(nn.Module, BaseModel):
    """Per-zone per-hour demand regression (next-hour bookings per zone).

    Small MLP with zone/hour embeddings.
    Input: zone_id, hour, day_of_week, month + numeric context.
    Output: (B,) predicted bookings count (continuous, can be fractional).
    """

    def __init__(
        self,
        num_zones: int = 17,
        embed_dim: int = 12,
        num_numeric: int = 4,
        hidden_dims: list[int] | None = None,
        dropout: float = 0.15,
    ) -> None:
        _ensure_torch()
        super().__init__()
        self.num_zones = num_zones
        self.embed_dim = embed_dim
        self.num_numeric = num_numeric
        self.hidden_dims = hidden_dims or [64, 32]
        self.dropout_p = dropout

        self.zone_emb = nn.Embedding(num_zones, embed_dim)
        self.hour_emb = nn.Embedding(24, embed_dim)
        self.dow_emb = nn.Embedding(7, embed_dim)
        self.month_emb = nn.Embedding(12, embed_dim)

        in_dim = num_numeric + embed_dim * 4
        layers: list[nn.Module] = []
        for h_dim in self.hidden_dims:
            layers.append(nn.Linear(in_dim, h_dim))
            layers.append(nn.ReLU())
            layers.append(nn.Dropout(dropout))
            in_dim = h_dim
        layers.append(nn.Linear(in_dim, 1))
        self.mlp = nn.Sequential(*layers)
        self._init_weights()

    def _init_weights(self) -> None:
        for m in self.modules():
            if isinstance(m, nn.Linear):
                nn.init.xavier_uniform_(m.weight)
                if m.bias is not None:
                    nn.init.zeros_(m.bias)
            elif isinstance(m, nn.Embedding):
                nn.init.normal_(m.weight, std=0.01)

    def forward(
        self,
        zone_id: torch.Tensor,
        hour: torch.Tensor,
        day_of_week: torch.Tensor,
        month: torch.Tensor,
        numeric: torch.Tensor,
    ) -> torch.Tensor:
        """
        All inputs: (B,)
        numeric: (B, num_numeric)
        Returns: (B, 1)
        """
        z = self.zone_emb(zone_id)
        h = self.hour_emb(hour)
        d = self.dow_emb(day_of_week)
        m = self.month_emb(month - 1)  # month is 1-12
        x = torch.cat([numeric, z, h, d, m], dim=-1)
        return self.mlp(x)

    def predict(self, zone_id, hour, day_of_week, month, numeric) -> torch.Tensor:
        with torch.no_grad():
            return self.forward(zone_id, hour, day_of_week, month, numeric).squeeze(-1)


# ------------------------------------------------------------------ 3) ZoneGNN


class GraphConv(nn.Module):
    """Pure-PyTorch graph convolution with symmetric adjacency normalization.

    Implements:  H' = D^{-1/2} A D^{-1/2} X W
    where A includes self-loops (A_hat = A + I).
    """

    def __init__(self, in_dim: int, out_dim: int, bias: bool = True) -> None:
        _ensure_torch()
        super().__init__()
        self.linear = nn.Linear(in_dim, out_dim, bias=bias)

    def forward(
        self,
        x: torch.Tensor,
        adj_norm: torch.Tensor,
    ) -> torch.Tensor:
        """
        x: (N, in_dim)   — node features
        adj_norm: (N, N) — pre-computed normalized adjacency (includes self-loops)
        Returns: (N, out_dim)
        """
        # Message passing: aggregate neighbor features
        h = self.linear(x)                 # (N, out_dim)
        out = torch.matmul(adj_norm, h)    # (N, out_dim)
        return out


class ZoneGNN(nn.Module, BaseModel):
    """Message-passing GNN over zone adjacency graph.

    Node features: zone stats + hour embedding.
    Output: per-zone demand/risk refinement logits.
    """

    def __init__(
        self,
        num_zones: int = 17,
        node_feat_dim: int = 8,
        hidden_dim: int = 32,
        out_dim: int = 1,
        num_layers: int = 2,
        dropout: float = 0.15,
    ) -> None:
        _ensure_torch()
        super().__init__()
        self.num_zones = num_zones
        self.node_feat_dim = node_feat_dim
        self.hidden_dim = hidden_dim
        self.out_dim = out_dim
        self.num_layers = num_layers
        self.dropout_p = dropout

        self.hour_emb = nn.Embedding(24, 4)
        self.zone_id_emb = nn.Embedding(num_zones, 4)

        # Input projection: hour_emb(4) + zone_id_emb(4) + node_feat(8) = 16
        in_proj_dim = 4 + 4 + node_feat_dim
        self.input_proj = nn.Linear(in_proj_dim, hidden_dim)

        self.convs = nn.ModuleList([
            GraphConv(hidden_dim, hidden_dim) for _ in range(num_layers)
        ])
        self.bns = nn.ModuleList([
            nn.BatchNorm1d(hidden_dim) for _ in range(num_layers)
        ])
        self.dropout = nn.Dropout(dropout)
        self.readout = nn.Linear(hidden_dim, out_dim)
        self._init_weights()

    def _init_weights(self) -> None:
        for m in self.modules():
            if isinstance(m, nn.Linear):
                nn.init.xavier_uniform_(m.weight)
                if m.bias is not None:
                    nn.init.zeros_(m.bias)
            elif isinstance(m, nn.Embedding):
                nn.init.normal_(m.weight, std=0.01)

    def forward(
        self,
        node_features: torch.Tensor,
        zone_ids: torch.Tensor,
        hour: torch.Tensor,
        adj_norm: torch.Tensor,
    ) -> torch.Tensor:
        """
        node_features: (N, node_feat_dim)
        zone_ids: (N,) int
        hour: (N,) int 0-23
        adj_norm: (N, N) pre-normalized adjacency with self-loops
        Returns: (N, out_dim)
        """
        h_emb = self.hour_emb(hour)
        z_emb = self.zone_id_emb(zone_ids)
        x = torch.cat([h_emb, z_emb, node_features], dim=-1)
        h = F.relu(self.input_proj(x))

        for conv, bn in zip(self.convs, self.bns):
            h = conv(h, adj_norm)
            h = bn(h)
            h = F.relu(h)
            h = self.dropout(h)

        return self.readout(h)

    def predict(self, node_features, zone_ids, hour, adj_norm) -> torch.Tensor:
        with torch.no_grad():
            return self.forward(node_features, zone_ids, hour, adj_norm).squeeze(-1)


# ------------------------------------------------------------------ adjacency utilities


def build_zone_adjacency(num_zones: int, edge_index: list[tuple[int, int]] | None = None) -> torch.Tensor:
    """Build symmetric normalized adjacency with self-loops.

    Returns (num_zones, num_zones) FloatTensor on CPU.
    """
    _ensure_torch()
    adj = torch.eye(num_zones, dtype=torch.float32)
    if edge_index:
        for i, j in edge_index:
            if 0 <= i < num_zones and 0 <= j < num_zones:
                adj[i, j] = 1.0
                adj[j, i] = 1.0
    # Symmetric normalization: D^{-1/2} A D^{-1/2}
    deg = adj.sum(dim=1)
    deg_inv_sqrt = torch.pow(deg, -0.5)
    deg_inv_sqrt[torch.isinf(deg_inv_sqrt)] = 0.0
    norm = deg_inv_sqrt.unsqueeze(1) * adj * deg_inv_sqrt.unsqueeze(0)
    return norm


# Concierge zone graph (NG + PT)
# Build a simple connectivity: connect zones within same city/market
CONCIERGE_ZONE_EDGES = [
    # NG Lagos
    (0, 1), (0, 2), (0, 3), (0, 4), (0, 5), (0, 7),   # ikeja hub
    (1, 2), (1, 3),                                     # victoria_island
    (2, 3), (2, 7),                                     # lekki
    (3, 5), (4, 5),                                     # yaba, apapa
    (5, 6), (5, 7),                                     # mainland
    # PT Lisbon area
    (8, 9), (8, 10), (8, 11), (8, 15),                 # baixa
    (9, 10), (9, 11),                                   # alfama
    (10, 11),                                           # belem
    (11, 15),                                           # parque_nacoes
    # PT Porto + Cascais/Sintra
    (12, 13), (14, 15), (14, 16),                       # cascais, sintra, airport connections
]


def concierge_zone_adjacency(num_zones: int = 17) -> torch.Tensor:
    """Pre-built zone adjacency for the Concierge zone graph."""
    return build_zone_adjacency(num_zones, CONCIERGE_ZONE_EDGES)
