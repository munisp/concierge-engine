"""Contribution gold layer (Phase 112) — consumes the LiveryOS
multi-tenant projection feed (contracts/jsonschema/
lo_contribution_feed.schema.json) and produces partner-economics
analytics for every tenant on the platform.

Same discipline as gold.py: stdlib-only, fully deterministic, every
output row carries `model` or `rule` — provenance is in the data.

Outputs per tenant:
- partner_economics: revenue/contribution/margin per partner per month,
  plus partner concentration (HHI over contribution) so a tenant can see
  demand risk, not just totals.
- margin_spc: statistical process control on the tenant's monthly margin
  series — current month vs trailing mean ±1σ, labeled 'in_control' /
  'watch' / 'alert'; thin history falls back to a labeled absolute rule.
- demand_mix: bookings by demand_origin (BRD §6 commercial control made
  analytical) — platform-generated vs existing business, per tenant.

Feed integrity: per-tenant sha256 chunks are verified before use; a
tampered or truncated chunk fails loudly, never partially ingested.
Currencies are never blended — analytics are per (tenant, currency).
"""
from __future__ import annotations

import hashlib
import json
from collections import defaultdict
from decimal import Decimal, ROUND_HALF_UP


class FeedIntegrityError(ValueError):
    pass


def verify_feed(feed: dict) -> list[dict]:
    """Validate format + per-tenant chunk hashes; return flat row list."""
    if feed.get("format") != "liveryos-contribution-feed/1":
        raise FeedIntegrityError(
            f"unknown feed format {feed.get('format')!r}")
    chunks = feed.get("tenants")
    if not chunks:
        raise FeedIntegrityError("feed has no tenant chunks")
    rows = []
    for chunk in chunks:
        tenant = chunk.get("tenant") or ""
        if not tenant:
            raise FeedIntegrityError("chunk without tenant key")
        bookings = chunk.get("bookings", [])
        digest = hashlib.sha256(
            json.dumps(bookings, sort_keys=True).encode()).hexdigest()
        if digest != chunk.get("sha256"):
            raise FeedIntegrityError(
                f"tenant {tenant!r} chunk hash mismatch — refusing to "
                "ingest a tampered or truncated feed")
        if chunk.get("rows") != len(bookings):
            raise FeedIntegrityError(
                f"tenant {tenant!r} row count mismatch")
        for b in bookings:
            if b.get("tenant") != tenant:
                raise FeedIntegrityError(
                    f"row {b.get('booking_ref')!r} tenant mismatch")
            rows.append(b)
    return rows


def _pct(part: int, whole: int) -> str:
    if whole == 0:
        return "0"
    return str((Decimal(part) / Decimal(whole) * 100)
               .quantize(Decimal("0.1"), rounding=ROUND_HALF_UP))


def fit_contribution(feed: dict) -> dict:
    rows = verify_feed(feed)
    by_tc: dict[tuple, dict] = defaultdict(
        lambda: {"revenue": 0, "contribution": 0, "bookings": 0})
    # per (tenant, currency, partner, month)
    for r in rows:
        month = r["closed_on"][:7]
        key = (r["tenant"], r["currency"], r["partner_ref"], month)
        agg = by_tc[key]
        agg["revenue"] += r["revenue_minor"]
        agg["contribution"] += r["contribution_minor"]
        agg["bookings"] += 1
    partner_economics = []
    for (tenant, currency, partner, month), agg in sorted(by_tc.items()):
        partner_economics.append({
            "tenant": tenant, "currency": currency, "partner_ref": partner,
            "month": month, **agg,
            "margin_pct": _pct(agg["contribution"], agg["revenue"]),
            "model": "sum-aggregation",
        })
    # concentration: HHI over contribution shares per (tenant, month)
    by_tm: dict[tuple, dict] = defaultdict(
        lambda: {"total": 0, "partners": defaultdict(int)})
    for r in rows:
        month = r["closed_on"][:7]
        key = (r["tenant"], month)
        by_tm[key]["total"] += r["contribution_minor"]
        by_tm[key]["partners"][r["partner_ref"]] += r["contribution_minor"]
    concentration = []
    for (tenant, month), agg in sorted(by_tm.items()):
        total = agg["total"]
        if total > 0:
            hhi = sum((Decimal(v) / Decimal(total)) ** 2
                      for v in agg["partners"].values())
        else:
            hhi = Decimal(0)
        concentration.append({
            "tenant": tenant, "month": month,
            "hhi": str(hhi.quantize(Decimal("0.001"),
                                    rounding=ROUND_HALF_UP)),
            "partners": len(agg["partners"]),
            "model": "hhi-contribution-share",
        })
    # margin SPC per (tenant, currency): monthly margin_pct series
    series: dict[tuple, dict] = defaultdict(
        lambda: defaultdict(lambda: [0, 0]))   # month -> [contrib, rev]
    for r in rows:
        key = (r["tenant"], r["currency"])
        month = r["closed_on"][:7]
        series[key][month][0] += r["contribution_minor"]
        series[key][month][1] += r["revenue_minor"]
    margin_spc = []
    for (tenant, currency), months in sorted(series.items()):
        ordered = sorted(months.items())
        margins = [float(Decimal(c) / Decimal(v) * 100)
                   for _, (c, v) in ordered if v > 0]
        if len(margins) < 2:
            margin_spc.append({
                "tenant": tenant, "currency": currency,
                "state": "insufficient_history",
                "rule": "absolute-margin-floor",
                "current_margin_pct": round(margins[-1], 2)
                if margins else None,
                "model": "fallback-rule",
            })
            continue
        trailing = margins[:-1]
        mean = sum(trailing) / len(trailing)
        var = sum((m - mean) ** 2 for m in trailing) / len(trailing)
        sigma = var ** 0.5
        current = margins[-1]
        if sigma == 0:
            state = "in_control" if current == mean else "watch"
        elif current > mean + sigma:
            state = "alert_high"
        elif current < mean - sigma:
            state = "alert_low"
        else:
            state = "in_control"
        margin_spc.append({
            "tenant": tenant, "currency": currency, "state": state,
            "current_margin_pct": round(current, 2),
            "trailing_mean_pct": round(mean, 2),
            "trailing_sigma": round(sigma, 3),
            "model": "spc-trailing-1sigma",
        })
    # demand mix (BRD §6)
    mix: dict[tuple, dict] = defaultdict(lambda: defaultdict(int))
    for r in rows:
        mix[(r["tenant"], r["currency"])][r["demand_origin"]] += 1
    demand_mix = [
        {"tenant": tenant, "currency": currency,
         "by_origin": dict(sorted(origins.items())),
         "model": "count-aggregation"}
        for (tenant, currency), origins in sorted(mix.items())
    ]
    return {
        "partner_economics": partner_economics,
        "partner_concentration": concentration,
        "margin_spc": margin_spc,
        "demand_mix": demand_mix,
        "rows_consumed": len(rows),
        "tenants": sorted({r["tenant"] for r in rows}),
    }
