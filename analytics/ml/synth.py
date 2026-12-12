"""Synthetic training-data generator v2 (Stage 2A).

Deterministic, seeded, shaped like real platform tables.
Every output row carries `is_synthetic: true`.

Schema mirrors db/migrations (0001-0051) + Go domain models:
  bookings, payment_intents, payouts, farm_in_records

Realistic dual-market patterns (NG NGN, PT EUR):
  - Lagos / Portuguese city zone graphs
  - Rush-hour demand curves
  - Weekend / seasonality
  - Airport trips
  - Corporate vs retail mix
  - Per-currency price distributions (minor units)
  - Fraud archetypes at configurable base rate
  - Driver earnings distributions
"""

from __future__ import annotations

import hashlib
import json
import os
import uuid
from collections import defaultdict
from dataclasses import dataclass, field
from datetime import date, datetime, timedelta, timezone
from pathlib import Path
from typing import Any

import numpy as np

# ------------------------------------------------------------------ config

NG_TENANT = "tenant_ng_lagos"
PT_TENANT = "tenant_pt_lisbon"

NG_ZONES = [
    {"name": "ikeja", "lat_min": 6.58, "lat_max": 6.62, "lng_min": 3.33, "lng_max": 3.37, "weight": 0.20},
    {"name": "victoria_island", "lat_min": 6.42, "lat_max": 6.45, "lng_min": 3.40, "lng_max": 3.44, "weight": 0.18},
    {"name": "lekki", "lat_min": 6.43, "lat_max": 6.47, "lng_min": 3.47, "lng_max": 3.52, "weight": 0.15},
    {"name": "yaba", "lat_min": 6.50, "lat_max": 6.53, "lng_min": 3.37, "lng_max": 3.40, "weight": 0.12},
    {"name": "apapa", "lat_min": 6.44, "lat_max": 6.46, "lng_min": 3.35, "lng_max": 3.38, "weight": 0.08},
    {"name": " mainland", "lat_min": 6.55, "lat_max": 6.65, "lng_min": 3.25, "lng_max": 3.35, "weight": 0.15},
    {"name": "epe", "lat_min": 6.58, "lat_max": 6.62, "lng_min": 3.95, "lng_max": 4.05, "weight": 0.05},
    {"name": "airport_murtala", "lat_min": 6.57, "lat_max": 6.59, "lng_min": 3.32, "lng_max": 3.34, "weight": 0.07},
]

PT_ZONES = [
    {"name": "baixa", "lat_min": 38.71, "lat_max": 38.72, "lng_min": -9.14, "lng_max": -9.13, "weight": 0.18},
    {"name": "alfama", "lat_min": 38.71, "lat_max": 38.72, "lng_min": -9.13, "lng_max": -9.12, "weight": 0.12},
    {"name": "belem", "lat_min": 38.69, "lat_max": 38.70, "lng_min": -9.22, "lng_max": -9.20, "weight": 0.10},
    {"name": "parque_nacoes", "lat_min": 38.76, "lat_max": 38.77, "lng_min": -9.10, "lng_max": -9.08, "weight": 0.12},
    {"name": "cascais", "lat_min": 38.69, "lat_max": 38.71, "lng_min": -9.42, "lng_max": -9.40, "weight": 0.10},
    {"name": "sintra", "lat_min": 38.79, "lat_max": 38.80, "lng_min": -9.39, "lng_max": -9.38, "weight": 0.08},
    {"name": "porto_centro", "lat_min": 41.14, "lat_max": 41.15, "lng_min": -8.61, "lng_max": -8.60, "weight": 0.15},
    {"name": "airport_lisbon", "lat_min": 38.77, "lat_max": 38.78, "lng_min": -9.13, "lng_max": -9.12, "weight": 0.08},
    {"name": "airport_porto", "lat_min": 41.23, "lat_max": 41.24, "lng_min": -8.68, "lng_max": -8.67, "weight": 0.07},
]

# Minor-unit price distributions (mean, std) per currency
PRICE_PARAMS = {
    "NGN": {"mean": 350000, "std": 180000, "min": 50000, "max": 5000000},   # ~₦3,500 avg trip
    "EUR": {"mean": 12500, "std": 6500, "min": 1500, "max": 250000},        # ~€125 avg trip
}

DRIVER_EARNINGS_PCT = {"mean": 0.72, "std": 0.06, "min": 0.55, "max": 0.85}

FRAUD_ARCHETYPES = ["velocity_abuse", "promo_farming", "gps_spoof_cluster", "card_testing_burst", "none"]

# ------------------------------------------------------------------ helpers


def _make_rng(seed: int) -> np.random.Generator:
    return np.random.default_rng(seed)


def _uuid_v4_from_seed(rng: np.random.Generator) -> str:
    """Deterministic UUID-like string from RNG state."""
    hex_bytes = rng.integers(0, 256, size=16, dtype=np.uint8)
    hex_bytes[6] = (hex_bytes[6] & 0x0F) | 0x40  # version 4
    hex_bytes[8] = (hex_bytes[8] & 0x3F) | 0x80  # variant 10
    parts = [
        hex_bytes[:4].tobytes().hex(),
        hex_bytes[4:6].tobytes().hex(),
        hex_bytes[6:8].tobytes().hex(),
        hex_bytes[8:10].tobytes().hex(),
        hex_bytes[10:16].tobytes().hex(),
    ]
    return "-".join(parts)


def _pick_zone(zones: list[dict], rng: np.random.Generator) -> dict:
    weights = [z["weight"] for z in zones]
    idx = rng.choice(len(zones), p=np.array(weights) / sum(weights))
    return zones[idx]


def _random_latlng(zone: dict, rng: np.random.Generator) -> tuple[float, float]:
    lat = rng.uniform(zone["lat_min"], zone["lat_max"])
    lng = rng.uniform(zone["lng_min"], zone["lng_max"])
    return round(lat, 6), round(lng, 6)


def _demand_factor(dt: datetime, rng: np.random.Generator) -> float:
    """Rush-hour + weekend + seasonality demand multiplier."""
    hour = dt.hour
    dow = dt.weekday()
    # Rush hours: 7-10, 17-20
    rush = 1.0
    if 7 <= hour <= 10 or 17 <= hour <= 20:
        rush = rng.uniform(1.3, 2.0)
    elif 0 <= hour <= 5:
        rush = rng.uniform(0.3, 0.6)
    else:
        rush = rng.uniform(0.8, 1.1)
    # Weekend lift (Fri evening - Sun)
    if dow >= 4:
        rush *= rng.uniform(1.1, 1.4)
    # Seasonality (Dec holidays, summer)
    month = dt.month
    if month in (12, 1):
        rush *= rng.uniform(1.1, 1.3)
    elif month in (6, 7, 8):
        rush *= rng.uniform(1.05, 1.2)
    return round(rush, 3)


def _price_minor(currency: str, demand: float, rng: np.random.Generator) -> int:
    p = PRICE_PARAMS[currency]
    base = rng.normal(p["mean"], p["std"])
    price = base * demand
    price = max(p["min"], min(p["max"], price))
    return int(price)


def _driver_earnings_minor(total_minor: int, rng: np.random.Generator) -> int:
    pct = rng.normal(DRIVER_EARNINGS_PCT["mean"], DRIVER_EARNINGS_PCT["std"])
    pct = max(DRIVER_EARNINGS_PCT["min"], min(DRIVER_EARNINGS_PCT["max"], pct))
    return int(total_minor * pct)


def _fraud_draw(base_rate: float, rng: np.random.Generator) -> tuple[int, str]:
    if rng.random() < base_rate:
        archetype = rng.choice([a for a in FRAUD_ARCHETYPES if a != "none"])
        return 1, archetype
    return 0, "none"


def _trip_type(zone: dict, rng: np.random.Generator) -> str:
    if "airport" in zone["name"]:
        return rng.choice(["airport_pickup", "airport_dropoff", "airport_roundtrip"],
                          p=[0.45, 0.45, 0.10])
    corp_prob = 0.25 if "porto" in zone["name"] or "lisbon" in zone["name"] else 0.15
    if rng.random() < corp_prob:
        return "corporate"
    return rng.choice(["retail", "retail", "retail", "retail", "vip", "event"],
                      p=[0.60, 0.15, 0.10, 0.05, 0.05, 0.05])


def _client_segment(trip_type: str, rng: np.random.Generator) -> str:
    if trip_type == "corporate":
        return "corporate"
    if trip_type == "vip":
        return "vip"
    if rng.random() < 0.08:
        return "vip"
    return "retail"


def _booking_state(trip_type: str, fraud: int, rng: np.random.Generator) -> str:
    if fraud and rng.random() < 0.6:
        return rng.choice(["CANCELLED", "NO_SHOW", "DISPUTED"])
    if trip_type in ("airport_pickup", "airport_dropoff") and rng.random() < 0.05:
        return "CANCELLED"
    return "CONFIRMED"


def _payment_state(booking_state: str, fraud: int, rng: np.random.Generator) -> str:
    if booking_state == "CANCELLED":
        return rng.choice(["REFUNDED", "FAILED"], p=[0.7, 0.3])
    if fraud and rng.random() < 0.5:
        return "FAILED"
    return rng.choice(["CAPTURED", "CAPTURED", "CAPTURED", "PAID"], p=[0.75, 0.15, 0.05, 0.05])


def _payout_state(booking_state: str, rng: np.random.Generator) -> str:
    if booking_state in ("CANCELLED", "NO_SHOW"):
        return rng.choice(["PENDING", "COMPENSATED"], p=[0.6, 0.4])
    return rng.choice(["SETTLED", "SETTLED", "SETTLED", "IN_FLIGHT", "PENDING"],
                      p=[0.50, 0.25, 0.15, 0.05, 0.05])


def _utc_now() -> datetime:
    return datetime.now(timezone.utc)


# ------------------------------------------------------------------ dataclass


@dataclass
class SynthConfig:
    n_bookings: int = 1000
    seed: int = 42
    fraud_base_rate: float = 0.02
    start_date: str = "2024-01-01"
    end_date: str = "2024-12-31"
    tenant_weights: dict[str, float] = field(default_factory=lambda: {NG_TENANT: 0.55, PT_TENANT: 0.45})


# ------------------------------------------------------------------ generator


def generate_bookings(cfg: SynthConfig | None = None) -> list[dict[str, Any]]:
    """Generate synthetic booking rows with deterministic seeding."""
    cfg = cfg or SynthConfig()
    rng = _make_rng(cfg.seed)
    start = datetime.fromisoformat(cfg.start_date).replace(tzinfo=timezone.utc)
    end = datetime.fromisoformat(cfg.end_date).replace(tzinfo=timezone.utc)
    span_days = max(1, (end - start).days)

    tenant_ids = list(cfg.tenant_weights.keys())
    tenant_probs = np.array(list(cfg.tenant_weights.values()))
    tenant_probs = tenant_probs / tenant_probs.sum()

    rows: list[dict[str, Any]] = []
    for i in range(cfg.n_bookings):
        tenant_id = rng.choice(tenant_ids, p=tenant_probs)
        currency = "NGN" if "ng" in tenant_id else "EUR"
        zones = NG_ZONES if "ng" in tenant_id else PT_ZONES

        offset_days = rng.integers(0, span_days)
        offset_hours = rng.integers(0, 24)
        offset_minutes = rng.integers(0, 60)
        created_at = start + timedelta(days=int(offset_days), hours=int(offset_hours), minutes=int(offset_minutes))

        zone = _pick_zone(zones, rng)
        lat, lng = _random_latlng(zone, rng)
        demand = _demand_factor(created_at, rng)
        total_minor = _price_minor(currency, demand, rng)
        trip_type = _trip_type(zone, rng)
        client_segment = _client_segment(trip_type, rng)
        fraud_label, fraud_archetype = _fraud_draw(cfg.fraud_base_rate, rng)
        state = _booking_state(trip_type, fraud_label, rng)
        driver_earnings = _driver_earnings_minor(total_minor, rng)

        row = {
            "id": _uuid_v4_from_seed(rng),
            "tenant_id": tenant_id,
            "request_id": _uuid_v4_from_seed(rng),
            "quote_id": _uuid_v4_from_seed(rng),
            "state": state,
            "source_kind": rng.choice(["direct", "partner", "referral"], p=[0.70, 0.25, 0.05]),
            "source_partner_id": "" if rng.random() > 0.25 else _uuid_v4_from_seed(rng),
            "created_at": created_at.isoformat(),
            # ML features
            "hour_of_day": created_at.hour,
            "day_of_week": created_at.weekday(),
            "month": created_at.month,
            "is_weekend": created_at.weekday() >= 5,
            "zone": zone["name"],
            "pickup_lat": lat,
            "pickup_lng": lng,
            "trip_type": trip_type,
            "client_segment": client_segment,
            "currency": currency,
            "total_minor": total_minor,
            "demand_surge": demand,
            "driver_earnings_minor": driver_earnings,
            "fraud_label": fraud_label,
            "fraud_archetype": fraud_archetype,
            "is_synthetic": True,
        }
        rows.append(row)
    return rows


def generate_payment_intents(
    bookings: list[dict[str, Any]], cfg: SynthConfig | None = None
) -> list[dict[str, Any]]:
    """Generate synthetic payment_intent rows linked to bookings."""
    cfg = cfg or SynthConfig()
    rng = _make_rng(cfg.seed + 1)
    rows: list[dict[str, Any]] = []
    for b in bookings:
        created_at = datetime.fromisoformat(b["created_at"])
        # Payments usually happen within 30 min of booking
        pay_offset = rng.integers(0, 1800)
        pay_at = created_at + timedelta(seconds=int(pay_offset))
        state = _payment_state(b["state"], b["fraud_label"], rng)
        amount = b["total_minor"]
        reward = 0
        if state in ("CAPTURED", "PAID") and rng.random() < 0.05:
            reward = int(amount * rng.uniform(0.05, 0.20))
            reward = min(reward, amount)

        psp = rng.choice(["stripe", "paystack"], p=[0.4, 0.6]) if b["currency"] == "NGN" else "stripe"

        row = {
            "id": _uuid_v4_from_seed(rng),
            "tenant_id": b["tenant_id"],
            "booking_id": b["id"],
            "quote_id": b["quote_id"],
            "mode": rng.choice(["FULL", "DEPOSIT_BALANCE", "PREAUTH_CAPTURE"], p=[0.80, 0.15, 0.05]),
            "amount_minor": amount,
            "currency": b["currency"],
            "psp": psp,
            "psp_ref": f"{psp}_{_uuid_v4_from_seed(rng)[:8]}" if state != "CREATED" else "",
            "hosted_url": f"https://pay.concierge.engine/p/{_uuid_v4_from_seed(rng)}" if state != "CREATED" else "",
            "state": state,
            "reward_applied_minor": reward,
            "idempotency_key": f"pi_{_uuid_v4_from_seed(rng)}",
            "created_at": pay_at.isoformat(),
            "fraud_label": b["fraud_label"],
            "fraud_archetype": b["fraud_archetype"],
            "is_synthetic": True,
        }
        rows.append(row)
    return rows


def generate_payouts(
    bookings: list[dict[str, Any]], cfg: SynthConfig | None = None
) -> list[dict[str, Any]]:
    """Generate synthetic payout rows for partner bookings."""
    cfg = cfg or SynthConfig()
    rng = _make_rng(cfg.seed + 2)
    rows: list[dict[str, Any]] = []
    for b in bookings:
        if not b.get("source_partner_id"):
            continue
        created_at = datetime.fromisoformat(b["created_at"])
        # Payouts lag booking by 1-7 days
        lag = rng.integers(86400, 604800)
        payout_at = created_at + timedelta(seconds=int(lag))
        state = _payout_state(b["state"], rng)
        amount = int(b["driver_earnings_minor"] * rng.uniform(0.90, 0.98))
        rail = rng.choice(["MANUAL", "MOJALOOP"], p=[0.6, 0.4]) if b["currency"] == "NGN" else "MANUAL"
        fx_rate = 0.0
        receive = amount
        fees = 0
        if rail == "MOJALOOP" and b["currency"] == "NGN":
            fx_rate = round(rng.uniform(0.95, 1.0), 4)
            fees = int(amount * rng.uniform(0.01, 0.03))
            receive = amount - fees

        row = {
            "id": _uuid_v4_from_seed(rng),
            "tenant_id": b["tenant_id"],
            "partner_id": b["source_partner_id"],
            "booking_id": b["id"],
            "amount_minor": amount,
            "currency": b["currency"],
            "rail": rail,
            "state": state,
            "quote_id": f"fx_{_uuid_v4_from_seed(rng)[:12]}" if rail == "MOJALOOP" else "",
            "transfer_id": f"tr_{_uuid_v4_from_seed(rng)[:12]}" if state in ("IN_FLIGHT", "SETTLED") else "",
            "fx_rate": fx_rate,
            "receive_minor": receive,
            "fees_minor": fees,
            "idempotency_key": f"po_{_uuid_v4_from_seed(rng)}",
            "created_at": payout_at.isoformat(),
            "updated_at": payout_at.isoformat(),
            "is_synthetic": True,
        }
        rows.append(row)
    return rows


def generate_farm_in_records(
    bookings: list[dict[str, Any]], cfg: SynthConfig | None = None
) -> list[dict[str, Any]]:
    """Generate synthetic farm-in records for partner-fulfilled transport."""
    cfg = cfg or SynthConfig()
    rng = _make_rng(cfg.seed + 3)
    rows: list[dict[str, Any]] = []
    for b in bookings:
        if b.get("trip_type") not in ("corporate", "retail", "airport_pickup", "airport_dropoff"):
            continue
        if rng.random() > 0.15:  # only 15% of eligible bookings are farmed in
            continue
        created_at = datetime.fromisoformat(b["created_at"])
        farm_at = created_at + timedelta(minutes=int(rng.integers(5, 120)))
        amount = int(b["total_minor"] * rng.uniform(0.70, 0.88))

        row = {
            "id": f"fi_{_uuid_v4_from_seed(rng)[:16]}",
            "tenant_id": b["tenant_id"],
            "request_id": b["request_id"],
            "item_id": _uuid_v4_from_seed(rng),
            "quote_id": f"fq_{_uuid_v4_from_seed(rng)[:12]}",
            "booking_id": b["id"],
            "amount_minor": amount,
            "currency": b["currency"],
            "created_at": farm_at.isoformat(),
            "is_synthetic": True,
        }
        rows.append(row)
    return rows


# ------------------------------------------------------------------ landing


def _partition_path(root: Path, entity: str, tenant_id: str, dt: datetime) -> Path:
    day = dt.astimezone(timezone.utc).strftime("%Y-%m-%d")
    return root / "ml_extract" / "synth" / entity / f"dt={day}" / f"tenant={tenant_id}"


def land_synth(
    root: Path,
    bookings: list[dict[str, Any]] | None = None,
    payments: list[dict[str, Any]] | None = None,
    payouts: list[dict[str, Any]] | None = None,
    farm_ins: list[dict[str, Any]] | None = None,
    fmt: str = "parquet",
) -> dict[str, list[Path]]:
    """Land synthetic data into the lakehouse bronze zone under ml_extract/synth.

    Returns {entity: [landed_file_paths]}.
    """
    import pandas as pd

    if fmt not in ("parquet", "jsonl"):
        raise ValueError(f"fmt must be parquet or jsonl, got {fmt}")

    landed: dict[str, list[Path]] = defaultdict(list)

    def _land(entity: str, rows: list[dict[str, Any]] | None) -> None:
        if not rows:
            return
        df = pd.DataFrame(rows)
        for tenant_id in df["tenant_id"].unique():
            sub = df[df["tenant_id"] == tenant_id]
            # Use the earliest created_at for partition
            ts = datetime.fromisoformat(str(sub["created_at"].iloc[0]))
            part = _partition_path(root, entity, tenant_id, ts)
            part.mkdir(parents=True, exist_ok=True)
            ts_ms = int(datetime.now(timezone.utc).timestamp() * 1000)
            if fmt == "parquet":
                path = part / f"{entity}-{ts_ms}.parquet"
                sub.to_parquet(path, index=False, engine="pyarrow")
            else:
                path = part / f"{entity}-{ts_ms}.jsonl"
                with path.open("w") as fh:
                    for r in sub.to_dict("records"):
                        fh.write(json.dumps(r, default=str, separators=(",", ":")) + "\n")
            landed[entity].append(path)

    _land("bookings", bookings)
    _land("payment_intents", payments)
    _land("payouts", payouts)
    _land("farm_in_records", farm_ins)
    return dict(landed)


def run_synth(
    root: Path,
    cfg: SynthConfig | None = None,
    fmt: str = "parquet",
) -> dict[str, list[Path]]:
    """End-to-end synthetic generation + landing."""
    cfg = cfg or SynthConfig()
    bookings = generate_bookings(cfg)
    payments = generate_payment_intents(bookings, cfg)
    payouts = generate_payouts(bookings, cfg)
    farm_ins = generate_farm_in_records(bookings, cfg)
    return land_synth(root, bookings, payments, payouts, farm_ins, fmt=fmt)
