"""Phase 112 — contribution gold layer (CE side) + feed contract."""
import hashlib
import json
import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "analytics"))

from lakehouse.contribution_gold import (  # noqa: E402
    FeedIntegrityError, fit_contribution, verify_feed)

SCHEMA = json.loads((ROOT / "contracts" / "jsonschema"
                     / "lo_contribution_feed.schema.json").read_text())


def _row(tenant, ref, month, partner="HOTEL", origin="platform_generated",
         currency="EUR", revenue=45000, contribution=36000):
    return {
        "tenant": tenant, "booking_ref": ref, "closed_on": f"{month}-10",
        "currency": currency, "revenue_minor": revenue,
        "commission_minor": 4500, "discounts_minor": 0,
        "direct_costs_minor": 6000, "allocated_minor": 3000,
        "contribution_minor": contribution, "margin_pct": "66.67",
        "policy_version": "ddpt-2026-01", "partner_ref": partner,
        "channel": "website", "demand_origin": origin,
        "vehicle_ref": "V1", "chauffeur_ref": "D1",
    }


def _feed(chunks):
    tenants = []
    for tenant, rows in chunks.items():
        rows = sorted(rows, key=lambda r: r["booking_ref"])
        tenants.append({
            "tenant": tenant, "rows": len(rows),
            "sha256": hashlib.sha256(
                json.dumps(rows, sort_keys=True).encode()).hexdigest(),
            "bookings": rows,
        })
    return {"format": "liveryos-contribution-feed/1",
            "generated_at": "2027-12-15T00:00:00+00:00",
            "tenants": tenants}


GOOD = _feed({
    "ddportugal": [
        _row("ddportugal", "B1", "2027-10"),
        _row("ddportugal", "B2", "2027-11", revenue=50000,
             contribution=30000),
        _row("ddportugal", "B3", "2027-11", partner="AGENCY-1",
             revenue=20000, contribution=18000),
    ],
    "lagos-rides": [
        _row("lagos-rides", "L1", "2027-11", currency="NGN",
             revenue=90000000, contribution=50000000,
             origin="existing_business"),
    ],
})


class TestIntegrity:
    def test_good_feed_verifies(self):
        rows = verify_feed(GOOD)
        assert len(rows) == 4

    def test_tampered_chunk_refused(self):
        bad = json.loads(json.dumps(GOOD))
        bad["tenants"][0]["bookings"][0]["revenue_minor"] = 1
        with pytest.raises(FeedIntegrityError, match="hash mismatch"):
            verify_feed(bad)

    def test_wrong_format_and_tenant_mismatch_refused(self):
        with pytest.raises(FeedIntegrityError, match="unknown feed"):
            verify_feed({"format": "x", "tenants": []})
        bad = json.loads(json.dumps(GOOD))
        row = bad["tenants"][1]["bookings"][0]
        row["tenant"] = "ddportugal"
        # re-hash so the chunk hash passes but row tenant mismatches
        chunk = bad["tenants"][1]
        chunk["sha256"] = hashlib.sha256(
            json.dumps(chunk["bookings"], sort_keys=True).encode()
        ).hexdigest()
        with pytest.raises(FeedIntegrityError, match="tenant mismatch"):
            verify_feed(bad)

    def test_schema_documents_multi_tenant_contract(self):
        assert SCHEMA["properties"]["format"]["const"] == \
            "liveryos-contribution-feed/1"
        origins = SCHEMA["properties"]["tenants"]["items"]["properties"][
            "bookings"]["items"]["properties"]["demand_origin"]["enum"]
        assert "existing_business" in origins and "unknown" in origins


class TestGold:
    def test_partner_economics_per_tenant_currency(self):
        out = fit_contribution(GOOD)
        keys = {(p["tenant"], p["currency"], p["partner_ref"], p["month"])
                for p in out["partner_economics"]}
        assert ("ddportugal", "EUR", "HOTEL", "2027-11") in keys
        assert ("lagos-rides", "NGN", "HOTEL", "2027-11") in keys
        # currencies never blended: no row mixes EUR and NGN
        for p in out["partner_economics"]:
            assert p["currency"] in ("EUR", "NGN")
            assert p["model"] == "sum-aggregation"

    def test_concentration_hhi(self):
        out = fit_contribution(GOOD)
        ddpt = next(c for c in out["partner_concentration"]
                    if c["tenant"] == "ddportugal"
                    and c["month"] == "2027-11")
        # shares: HOTEL 30000, AGENCY-1 18000 of 48000
        assert ddpt["partners"] == 2
        assert ddpt["hhi"] in ("0.531", "0.532")
        assert ddpt["model"] == "hhi-contribution-share"

    def test_margin_spc_states(self):
        out = fit_contribution(GOOD)
        lagos = next(m for m in out["margin_spc"]
                     if m["tenant"] == "lagos-rides")
        assert lagos["state"] == "insufficient_history"
        assert lagos["model"] == "fallback-rule"
        ddpt = next(m for m in out["margin_spc"]
                    if m["tenant"] == "ddportugal")
        # margins: Oct 80.0, Nov (30000+18000)/(50000+20000)=68.57
        assert ddpt["model"] == "spc-trailing-1sigma"
        assert ddpt["state"] in ("in_control", "alert_low", "watch",
                                 "alert_high")

    def test_demand_mix_counts_origins(self):
        out = fit_contribution(GOOD)
        lagos = next(d for d in out["demand_mix"]
                     if d["tenant"] == "lagos-rides")
        assert lagos["by_origin"] == {"existing_business": 1}
        ddpt = next(d for d in out["demand_mix"]
                    if d["tenant"] == "ddportugal")
        assert ddpt["by_origin"] == {"platform_generated": 3}

    def test_deterministic(self):
        assert fit_contribution(GOOD) == fit_contribution(GOOD)
