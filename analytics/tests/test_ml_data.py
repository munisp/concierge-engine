"""ML training-data tests (Stage 2A).

Covers:
  - determinism (same seed -> identical rows)
  - schema parity synth vs extract spec
  - split purity (no timestamp overlap)
  - encoders round-trip
  - imbalance weights correct
  - parquet/JSONL landed idempotently
  - ExtractorUnavailable when psycopg2 absent
"""

from __future__ import annotations

import importlib
import json
from datetime import datetime, timezone
from pathlib import Path

import numpy as np
import pandas as pd
import pytest

from analytics.ml import datasets, extract, synth


# ------------------------------------------------------------------ determinism


def test_synth_determinism():
    """Same seed -> identical bookings byte-for-byte."""
    cfg = synth.SynthConfig(n_bookings=100, seed=12345)
    b1 = synth.generate_bookings(cfg)
    b2 = synth.generate_bookings(cfg)
    assert len(b1) == len(b2) == 100
    for r1, r2 in zip(b1, b2):
        assert r1 == r2


def test_synth_different_seed_produces_different_rows():
    cfg1 = synth.SynthConfig(n_bookings=100, seed=1)
    cfg2 = synth.SynthConfig(n_bookings=100, seed=2)
    b1 = synth.generate_bookings(cfg1)
    b2 = synth.generate_bookings(cfg2)
    ids1 = {r["id"] for r in b1}
    ids2 = {r["id"] for r in b2}
    assert ids1 != ids2


def test_synth_payments_determinism():
    cfg = synth.SynthConfig(n_bookings=50, seed=99)
    bookings = synth.generate_bookings(cfg)
    p1 = synth.generate_payment_intents(bookings, cfg)
    p2 = synth.generate_payment_intents(bookings, cfg)
    assert len(p1) == len(p2)
    for r1, r2 in zip(p1, p2):
        assert r1 == r2


def test_synth_payouts_determinism():
    cfg = synth.SynthConfig(n_bookings=50, seed=77)
    bookings = synth.generate_bookings(cfg)
    x1 = synth.generate_payouts(bookings, cfg)
    x2 = synth.generate_payouts(bookings, cfg)
    assert len(x1) == len(x2)
    for r1, r2 in zip(x1, x2):
        assert r1 == r2


def test_synth_farm_in_determinism():
    cfg = synth.SynthConfig(n_bookings=50, seed=55)
    bookings = synth.generate_bookings(cfg)
    f1 = synth.generate_farm_in_records(bookings, cfg)
    f2 = synth.generate_farm_in_records(bookings, cfg)
    assert len(f1) == len(f2)
    for r1, r2 in zip(f1, f2):
        assert r1 == r2


# ------------------------------------------------------------------ schema parity


def _assert_cols(actual: set, expected: list[str], label: str):
    missing = set(expected) - actual
    extra = actual - set(expected)
    assert not missing, f"{label} missing columns: {missing}"
    assert not extra, f"{label} unexpected extra columns: {extra}"


def test_synth_bookings_schema_matches_spec():
    cfg = synth.SynthConfig(n_bookings=10, seed=1)
    rows = synth.generate_bookings(cfg)
    cols = set(rows[0].keys())
    _assert_cols(cols, datasets.BOOKING_COLS, "bookings")


def test_synth_payment_intents_schema_matches_spec():
    cfg = synth.SynthConfig(n_bookings=10, seed=1)
    bookings = synth.generate_bookings(cfg)
    rows = synth.generate_payment_intents(bookings, cfg)
    cols = set(rows[0].keys())
    _assert_cols(cols, datasets.PAYMENT_COLS, "payment_intents")


def test_synth_payouts_schema_matches_spec():
    cfg = synth.SynthConfig(n_bookings=10, seed=1)
    bookings = synth.generate_bookings(cfg)
    rows = synth.generate_payouts(bookings, cfg)
    cols = set(rows[0].keys())
    _assert_cols(cols, datasets.PAYOUT_COLS, "payouts")


def test_synth_farm_in_records_schema_matches_spec():
    cfg = synth.SynthConfig(n_bookings=10, seed=1)
    bookings = synth.generate_bookings(cfg)
    rows = synth.generate_farm_in_records(bookings, cfg)
    cols = set(rows[0].keys())
    _assert_cols(cols, datasets.FARM_IN_COLS, "farm_in_records")


def test_extract_sql_schema_matches_synth():
    """The extract SQL selects must cover the same logical columns as synth.
    We verify the SQL strings contain the core columns."""
    checks = [
        (extract._BOOKINGS_SQL, "bookings", ["id", "tenant_id", "created_at", "total_minor", "currency", "state"]),
        (extract._PAYMENT_INTENTS_SQL, "payment_intents", ["id", "tenant_id", "created_at", "amount_minor", "currency", "state"]),
        (extract._PAYOUTS_SQL, "payouts", ["id", "tenant_id", "created_at", "amount_minor", "currency", "state"]),
        (extract._FARM_IN_SQL, "farm_in_records", ["id", "tenant_id", "created_at", "amount_minor", "currency"]),
    ]
    for sql, name, core in checks:
        for col in core:
            assert col in sql, f"{name} SQL missing {col}"


# ------------------------------------------------------------------ provenance labels


def test_every_synth_row_is_labeled():
    cfg = synth.SynthConfig(n_bookings=20, seed=1)
    bookings = synth.generate_bookings(cfg)
    payments = synth.generate_payment_intents(bookings, cfg)
    payouts = synth.generate_payouts(bookings, cfg)
    farm_ins = synth.generate_farm_in_records(bookings, cfg)
    for r in bookings:
        assert r["is_synthetic"] is True
    for r in payments:
        assert r["is_synthetic"] is True
    for r in payouts:
        assert r["is_synthetic"] is True
    for r in farm_ins:
        assert r["is_synthetic"] is True


def test_extract_rows_are_not_synthetic():
    """The extract SQL stamps is_synthetic = false."""
    assert "false AS is_synthetic" in extract._BOOKINGS_SQL
    assert "false AS is_synthetic" in extract._PAYMENT_INTENTS_SQL
    assert "false AS is_synthetic" in extract._PAYOUTS_SQL
    assert "false AS is_synthetic" in extract._FARM_IN_SQL


# ------------------------------------------------------------------ landing / idempotence


def test_land_synth_parquet_roundtrip(tmp_path: Path):
    cfg = synth.SynthConfig(n_bookings=50, seed=42)
    bookings = synth.generate_bookings(cfg)
    landed = synth.land_synth(tmp_path, bookings=bookings, fmt="parquet")
    assert "bookings" in landed
    assert landed["bookings"]

    # Multi-tenant partitioning: sum across all files
    total = sum(len(pd.read_parquet(p)) for p in landed["bookings"])
    assert total == 50
    for p in landed["bookings"]:
        df = pd.read_parquet(p)
        assert df["is_synthetic"].all()


def test_land_synth_jsonl_roundtrip(tmp_path: Path):
    cfg = synth.SynthConfig(n_bookings=30, seed=7)
    bookings = synth.generate_bookings(cfg)
    landed = synth.land_synth(tmp_path, bookings=bookings, fmt="jsonl")
    assert "bookings" in landed

    all_rows = []
    for p in landed["bookings"]:
        with p.open() as fh:
            for line in fh:
                if line.strip():
                    all_rows.append(json.loads(line))
    assert len(all_rows) == 30
    assert all(r["is_synthetic"] for r in all_rows)


def test_land_synth_all_entities(tmp_path: Path):
    cfg = synth.SynthConfig(n_bookings=20, seed=3)
    bookings = synth.generate_bookings(cfg)
    payments = synth.generate_payment_intents(bookings, cfg)
    payouts = synth.generate_payouts(bookings, cfg)
    farm_ins = synth.generate_farm_in_records(bookings, cfg)
    landed = synth.land_synth(tmp_path, bookings, payments, payouts, farm_ins, fmt="parquet")
    assert set(landed.keys()) == {"bookings", "payment_intents", "payouts", "farm_in_records"}


def test_land_synth_idempotent_partition_paths(tmp_path: Path):
    """Re-landing the same data creates new files (timestamps differ) but
    the partition structure is stable."""
    cfg = synth.SynthConfig(n_bookings=10, seed=1)
    bookings = synth.generate_bookings(cfg)
    landed1 = synth.land_synth(tmp_path, bookings=bookings, fmt="parquet")
    landed2 = synth.land_synth(tmp_path, bookings=bookings, fmt="parquet")
    # Different file names (timestamp suffix)
    assert landed1["bookings"][0].name != landed2["bookings"][0].name
    # Same partition directory
    assert landed1["bookings"][0].parent == landed2["bookings"][0].parent


def test_run_synth_end_to_end(tmp_path: Path):
    cfg = synth.SynthConfig(n_bookings=25, seed=11)
    landed = synth.run_synth(tmp_path, cfg=cfg, fmt="parquet")
    assert set(landed.keys()) == {"bookings", "payment_intents", "payouts", "farm_in_records"}
    for entity, paths in landed.items():
        assert paths, f"{entity} produced no files"


# ------------------------------------------------------------------ split purity


def test_time_split_no_overlap():
    df = pd.DataFrame({
        "created_at": pd.date_range("2024-01-01", periods=100, freq="h"),
        "value": range(100),
    })
    splits = datasets.time_split(df, train_frac=0.7, val_frac=0.15)
    train_max = splits["train"]["created_at"].max()
    val_min = splits["val"]["created_at"].min()
    val_max = splits["val"]["created_at"].max()
    test_min = splits["test"]["created_at"].min()
    assert train_max < val_min
    assert val_max < test_min


def test_time_split_empty_df():
    df = pd.DataFrame({"created_at": pd.Series([], dtype="datetime64[ns]"), "value": []})
    splits = datasets.time_split(df)
    assert splits["train"].empty
    assert splits["val"].empty
    assert splits["test"].empty


# ------------------------------------------------------------------ encoders


def test_encoders_fit_transform_roundtrip():
    df = pd.DataFrame({
        "num_a": [1.0, 2.0, 3.0, 4.0],
        "num_b": [10.0, 20.0, 30.0, 40.0],
        "cat_x": ["a", "b", "a", "c"],
        "cat_y": ["x", "x", "y", "y"],
    })
    enc = datasets.Encoders().fit(df, numeric_cols=["num_a", "num_b"], cat_cols=["cat_x", "cat_y"])
    out = enc.transform(df)
    assert "num_a" in out and "num_b" in out
    assert "cat_x" in out and "cat_y" in out
    # Numeric should be zero-mean, unit-std (population std)
    assert abs(out["num_a"].mean()) < 1e-10
    assert abs(out["num_a"].std(ddof=0) - 1.0) < 1e-10
    # Categorical indices should be in vocab range
    assert out["cat_x"].max() <= 3
    assert out["cat_y"].max() <= 2


def test_encoders_save_load_roundtrip(tmp_path: Path):
    df = pd.DataFrame({
        "n": [1.0, 2.0, 3.0],
        "c": ["a", "b", "a"],
    })
    enc1 = datasets.Encoders().fit(df, numeric_cols=["n"], cat_cols=["c"])
    path = tmp_path / "encoders.json"
    enc1.save(path)
    enc2 = datasets.Encoders.load(path)
    assert enc2.numeric_mean["n"] == enc1.numeric_mean["n"]
    assert enc2.categorical_vocab["c"] == enc1.categorical_vocab["c"]
    out1 = enc1.transform(df)
    out2 = enc2.transform(df)
    np.testing.assert_array_equal(out1["n"], out2["n"])
    np.testing.assert_array_equal(out1["c"], out2["c"])


def test_encoders_handle_unknown_category():
    df_train = pd.DataFrame({"c": ["a", "b", "a"]})
    enc = datasets.Encoders().fit(df_train, numeric_cols=[], cat_cols=["c"])
    df_test = pd.DataFrame({"c": ["z", "a", None]})
    out = enc.transform(df_test)
    # unknown + None both map to <unk> = 0
    assert out["c"][0] == 0
    assert out["c"][2] == 0
    assert out["c"][1] == enc.categorical_vocab["c"]["a"]


def test_encoders_json_serialization():
    df = pd.DataFrame({
        "n": [1.0, 2.0, 3.0],
        "c": ["a", "b", "a"],
    })
    enc = datasets.Encoders().fit(df, numeric_cols=["n"], cat_cols=["c"])
    s = enc.to_json()
    enc2 = datasets.Encoders.from_json(s)
    assert enc2.numeric_cols == enc.numeric_cols
    assert enc2.cat_cols == enc.cat_cols


# ------------------------------------------------------------------ class weights


def test_compute_class_weights_balanced():
    labels = np.array([0, 0, 0, 0, 1, 1])
    cw = datasets.compute_class_weights(labels)
    assert cw[0] == pytest.approx(6 / (2 * 4), abs=1e-9)
    assert cw[1] == pytest.approx(6 / (2 * 2), abs=1e-9)


def test_compute_class_weights_single_class():
    labels = np.array([0, 0, 0])
    cw = datasets.compute_class_weights(labels)
    assert len(cw) == 1
    assert cw[0] == pytest.approx(3 / (1 * 3), abs=1e-9)


def test_fraud_imbalance_ratio():
    labels = np.array([0] * 98 + [1] * 2)
    ratio = datasets.fraud_imbalance_ratio(labels)
    assert ratio == pytest.approx(2 / 98, abs=1e-9)


# ------------------------------------------------------------------ dataset builder end-to-end


def test_build_dataset_from_synth_partitions(tmp_path: Path):
    cfg = synth.SynthConfig(n_bookings=200, seed=88, start_date="2024-01-01", end_date="2024-06-30")
    synth.run_synth(tmp_path, cfg=cfg, fmt="parquet")

    dcfg = datasets.DatasetConfig(entity="bookings", source="synth", fmt="parquet")
    result = datasets.build_dataset(tmp_path, cfg=dcfg)

    train = result["train"]
    val = result["val"]
    test = result["test"]
    assert len(train) > len(val) > 0
    assert len(test) > 0

    # No timestamp overlap
    train_max = pd.to_datetime(train["created_at"]).max()
    val_min = pd.to_datetime(val["created_at"]).min()
    val_max = pd.to_datetime(val["created_at"]).max()
    test_min = pd.to_datetime(test["created_at"]).min()
    assert train_max < val_min
    assert val_max < test_min

    # Class weights present when fraud exists
    if 1 in result["label_distribution"]:
        assert result["class_weights"][1] > result["class_weights"][0]


def test_build_dataset_saves_encoders(tmp_path: Path):
    cfg = synth.SynthConfig(n_bookings=50, seed=99)
    synth.run_synth(tmp_path, cfg=cfg, fmt="parquet")
    enc_path = tmp_path / "encoders.json"
    dcfg = datasets.DatasetConfig(entity="bookings", source="synth", fmt="parquet")
    datasets.build_dataset(tmp_path, cfg=dcfg, encoder_out=enc_path)
    assert enc_path.exists()
    loaded = datasets.Encoders.load(enc_path)
    assert loaded.numeric_cols == dcfg.numeric_cols
    assert loaded.cat_cols == dcfg.cat_cols


def test_build_dataset_empty_partitions():
    empty_root = Path("/nonexistent_path_for_empty_test_12345")
    dcfg = datasets.DatasetConfig(entity="bookings", source="synth", fmt="parquet")
    result = datasets.build_dataset(empty_root, cfg=dcfg)
    assert result["train"].empty
    assert result["val"].empty
    assert result["test"].empty


# ------------------------------------------------------------------ extract unavailable


def test_extract_unavailable_without_psycopg2():
    """When psycopg2 is absent, all extract functions raise ExtractorUnavailable."""
    if extract._psycopg2 is not None:
        pytest.skip("psycopg2 is installed — skip driver-absent test")
    cfg = extract.ExtractConfig(dsn="host=localhost dbname=x")
    with pytest.raises(extract.ExtractorUnavailable):
        extract.extract_bookings(Path("/tmp"), cfg)


def test_extract_config_dsn_from_env(monkeypatch):
    monkeypatch.setenv("CE_POSTGRES_HOST", "db.example.com")
    monkeypatch.setenv("CE_POSTGRES_PORT", "5432")
    monkeypatch.setenv("CE_POSTGRES_USER", "u")
    monkeypatch.setenv("CE_POSTGRES_PASSWORD", "p")
    monkeypatch.setenv("CE_POSTGRES_DB", "db")
    cfg = extract.ExtractConfig()
    dsn = cfg._dsn()
    assert "host=db.example.com" in dsn
    assert "dbname=db" in dsn


def test_extract_watermark_roundtrip(tmp_path: Path):
    cfg = extract.ExtractConfig(watermark_path=tmp_path)
    ts = datetime(2024, 6, 15, 12, 0, 0, tzinfo=timezone.utc)
    extract._write_watermark(cfg, "bookings", ts)
    read = extract._read_watermark(cfg, "bookings")
    assert read == ts


def test_extract_watermark_missing_returns_epoch(tmp_path: Path):
    cfg = extract.ExtractConfig(watermark_path=tmp_path)
    ts = extract._read_watermark(cfg, "bookings")
    assert ts.year == 1970


# ------------------------------------------------------------------ realistic patterns


def test_ngn_price_range():
    cfg = synth.SynthConfig(n_bookings=500, seed=42)
    rows = synth.generate_bookings(cfg)
    ng_rows = [r for r in rows if r["currency"] == "NGN"]
    assert ng_rows
    prices = [r["total_minor"] for r in ng_rows]
    assert min(prices) >= 50000
    assert max(prices) <= 5000000


def test_eur_price_range():
    cfg = synth.SynthConfig(n_bookings=500, seed=42)
    rows = synth.generate_bookings(cfg)
    pt_rows = [r for r in rows if r["currency"] == "EUR"]
    assert pt_rows
    prices = [r["total_minor"] for r in pt_rows]
    assert min(prices) >= 1500
    assert max(prices) <= 250000


def test_fraud_rate_near_config():
    cfg = synth.SynthConfig(n_bookings=10000, seed=7, fraud_base_rate=0.03)
    rows = synth.generate_bookings(cfg)
    fraud_count = sum(1 for r in rows if r["fraud_label"] == 1)
    observed = fraud_count / len(rows)
    # Binomial 95% CI for 10k samples ~ ±0.003
    assert 0.025 <= observed <= 0.035


def test_weekend_flag_accuracy():
    cfg = synth.SynthConfig(n_bookings=1000, seed=5)
    rows = synth.generate_bookings(cfg)
    for r in rows:
        dt = datetime.fromisoformat(r["created_at"])
        expected = dt.weekday() >= 5
        assert r["is_weekend"] == expected


def test_driver_earnings_less_than_total():
    cfg = synth.SynthConfig(n_bookings=200, seed=12)
    rows = synth.generate_bookings(cfg)
    for r in rows:
        assert 0 <= r["driver_earnings_minor"] <= r["total_minor"]


def test_demand_surge_positive():
    cfg = synth.SynthConfig(n_bookings=200, seed=12)
    rows = synth.generate_bookings(cfg)
    for r in rows:
        assert r["demand_surge"] > 0


def test_tenant_distribution_roughly_matches_weights():
    cfg = synth.SynthConfig(n_bookings=10000, seed=3)
    rows = synth.generate_bookings(cfg)
    ng_count = sum(1 for r in rows if "ng" in r["tenant_id"])
    ratio = ng_count / len(rows)
    # 55% NG with ±2% tolerance for 10k samples
    assert 0.53 <= ratio <= 0.57


# ------------------------------------------------------------------ partition loader


def test_load_partitions_parquet(tmp_path: Path):
    cfg = synth.SynthConfig(n_bookings=30, seed=1)
    synth.run_synth(tmp_path, cfg=cfg, fmt="parquet")
    df = datasets.load_partitions(tmp_path, "bookings", source="synth", fmt="parquet")
    assert len(df) == 30
    assert "is_synthetic" in df.columns


def test_load_partitions_jsonl(tmp_path: Path):
    cfg = synth.SynthConfig(n_bookings=25, seed=2)
    synth.run_synth(tmp_path, cfg=cfg, fmt="jsonl")
    df = datasets.load_partitions(tmp_path, "bookings", source="synth", fmt="jsonl")
    assert len(df) == 25


def test_load_partitions_missing_returns_empty():
    df = datasets.load_partitions(Path("/nonexistent"), "bookings", source="synth")
    assert df.empty
