import { useDefaultCurrency } from "../currency";
import { useCallback, useEffect, useState } from "react";
import { api, errStatus } from "../api";
import { money } from "../types";
import PagedTable from "../components/PagedTable";

// DDPortugal INC-01..04: partner growth against a baseline, tiers that earn a credit, targets, and awards
// applied as a credit note on the partner's statement. Owner only (the server checks).
type Tier = { key: string; label: string; min_growth_pct: number; credit_pct: number };
type Settings = { period_kind: string; baseline_method: string; min_baseline_minor?: number; tiers: Tier[] };
type Award = { id: string; status: string; credit_minor: number; currency: string; folio_id?: string };
type Row = { partner_id: string; partner_name: string; period: string; currency: string; baseline_minor: number; baseline_source: string;
  target_minor?: number; actual_minor: number; bookings: number; growth_pct: number; target_pct?: number; tier?: string; tier_label?: string;
  credit_minor?: number; next_tier_label?: string; next_tier_gap_minor?: number; eligible: boolean; period_over: boolean; award?: Award };
type Partner = { id: string; name: string };

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const toMinor = (v: string) => Math.round(Number(v.replace(",", ".") || "0") * 100);
const keyOf = (l: string) => l.toLowerCase().normalize("NFD").replace(/[^a-z0-9]+/g, "_").replace(/^_|_$/g, "").slice(0, 30);
const SOURCES: Record<string, string> = { typed_in: "typed in", same_period_last_year: "same period last year", previous_period: "previous period" };

function periodNow(kind: string, offset = 0) {
  const d = new Date();
  if (kind === "quarter") {
    let q = Math.floor(d.getUTCMonth() / 3) + offset, y = d.getUTCFullYear();
    while (q < 0) { q += 4; y--; }
    return `${y}-Q${q + 1}`;
  }
  const m = new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + offset, 1));
  return m.toISOString().slice(0, 7);
}

export default function Incentives() {
  const [st, setSt] = useState<Settings | null>(null);
  const [period, setPeriod] = useState("");
  const [rows, setRows] = useState<Row[]>([]);
  const [partners, setPartners] = useState<Partner[]>([]);
  const [err, setErr] = useState("");
  const [done, setDone] = useState("");
  const [tgt, setTgt] = useState({ partner: "", target: "", baseline: "", currency: "" });
  const setTgtCurrency = useCallback((c: string) => setTgt((t) => ({ ...t, currency: c })), []);
  useDefaultCurrency(tgt.currency, setTgtCurrency);
  const [newTier, setNewTier] = useState({ label: "", growth: "", credit: "" });

  useEffect(() => {
    api.get<Settings>("/v1/incentive-settings").then((s) => { setSt(s); setPeriod(periodNow(s.period_kind)); })
      .catch((e) => setErr(errStatus(e) === 403 ? "Only the business owner can see partner incentives." : msg(e)));
    api.get<Partner[]>("/v1/partners").then(setPartners).catch(() => undefined);
  }, []);
  const load = () => { if (period) api.get<Row[]>(`/v1/incentives/report?period=${period}`).then(setRows).catch((e) => setErr(msg(e))); };
  useEffect(load, [period]);
  if (!st) return <div className="page"><h1>Partner incentives</h1>{err && <p className="error">{err}</p>}</div>;
  const s = st;

  async function run(f: () => Promise<unknown>, ok: string) {
    setErr(""); setDone("");
    try { await f(); setDone(ok); load(); } catch (e) { setErr(msg(e)); }
  }
  const isAmount = (v: string) => /^\d+([.,]\d{1,2})?$/.test(v.trim());
  const tgtBad = tgt.target.trim() !== "" && !isAmount(tgt.target);
  const baseBad = tgt.baseline.trim() !== "" && !isAmount(tgt.baseline);
  const curBad = tgt.currency.length > 0 && !/^[A-Z]{3}$/.test(tgt.currency);
  const tierBad = newTier.credit !== "" && (Number(newTier.credit) < 0 || Number(newTier.credit) > 100);
  const periods = [0, -1, -2, -3, -4, -5].map((o) => periodNow(s.period_kind, o));

  return (
    <div className="page">
      <h1>Partner incentives</h1>
      {err && <p className="error">{err}</p>}
      {done && <p className="muted">{done}</p>}
      <div className="card">
        <div className="row" style={{ gap: 8, alignItems: "flex-end" }}>
          <label htmlFor="inc-period">Period
            <select id="inc-period" value={period} onChange={(e) => setPeriod(e.target.value)}>{periods.map((p) => <option key={p}>{p}</option>)}</select>
          </label>
        </div>
        <p className="muted">Revenue is net of VAT, by pick-up date. Growth is measured against the baseline; the tier reached sets the credit.</p>
        <PagedTable>
          <thead><tr><th>Partner</th><th>Bookings</th><th>Revenue</th><th>Baseline</th><th>Growth</th><th>Target</th><th>Tier</th><th>Credit</th><th>Next tier</th><th /></tr></thead>
          <tbody>
            {rows.length === 0 && <tr><td colSpan={10} className="muted">No partner bookings or targets in this period.</td></tr>}
            {rows.map((r) => (
              <tr key={r.partner_id + r.currency}>
                <td>{r.partner_name || r.partner_id.slice(0, 8)}</td>
                <td>{r.bookings}</td>
                <td>{money(r.actual_minor, r.currency)}</td>
                <td>{money(r.baseline_minor, r.currency)} <span className="muted">({SOURCES[r.baseline_source] ?? r.baseline_source})</span></td>
                <td>{r.eligible ? `${r.growth_pct > 0 ? "+" : ""}${r.growth_pct}%` : <span className="muted">no baseline</span>}</td>
                <td>{r.target_minor ? <>{money(r.target_minor, r.currency)} <span className="muted">({r.target_pct}%)</span></> : "—"}</td>
                <td>{r.tier_label ?? "—"}</td>
                <td>{r.credit_minor ? money(r.credit_minor, r.currency) : "—"}</td>
                <td>{r.next_tier_label ? <>{r.next_tier_label}{r.next_tier_gap_minor ? <span className="muted"> (+{money(r.next_tier_gap_minor, r.currency)})</span> : null}</> : "—"}</td>
                <td>
                  {r.award ? (r.award.status === "applied" ? <span className="badge">Credited</span> : (
                    <button className="secondary small" onClick={() => void run(() => api.post(`/v1/incentives/awards/${r.award!.id}/apply`), "Credit applied if the statement is issued.")}>Apply credit</button>))
                    : r.period_over && r.credit_minor ? (
                      <button className="small" onClick={() => void run(() => api.post("/v1/incentives/awards", { partner_id: r.partner_id, period: r.period, currency: r.currency }), "Incentive awarded.")}>Award</button>
                    ) : null}
                  {r.award && r.award.status === "pending" && <div className="muted">Waits for the issued statement</div>}
                </td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      </div>

      <div className="card">
        <h2>Targets for {period}</h2>
        <p className="muted">A target shows progress; a baseline typed here replaces the worked-out one (useful for new partners).</p>
        <form className="form" onSubmit={(e) => {
          e.preventDefault();
          if (!tgt.partner || tgtBad || baseBad || curBad) return;
          void run(() => api.put("/v1/partner-targets", {
            partner_id: tgt.partner, period, currency: tgt.currency, target_minor: toMinor(tgt.target),
            ...(tgt.baseline.trim() ? { baseline_minor: toMinor(tgt.baseline) } : {}) }), "Target saved.");
        }}>
          <div className="form-grid">
            <div className="field span-2">
              <label htmlFor="inc-partner">Partner <span className="req">*</span></label>
              <select id="inc-partner" required value={tgt.partner} onChange={(e) => setTgt({ ...tgt, partner: e.target.value })}>
                <option value="">Choose…</option>{partners.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
              </select>
            </div>
            <div className="field">
              <label htmlFor="inc-target">Target</label>
              <input id="inc-target" inputMode="decimal" value={tgt.target} aria-invalid={tgtBad || undefined}
                onChange={(e) => setTgt({ ...tgt, target: e.target.value })} placeholder="e.g. 12000" />
              {tgtBad ? <small className="field-error">Type an amount, e.g. 12000 or 12000.50.</small> : <small className="hint">Revenue net of VAT for the period.</small>}
            </div>
            <div className="field">
              <label htmlFor="inc-baseline">Baseline (optional)</label>
              <input id="inc-baseline" inputMode="decimal" value={tgt.baseline} aria-invalid={baseBad || undefined}
                onChange={(e) => setTgt({ ...tgt, baseline: e.target.value })} placeholder="e.g. 9000" />
              {baseBad ? <small className="field-error">Type an amount, e.g. 9000.</small> : <small className="hint">Replaces the worked-out baseline.</small>}
            </div>
            <div className="field">
              <label htmlFor="inc-currency">Currency <span className="req">*</span></label>
              <input id="inc-currency" required value={tgt.currency} maxLength={3} aria-invalid={curBad || undefined}
                onChange={(e) => setTgt({ ...tgt, currency: e.target.value.toUpperCase() })} />
              {curBad ? <small className="field-error">Use a three-letter code, e.g. EUR.</small> : <small className="hint">Three-letter code, e.g. EUR.</small>}
            </div>
          </div>
          <div className="form-actions">
            <button type="submit" disabled={!tgt.partner}>Save target</button>
            <button type="button" className="secondary" disabled={!tgt.partner} onClick={() => void run(() => api.del(`/v1/partner-targets?partner_id=${tgt.partner}&period=${period}`), "Target removed.")}>Remove target</button>
          </div>
        </form>
      </div>

      <div className="card">
        <h2>Incentive rules</h2>
        <div className="form">
          <div className="form-grid">
            <div className="field">
              <label htmlFor="inc-kind">Period</label>
              <select id="inc-kind" value={s.period_kind} onChange={(e) => setSt({ ...s, period_kind: e.target.value })}>
                <option value="month">Month</option><option value="quarter">Quarter</option></select>
            </div>
            <div className="field">
              <label htmlFor="inc-compare">Compare with</label>
              <select id="inc-compare" value={s.baseline_method} onChange={(e) => setSt({ ...s, baseline_method: e.target.value })}>
                <option value="same_period_last_year">Same period last year</option><option value="previous_period">The period before</option></select>
            </div>
            <div className="field">
              <label htmlFor="inc-minbase">Smallest baseline that counts</label>
              <input id="inc-minbase" inputMode="decimal" value={((s.min_baseline_minor ?? 0) / 100).toFixed(2)} onChange={(e) => setSt({ ...s, min_baseline_minor: toMinor(e.target.value) })} />
              <small className="hint">Partners below this get no growth tier.</small>
            </div>
          </div>
        </div>
        <PagedTable>
          <thead><tr><th>Tier</th><th>Growth from</th><th>Credit (% of revenue)</th><th /></tr></thead>
          <tbody>{s.tiers.map((t, i) => (
            <tr key={t.key}><td>{t.label}</td><td>{t.min_growth_pct}%</td><td>{t.credit_pct}%</td>
              <td><button className="secondary small" onClick={() => setSt({ ...s, tiers: s.tiers.filter((_, j) => j !== i) })}>Remove</button></td></tr>
          ))}</tbody>
        </PagedTable>
        <form className="form" onSubmit={(e) => {
          e.preventDefault();
          if (!keyOf(newTier.label) || tierBad) return;
          setSt({ ...s, tiers: [...s.tiers, { key: keyOf(newTier.label), label: newTier.label.trim(), min_growth_pct: Number(newTier.growth || 0), credit_pct: Number(newTier.credit || 0) }] });
          setNewTier({ label: "", growth: "", credit: "" });
        }}>
          <fieldset className="form-section">
            <legend>Add a tier</legend>
            <div className="form-grid">
              <div className="field span-2">
                <label htmlFor="inc-tier-name">Tier name <span className="req">*</span></label>
                <input id="inc-tier-name" value={newTier.label} onChange={(e) => setNewTier({ ...newTier, label: e.target.value })} placeholder="e.g. Platinum" />
              </div>
              <div className="field">
                <label htmlFor="inc-tier-growth">Growth from (%)</label>
                <input id="inc-tier-growth" type="number" step="any" value={newTier.growth} onChange={(e) => setNewTier({ ...newTier, growth: e.target.value })} />
              </div>
              <div className="field">
                <label htmlFor="inc-tier-credit">Credit (% of revenue)</label>
                <input id="inc-tier-credit" type="number" min={0} max={100} step="any" value={newTier.credit} aria-invalid={tierBad || undefined}
                  onChange={(e) => setNewTier({ ...newTier, credit: e.target.value })} />
                {tierBad && <small className="field-error">Use a share between 0 and 100.</small>}
              </div>
            </div>
            <div className="form-actions"><button type="submit" className="secondary" disabled={!keyOf(newTier.label)}>Add tier</button></div>
          </fieldset>
        </form>
        <div className="form-actions">
          <button onClick={() => void run(async () => { const out = await api.put<Settings>("/v1/incentive-settings", s); setSt(out); setPeriod(periodNow(out.period_kind)); }, "Rules saved.")}>Save rules</button>
        </div>
      </div>
    </div>
  );
}
