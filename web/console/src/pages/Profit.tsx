import { useEffect, useState } from "react";
import { api, askChangeReason, errStatus } from "../api";
import { money } from "../types";
import ExportCSV from "../components/ExportCSV";
import PagedTable from "../components/PagedTable";

// DDPortugal Release 2: contribution by channel, partner, vehicle, chauffeur or service, and the settings
// that decide how it is worked out. Owner only (the server checks).
type Row = { key: string; label: string; currency: string; bookings: number; revenue_minor: number; costs_minor: number;
  contribution_minor: number; overhead_minor: number; net_minor: number; margin_pct: number };
type Report = { rows: Row[]; totals: Row[]; formula: string };
type CostCategory = { key: string; label: string; counts: boolean };
type ExtraRate = { key: string; label: string; unit: string; unit_minor: number; free_units?: number; at_cost?: boolean };
type Settings = { cost_categories: CostCategory[]; extra_rates: ExtraRate[]; chauffeur_pay_pct?: number; skip_partner_payouts?: boolean;
  overhead: { method: string; amount_minor?: number; pct?: number } };

const GROUPS: [string, string][] = [["channel", "Channel"], ["partner", "Partner"], ["vehicle", "Vehicle"], ["chauffeur", "Chauffeur"], ["service", "Service"]];
const day = (d: Date) => d.toISOString().slice(0, 10);
const toMinor = (v: string) => Math.round(Number(v.replace(",", ".") || "0") * 100);
const fromMinor = (m?: number) => ((m ?? 0) / 100).toFixed(2);
const keyOf = (label: string) => label.toLowerCase().normalize("NFD").replace(/[^a-z0-9]+/g, "_").replace(/^_|_$/g, "").slice(0, 30);

export default function Profit() {
  const [group, setGroup] = useState("channel");
  const [from, setFrom] = useState(day(new Date(Date.now() - 30 * 86400e3)));
  const [to, setTo] = useState(day(new Date()));
  const [rep, setRep] = useState<Report | null>(null);
  const [err, setErr] = useState("");

  useEffect(() => {
    setErr("");
    api.get<Report>(`/v1/profit/report?group=${group}&from=${from}&to=${to}`).then(setRep).catch((e) => {
      setRep(null);
      setErr(errStatus(e) === 403 ? "Only the business owner can see profit figures." : String(e));
    });
  }, [group, from, to]);

  return (
    <div className="page">
      <h1>Profit</h1>
      <div className="card">
        <div className="row" style={{ gap: 8, alignItems: "flex-end", flexWrap: "wrap" }}>
          <label htmlFor="pf-group">Group by
            <select id="pf-group" value={group} onChange={(e) => setGroup(e.target.value)}>
              {GROUPS.map(([k, l]) => <option key={k} value={k}>{l}</option>)}
            </select>
          </label>
          <label>Pick-ups from<input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></label>
          <label>to<input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></label>
          <ExportCSV list={`profit?from=${from}&to=${to}`} label="Export bookings (CSV)" />
          <ExportCSV list="costs" label="Export costs & extras (CSV)" />
        </div>
        {err && <p className="error">{err}</p>}
        {rep && (
          <>
            <PagedTable style={{ marginTop: 8 }}>
              <thead><tr><th>{GROUPS.find(([k]) => k === group)?.[1]}</th><th>Bookings</th><th>Revenue</th><th>Direct costs</th>
                <th>Contribution</th><th>Margin</th><th>Overhead</th><th>Net</th></tr></thead>
              <tbody>
                {rep.rows.length === 0 && <tr><td colSpan={8} className="muted">No bookings with a pick-up in this period.</td></tr>}
                {[...rep.rows, ...rep.totals].map((r) => (
                  <tr key={r.key + r.currency} style={r.key === "total" ? { fontWeight: 600 } : undefined}>
                    <td>{r.label}</td><td>{r.bookings}</td><td>{money(r.revenue_minor, r.currency)}</td><td>{money(r.costs_minor, r.currency)}</td>
                    <td>{money(r.contribution_minor, r.currency)}</td><td>{r.margin_pct}%</td><td>{money(r.overhead_minor, r.currency)}</td>
                    <td>{money(r.net_minor, r.currency)}</td>
                  </tr>
                ))}
              </tbody>
            </PagedTable>
            <p className="muted">{rep.formula}</p>
          </>
        )}
      </div>
      {!err.startsWith("Only") && <ProfitSettingsCard />}
    </div>
  );
}

function ProfitSettingsCard() {
  const [s, setS] = useState<Settings | null>(null);
  const [msg, setMsg] = useState("");
  const [newCost, setNewCost] = useState("");
  const [newExtra, setNewExtra] = useState("");
  useEffect(() => { api.get<Settings>("/v1/profit-settings").then(setS).catch((e) => setMsg(String(e))); }, []);
  if (!s) return msg ? <p className="error">{msg}</p> : null;
  const setCost = (i: number, p: Partial<CostCategory>) => setS({ ...s, cost_categories: s.cost_categories.map((c, j) => (j === i ? { ...c, ...p } : c)) });
  const setExtra = (i: number, p: Partial<ExtraRate>) => setS({ ...s, extra_rates: s.extra_rates.map((c, j) => (j === i ? { ...c, ...p } : c)) });

  async function save() {
    const reason = askChangeReason("the extras prices and the profit formula");
    if (reason === null) return;
    try {
      setS(await api.put<Settings>("/v1/profit-settings", s, reason));
      setMsg("Saved.");
    } catch (e) {
      const m = String(e).match(/"message":"([^"]+)"/);
      setMsg(m ? m[1].replace(/^validation: /, "") : String(e));
    }
  }

  return (
    <div className="card">
      <h2>How profit is worked out</h2>
      <h3>Direct costs</h3>
      <p className="muted">Staff record these on each booking (dispatch board → Costs & extras). Untick a kind to keep it on record but out of the contribution.</p>
      <PagedTable>
        <thead><tr><th>Kind</th><th>Counts</th><th /></tr></thead>
        <tbody>{s.cost_categories.map((c, i) => (
          <tr key={c.key}>
            <td><input aria-label="Cost kind" value={c.label} onChange={(e) => setCost(i, { label: e.target.value })} /></td>
            <td><input type="checkbox" checked={c.counts} onChange={(e) => setCost(i, { counts: e.target.checked })} /></td>
            <td><button className="secondary small" onClick={() => setS({ ...s, cost_categories: s.cost_categories.filter((_, j) => j !== i) })}>Remove</button></td>
          </tr>
        ))}</tbody>
      </PagedTable>
      <div className="row" style={{ gap: 6 }}>
        <input aria-label="New cost kind" value={newCost} onChange={(e) => setNewCost(e.target.value)} placeholder="New cost kind, e.g. Cleaning" />
        <button className="secondary small" disabled={!keyOf(newCost)} onClick={() => {
          setS({ ...s, cost_categories: [...s.cost_categories, { key: keyOf(newCost), label: newCost.trim(), counts: true }] }); setNewCost("");
        }}>Add</button>
      </div>
      <form className="form" onSubmit={(e) => e.preventDefault()}>
        <div className="form-grid">
          <div className="field">
            <label htmlFor="pf-chauffeur-pct">Own chauffeurs' share of the fare (%)</label>
            <input id="pf-chauffeur-pct" type="number" min={0} max={100} step={1} value={s.chauffeur_pay_pct ?? 0}
              aria-invalid={(s.chauffeur_pay_pct ?? 0) < 0 || (s.chauffeur_pay_pct ?? 0) > 100 || undefined}
              onChange={(e) => setS({ ...s, chauffeur_pay_pct: Number(e.target.value) })} />
            {((s.chauffeur_pay_pct ?? 0) < 0 || (s.chauffeur_pay_pct ?? 0) > 100)
              ? <small className="field-error">Use a share between 0 and 100.</small>
              : <small className="hint">0 means chauffeur pay is typed in by hand on each booking.</small>}
          </div>
          <div className="field">
            <label className="desk-check" htmlFor="pf-partner-payouts">
              <input id="pf-partner-payouts" type="checkbox" checked={!s.skip_partner_payouts} onChange={(e) => setS({ ...s, skip_partner_payouts: !e.target.checked })} />
              Count partner payouts as costs
            </label>
            <small className="hint">Commission, and payment to a partner who drove.</small>
          </div>
        </div>
      </form>

      <h3>Extras charged to the client</h3>
      <p className="muted">Prices include VAT, like the fare. "At cost" extras (tolls, parking) are charged at what was paid.</p>
      <PagedTable>
        <thead><tr><th>Extra</th><th>Unit</th><th>Price per unit</th><th>Free units</th><th>At cost</th><th /></tr></thead>
        <tbody>{s.extra_rates.map((x, i) => (
          <tr key={x.key}>
            <td><input aria-label="Extra" value={x.label} onChange={(e) => setExtra(i, { label: e.target.value })} /></td>
            <td>
              <select value={x.unit} onChange={(e) => setExtra(i, { unit: e.target.value })}>
                <option value="minute">minute</option><option value="hour">hour</option><option value="km">km</option><option value="each">each</option>
              </select>
            </td>
            <td><input inputMode="decimal" disabled={x.at_cost} defaultValue={fromMinor(x.unit_minor)} onBlur={(e) => setExtra(i, { unit_minor: toMinor(e.target.value) })} style={{ width: 80 }} /></td>
            <td><input type="number" min={0} disabled={x.at_cost} value={x.free_units ?? 0} onChange={(e) => setExtra(i, { free_units: Number(e.target.value) })} style={{ width: 70 }} /></td>
            <td><input type="checkbox" checked={!!x.at_cost} onChange={(e) => setExtra(i, { at_cost: e.target.checked })} /></td>
            <td><button className="secondary small" onClick={() => setS({ ...s, extra_rates: s.extra_rates.filter((_, j) => j !== i) })}>Remove</button></td>
          </tr>
        ))}</tbody>
      </PagedTable>
      <div className="row" style={{ gap: 6 }}>
        <input aria-label="New extra" value={newExtra} onChange={(e) => setNewExtra(e.target.value)} placeholder="New extra, e.g. Child seat" />
        <button className="secondary small" disabled={!keyOf(newExtra)} onClick={() => {
          setS({ ...s, extra_rates: [...s.extra_rates, { key: keyOf(newExtra), label: newExtra.trim(), unit: "each", unit_minor: 0 }] }); setNewExtra("");
        }}>Add</button>
      </div>

      <h3>Overhead</h3>
      <form className="form" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <div className="form-grid">
          <div className="field">
            <label htmlFor="pf-overhead">Share fixed costs</label>
            <select id="pf-overhead" value={s.overhead.method} onChange={(e) => setS({ ...s, overhead: { method: e.target.value } })}>
              <option value="none">Not shared</option>
              <option value="per_booking">A fixed amount per booking</option>
              <option value="pct_revenue">A share of revenue</option>
              <option value="per_hour">An amount per service hour</option>
            </select>
          </div>
          {(s.overhead.method === "per_booking" || s.overhead.method === "per_hour") && (
            <div className="field">
              <label htmlFor="pf-overhead-amount">Amount <span className="req">*</span></label>
              <input id="pf-overhead-amount" inputMode="decimal" defaultValue={fromMinor(s.overhead.amount_minor)}
                onBlur={(e) => setS({ ...s, overhead: { ...s.overhead, amount_minor: toMinor(e.target.value) } })} />
              <small className="hint">{s.overhead.method === "per_hour" ? "Per service hour." : "Per booking."}</small>
            </div>
          )}
          {s.overhead.method === "pct_revenue" && (
            <div className="field">
              <label htmlFor="pf-overhead-pct">Share of revenue (%) <span className="req">*</span></label>
              <input id="pf-overhead-pct" type="number" min={0} max={100} value={s.overhead.pct ?? 0}
                aria-invalid={(s.overhead.pct ?? 0) < 0 || (s.overhead.pct ?? 0) > 100 || undefined}
                onChange={(e) => setS({ ...s, overhead: { ...s.overhead, pct: Number(e.target.value) } })} />
              {((s.overhead.pct ?? 0) < 0 || (s.overhead.pct ?? 0) > 100) && <small className="field-error">Use a share between 0 and 100.</small>}
            </div>
          )}
        </div>
        <div className="form-actions">
          <button type="submit">Save</button>
          {msg && <span className="muted" role="status">{msg}</span>}
        </div>
      </form>
    </div>
  );
}
