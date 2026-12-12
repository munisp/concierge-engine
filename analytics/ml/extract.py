"""Production-DB → training extract (Stage 2A).

SQL snapshots from Postgres → parquet/JSONL landing into the lakehouse
bronze zone under `ml_extract/real/` partitions.

Idempotent (watermark-based incremental), tenancy preserved,
provenance `is_synthetic: false` for real extracts.

Same schema as synth output so training can consume either.

Psycopg2 is lazy/optional: if the driver is absent, ExtractorUnavailable
is raised honestly.
"""

from __future__ import annotations

import json
import os
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

# Lazy psycopg2 — don't fail import if absent
_psycopg2: Any = None

try:
    import psycopg2
    from psycopg2.extras import RealDictCursor

    _psycopg2 = psycopg2
except Exception:  # noqa: BLE001
    pass


class ExtractorUnavailable(Exception):
    """Raised when the DB driver is missing or credentials are unavailable."""


# ------------------------------------------------------------------ SQL

_BOOKINGS_SQL = """
SELECT
    b.id,
    b.tenant_id::text AS tenant_id,
    b.request_id::text AS request_id,
    b.quote_id::text AS quote_id,
    b.state,
    COALESCE(b.source_kind, 'direct') AS source_kind,
    b.source_partner_id::text AS source_partner_id,
    b.created_at::text AS created_at,
    EXTRACT(HOUR FROM b.created_at)::int AS hour_of_day,
    EXTRACT(DOW FROM b.created_at)::int AS day_of_week,
    EXTRACT(MONTH FROM b.created_at)::int AS month,
    (EXTRACT(DOW FROM b.created_at) >= 5) AS is_weekend,
    COALESCE(si.pickup_address, '') AS zone,
    COALESCE(si.pickup_lat, 0.0) AS pickup_lat,
    COALESCE(si.pickup_lng, 0.0) AS pickup_lng,
    COALESCE(si.vertical, 'transport') AS trip_type,
    CASE
        WHEN c.vip_flags && ARRAY['vip','executive'] THEN 'vip'
        WHEN ca.id IS NOT NULL THEN 'corporate'
        ELSE 'retail'
    END AS client_segment,
    q.currency,
    q.total_minor,
    1.0::double precision AS demand_surge,
    0::bigint AS driver_earnings_minor,
    0::int AS fraud_label,
    'none'::text AS fraud_archetype,
    false AS is_synthetic
FROM bookings b
JOIN service_requests sr ON sr.id = b.request_id AND sr.tenant_id = b.tenant_id
JOIN quotes q ON q.id = b.quote_id AND q.tenant_id = b.tenant_id
LEFT JOIN service_items si ON si.request_id = sr.id AND si.tenant_id = sr.tenant_id
LEFT JOIN clients c ON c.id = sr.client_id AND c.tenant_id = sr.tenant_id
LEFT JOIN corporate_accounts ca ON ca.tenant_id = b.tenant_id
WHERE b.created_at > %s
ORDER BY b.created_at
"""

_PAYMENT_INTENTS_SQL = """
SELECT
    pi.id,
    pi.tenant_id::text AS tenant_id,
    pi.booking_id::text AS booking_id,
    pi.quote_id::text AS quote_id,
    pi.mode,
    pi.amount_minor,
    pi.currency,
    pi.psp,
    COALESCE(pi.psp_ref, '') AS psp_ref,
    COALESCE(pi.hosted_url, '') AS hosted_url,
    pi.state,
    COALESCE(pi.reward_applied_minor, 0) AS reward_applied_minor,
    pi.idempotency_key,
    pi.created_at::text AS created_at,
    0::int AS fraud_label,
    'none'::text AS fraud_archetype,
    false AS is_synthetic
FROM payment_intents pi
WHERE pi.created_at > %s
ORDER BY pi.created_at
"""

_PAYOUTS_SQL = """
SELECT
    p.id,
    p.tenant_id::text AS tenant_id,
    p.partner_id::text AS partner_id,
    p.booking_id::text AS booking_id,
    p.amount_minor,
    p.currency,
    p.rail,
    p.state,
    COALESCE(p.quote_id, '') AS quote_id,
    COALESCE(p.transfer_id, '') AS transfer_id,
    COALESCE(p.fx_rate, 0.0) AS fx_rate,
    COALESCE(p.receive_minor, 0) AS receive_minor,
    COALESCE(p.fees_minor, 0) AS fees_minor,
    p.idempotency_key,
    p.created_at::text AS created_at,
    p.updated_at::text AS updated_at,
    false AS is_synthetic
FROM payouts p
WHERE p.created_at > %s
ORDER BY p.created_at
"""

_FARM_IN_SQL = """
SELECT
    f.id,
    f.tenant_id::text AS tenant_id,
    f.request_id::text AS request_id,
    f.item_id::text AS item_id,
    f.quote_id::text AS quote_id,
    f.booking_id::text AS booking_id,
    f.amount_minor,
    f.currency,
    f.created_at::text AS created_at,
    false AS is_synthetic
FROM farm_in_records f
WHERE f.created_at > %s
ORDER BY f.created_at
"""

# ------------------------------------------------------------------ config


@dataclass
class ExtractConfig:
    dsn: str = ""
    watermark_path: Path | None = None
    batch_size: int = 5000

    def _dsn(self) -> str:
        if self.dsn:
            return self.dsn
        dsn = os.getenv("CE_POSTGRES_DSN", "")
        if not dsn:
            host = os.getenv("CE_POSTGRES_HOST", "localhost")
            port = os.getenv("CE_POSTGRES_PORT", "5432")
            user = os.getenv("CE_POSTGRES_USER", "concierge")
            password = os.getenv("CE_POSTGRES_PASSWORD", "")
            dbname = os.getenv("CE_POSTGRES_DB", "concierge")
            dsn = f"host={host} port={port} dbname={dbname} user={user} password={password}"
        return dsn


# ------------------------------------------------------------------ core


def _connect(cfg: ExtractConfig):
    if _psycopg2 is None:
        raise ExtractorUnavailable(
            "psycopg2 is not installed; install it or set CE_POSTGRES_DSN to use a different driver"
        )
    dsn = cfg._dsn()
    if not dsn:
        raise ExtractorUnavailable(
            "No Postgres DSN configured. Set CE_POSTGRES_DSN or individual CE_POSTGRES_* vars."
        )
    return _psycopg2.connect(dsn, cursor_factory=RealDictCursor)


def _read_watermark(cfg: ExtractConfig, entity: str) -> datetime:
    if cfg.watermark_path is None:
        return datetime(1970, 1, 1, tzinfo=timezone.utc)
    wp = cfg.watermark_path / f"watermark_{entity}.txt"
    if not wp.exists():
        return datetime(1970, 1, 1, tzinfo=timezone.utc)
    try:
        return datetime.fromisoformat(wp.read_text().strip())
    except ValueError:
        return datetime(1970, 1, 1, tzinfo=timezone.utc)


def _write_watermark(cfg: ExtractConfig, entity: str, ts: datetime) -> None:
    if cfg.watermark_path is None:
        return
    cfg.watermark_path.mkdir(parents=True, exist_ok=True)
    wp = cfg.watermark_path / f"watermark_{entity}.txt"
    wp.write_text(ts.isoformat())


def _partition_path(root: Path, entity: str, tenant_id: str, dt: datetime) -> Path:
    day = dt.astimezone(timezone.utc).strftime("%Y-%m-%d")
    return root / "ml_extract" / "real" / entity / f"dt={day}" / f"tenant={tenant_id}"


def _land_rows(
    root: Path,
    entity: str,
    rows: list[dict[str, Any]],
    fmt: str = "parquet",
) -> list[Path]:
    import pandas as pd

    if not rows:
        return []
    if fmt not in ("parquet", "jsonl"):
        raise ValueError(f"fmt must be parquet or jsonl, got {fmt}")

    df = pd.DataFrame(rows)
    landed: list[Path] = []
    for tenant_id in df["tenant_id"].unique():
        sub = df[df["tenant_id"] == tenant_id]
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
        landed.append(path)
    return landed


def extract_entity(
    root: Path,
    entity: str,
    sql: str,
    cfg: ExtractConfig | None = None,
    fmt: str = "parquet",
) -> list[Path]:
    """Extract one entity incrementally from Postgres and land to lakehouse.

    Raises ExtractorUnavailable if psycopg2 is absent or DSN missing.
    """
    cfg = cfg or ExtractConfig()
    watermark = _read_watermark(cfg, entity)
    conn = _connect(cfg)
    try:
        with conn.cursor() as cur:
            cur.execute(sql, (watermark,))
            rows = cur.fetchall()
    finally:
        conn.close()

    if not rows:
        return []

    # Coerce RealDictRow -> plain dict
    plain = [dict(r) for r in rows]

    # Update watermark to max created_at
    max_ts = max(
        datetime.fromisoformat(str(r["created_at"])) for r in plain
    )
    _write_watermark(cfg, entity, max_ts)

    return _land_rows(root, entity, plain, fmt=fmt)


def extract_bookings(root: Path, cfg: ExtractConfig | None = None, fmt: str = "parquet") -> list[Path]:
    return extract_entity(root, "bookings", _BOOKINGS_SQL, cfg, fmt)


def extract_payment_intents(root: Path, cfg: ExtractConfig | None = None, fmt: str = "parquet") -> list[Path]:
    return extract_entity(root, "payment_intents", _PAYMENT_INTENTS_SQL, cfg, fmt)


def extract_payouts(root: Path, cfg: ExtractConfig | None = None, fmt: str = "parquet") -> list[Path]:
    return extract_entity(root, "payouts", _PAYOUTS_SQL, cfg, fmt)


def extract_farm_in_records(root: Path, cfg: ExtractConfig | None = None, fmt: str = "parquet") -> list[Path]:
    return extract_entity(root, "farm_in_records", _FARM_IN_SQL, cfg, fmt)


def run_extract(
    root: Path,
    cfg: ExtractConfig | None = None,
    fmt: str = "parquet",
) -> dict[str, list[Path]]:
    """Run full production extract for all four entities.

    Returns {entity: [landed_file_paths]}.
    Raises ExtractorUnavailable if the DB is unreachable.
    """
    return {
        "bookings": extract_bookings(root, cfg, fmt),
        "payment_intents": extract_payment_intents(root, cfg, fmt),
        "payouts": extract_payouts(root, cfg, fmt),
        "farm_in_records": extract_farm_in_records(root, cfg, fmt),
    }
