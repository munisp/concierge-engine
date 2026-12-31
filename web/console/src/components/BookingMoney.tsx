import { useBusinessCurrency } from "../currency";
import { useState } from "react";
import { api } from "../api";
import { money } from "../types";
import PagedTable from "./PagedTable";
import { newestFirst } from "../lists";

// DDPortugal Release 2: costs (fuel, tolls, a supplier...) and extras (waiting time, extra km...) on one booking,
// with its contribution when the signed-in user is the owner.
type Entry = { id: string; side: "cost" | "extra"; category: string; quantity?: number; unit_minor?: number; amount_minor: number;
  currency: string; note?: string; on_statement?: boolean };
type Rate = { key: string; label: string; unit: string; unit_minor: number; free_units?: number; at_cost?: boolean };
type Settings = { cost_categories: { key: string; label: string; counts: boolean }[]; extra_rates: Rate[] };
type CostLine = { category: string; label: string; amount_minor: number; counts: boolean; auto?: boolean };
type Profit = { currency: string; fare_minor: number; extras_minor: number; vat_minor: number; revenue_minor: number; costs: CostLine[];
  costs_minor: number; contribution_minor: number; overhead_minor: number; net_minor: number; margin_pct: number; notes?: string[] };

const UNIT: Record<string, string> = { minute: "minutes", hour: "hours", km: "km", each: "" };

export default function BookingMoney({ bookingID, onError }: { bookingID: string; onError: (m: string) => void }) {
  const biz = useBusinessCurrency();
  const [open, setOpen] = useState(false);
  const [rows, setRows] = useState<Entry[]>([]);
  const [st, setSt] = useState<Settings | null>(null);
  const [profit, setProfit] = useState<Profit | null>(null);
  const [side, setSide] = useState<"cost" | "extra">("cost");
  const [cat, setCat] = useState("");
  const [qty, setQty] = useState("");
  const [amount, setAmount] = useState("");
  const [note, setNote] = useState("");

  const load = () => {
    api.get<Entry[]>(`/v1/bookings/${bookingID}/money`).then(setRows).catch((e) => onError(String(e)));
    api.get<Profit>(`/v1/bookings/${bookingID}/profit`).then(setProfit).catch(() => setProfit(null)); // owner only
  };
  function start() {
    setOpen(true);
    load();
    if (!st) api.get<Settings>("/v1/profit-settings").then(setSt).catch((e) => onError(String(e)));
  }
  const kinds = side === "cost" ? (st?.cost_categories ?? []).map((c) => ({ key: c.key, label: c.label })) : (st?.extra_rates ?? []);
  const rate = side === "extra" ? st?.extra_rates.find((r) => r.key === cat) : undefined;
  const byQty = !!rate && !rate.at_cost && rate.unit_minor > 0;
  const amountBad = !byQty && amount.trim() !== "" && !Number.isFinite(Number(amount.replace(",", ".")));
  const canAdd = !!cat && (byQty ? !!qty : !!amount && !amountBad);
  const label = (e: Entry) => (e.side === "cost" ? st?.cost_categories.find((c) => c.key === e.category)?.label
    : st?.extra_rates.find((r) => r.key === e.category)?.label) ?? e.category;

  async function add() {
    try {
      await api.post(`/v1/bookings/${bookingID}/money`, {
        side, category: cat, note,
        quantity: qty ? Number(qty) : 0,
        amount_minor: byQty ? 0 : Math.round(Number(amount.replace(",", ".")) * 100),
      });
      setQty(""); setAmount(""); setNote("");
      load();
    } catch (e) {
      const m = String(e).match(/"message":"([^"]+)"/);
      onError(m ? m[1].replace(/^validation: /, "") : String(e));
    }
  }
  async function remove(e: Entry) {
    if (!window.confirm(`Remove ${label(e)} (${money(e.amount_minor, e.currency)})?`)) return;
    try { await api.del(`/v1/bookings/${bookingID}/money/${e.id}`); load(); } catch (err) { onError(String(err)); }
  }

  if (!open) return <button className="secondary small" onClick={start}>Costs & extras</button>;
  return (
    <div className="card" style={{ marginTop: 8 }}>
      <div className="row" style={{ justifyContent: "space-between" }}>
        <strong>Costs & extras</strong>
        <button className="secondary small" onClick={() => setOpen(false)}>Close</button>
      </div>
      {rows.length === 0 ? <p className="muted">Nothing recorded yet.</p> : (
        <PagedTable>
          <thead><tr><th>Type</th><th>What</th><th>Amount</th><th>Note</th><th /></tr></thead>
          <tbody>{newestFirst(rows).map((e) => (
            <tr key={e.id}>
              <td>{e.side === "cost" ? "Cost" : "Extra charged"}</td>
              <td>{label(e)}{e.quantity ? ` (${e.quantity} ${UNIT[st?.extra_rates.find((r) => r.key === e.category)?.unit ?? "each"] ?? ""})` : ""}</td>
              <td>{money(e.amount_minor, e.currency)}{e.on_statement ? " · on the partner's statement" : ""}</td>
              <td>{e.note}</td>
              <td><button className="secondary small" onClick={() => void remove(e)}>Remove</button></td>
            </tr>
          ))}</tbody>
        </PagedTable>
      )}
      <form className="form" style={{ marginTop: 8 }} onSubmit={(e) => { e.preventDefault(); if (canAdd) void add(); }} noValidate>
        <fieldset className="form-section">
          <legend>Add a cost or extra</legend>
          <div className="form-grid">
            <div className="field">
              <label htmlFor={`bm-${bookingID}-side`}>Type</label>
              <select id={`bm-${bookingID}-side`} value={side} onChange={(e) => { setSide(e.target.value as "cost" | "extra"); setCat(""); }}>
                <option value="cost">Cost (we paid)</option>
                <option value="extra">Extra (charge the client)</option>
              </select>
            </div>
            <div className="field">
              <label htmlFor={`bm-${bookingID}-cat`}>What <span className="req">*</span></label>
              <select id={`bm-${bookingID}-cat`} required value={cat} onChange={(e) => setCat(e.target.value)}>
                <option value="">Choose…</option>
                {kinds.map((k) => <option key={k.key} value={k.key}>{k.label}</option>)}
              </select>
            </div>
            {byQty ? (
              <div className="field">
                <label htmlFor={`bm-${bookingID}-qty`}>How many {UNIT[rate!.unit]} <span className="req">*</span></label>
                <input id={`bm-${bookingID}-qty`} type="number" min={0} required value={qty} onChange={(e) => setQty(e.target.value)} />
                {rate && <small className="hint">{money(rate.unit_minor, profit?.currency ?? rows[0]?.currency ?? biz)} per {rate.unit}
                  {rate.free_units ? `, the first ${rate.free_units} free` : ""}. Added to the partner's open statement when the booking is billed there.</small>}
              </div>
            ) : (
              <div className="field">
                <label htmlFor={`bm-${bookingID}-amount`}>Amount <span className="req">*</span></label>
                <input id={`bm-${bookingID}-amount`} inputMode="decimal" required value={amount} onChange={(e) => setAmount(e.target.value)} placeholder="0.00" aria-invalid={amountBad} />
                {amountBad && <small className="field-error">Enter an amount, e.g. 12.50.</small>}
              </div>
            )}
            <div className="field">
              <label htmlFor={`bm-${bookingID}-note`}>Note</label>
              <input id={`bm-${bookingID}-note`} value={note} onChange={(e) => setNote(e.target.value)} placeholder="optional" />
            </div>
          </div>
        </fieldset>
        <div className="form-actions"><button type="submit" className="small" disabled={!canAdd}>Add</button></div>
      </form>
      {profit && (
        <PagedTable style={{ marginTop: 8 }} pageSize={100}>
          <tbody>
            <tr><td>Fare (without VAT)</td><td>{money(profit.fare_minor, profit.currency)}</td></tr>
            <tr><td>Extras (without VAT)</td><td>{money(profit.extras_minor, profit.currency)}</td></tr>
            <tr><td><strong>Revenue</strong></td><td><strong>{money(profit.revenue_minor, profit.currency)}</strong></td></tr>
            {profit.costs.map((c, i) => (
              <tr key={i} className={c.counts ? "" : "muted"}>
                <td>− {c.label}{c.auto ? " (worked out)" : ""}{c.counts ? "" : " (not counted)"}</td>
                <td>{money(c.amount_minor, profit.currency)}</td>
              </tr>
            ))}
            <tr><td><strong>Contribution</strong> ({profit.margin_pct}%)</td><td><strong>{money(profit.contribution_minor, profit.currency)}</strong></td></tr>
            <tr><td>− Overhead share</td><td>{money(profit.overhead_minor, profit.currency)}</td></tr>
            <tr><td><strong>Net</strong></td><td><strong>{money(profit.net_minor, profit.currency)}</strong></td></tr>
          </tbody>
        </PagedTable>
      )}
      {profit?.notes?.map((n) => <p key={n} className="muted">{n}</p>)}
    </div>
  );
}
