import { useEffect, useState } from "react";
import { api } from "../api";
import { money } from "../types";
import PagedTable from "../components/PagedTable";

// DDPortugal CON-01..03: suppliers and their terms, the experiences they run, and what each one earns.
type Partner = { id: string; name: string };
type Terms = { partner_id: string; partner_name?: string; commission_pct: number; payment_days: number; cancellation_terms?: string;
  contact_name?: string; contact_phone?: string; contact_email?: string; notes?: string };
type Exp = { id?: string; supplier_id: string; supplier_name?: string; name: string; description?: string; price_minor: number; cost_minor: number;
  currency: string; weekdays: number[]; start_times: string[]; duration_minutes: number; capacity: number; lead_hours: number; addon_for?: string[]; active: boolean };
type Row = { key: string; label: string; currency: string; bookings: number; guests: number; cancelled: number; revenue_minor: number; cost_minor: number; margin_minor: number };
type Report = { experiences: Row[]; suppliers: Row[] };

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const blankExp = (sup = ""): Exp => ({ supplier_id: sup, name: "", price_minor: 0, cost_minor: 0, currency: "", weekdays: [], start_times: ["10:00"],
  duration_minutes: 120, capacity: 8, lead_hours: 24, active: true });
const toMinor = (v: string) => Math.round(Number(v || 0) * 100);
const iso = (d: Date) => d.toLocaleDateString("en-CA");

function ReportTable({ title, rows }: { title: string; rows: Row[] }) {
  return (
    <>
      <h3>{title}</h3>
      <PagedTable>
        <thead><tr><th>Name</th><th>Bookings</th><th>Guests</th><th>Removed</th><th>Revenue</th><th>Supplier cost</th><th>Margin</th></tr></thead>
        <tbody>
          {rows.length === 0 && <tr><td colSpan={7} className="muted">Nothing booked in this period.</td></tr>}
          {rows.map((r) => (
            <tr key={r.key + r.currency}><td>{r.label || "—"}</td><td>{r.bookings}</td><td>{r.guests}</td><td>{r.cancelled}</td>
              <td>{money(r.revenue_minor, r.currency)}</td><td>{money(r.cost_minor, r.currency)}</td><td><strong>{money(r.margin_minor, r.currency)}</strong></td></tr>
          ))}
        </tbody>
      </PagedTable>
    </>
  );
}

export default function Experiences() {
  const [partners, setPartners] = useState<Partner[]>([]);
  const [terms, setTerms] = useState<Terms[]>([]);
  const [exps, setExps] = useState<Exp[]>([]);
  const [edit, setEdit] = useState<Terms | null>(null);
  const [draft, setDraft] = useState<Exp | null>(null);
  const [price, setPrice] = useState(""); const [cost, setCost] = useState("");
  const [from, setFrom] = useState(iso(new Date(Date.now() - 30 * 864e5)));
  const [to, setTo] = useState(iso(new Date(Date.now() + 90 * 864e5)));
  const [rep, setRep] = useState<Report | null>(null);
  const [err, setErr] = useState(""); const [done, setDone] = useState("");
  const load = () => {
    api.get<Partner[]>("/v1/partners").then((l) => setPartners(Array.isArray(l) ? l : [])).catch((e) => setErr(msg(e)));
    api.get<Terms[]>("/v1/suppliers").then((l) => setTerms(l ?? [])).catch((e) => setErr(msg(e)));
    api.get<Exp[]>("/v1/experiences").then((l) => setExps(l ?? [])).catch((e) => setErr(msg(e)));
  };
  useEffect(load, []);
  useEffect(() => { api.get<Report>(`/v1/reports/experiences?from=${from}&to=${to}`).then(setRep).catch(() => setRep(null)); }, [from, to, exps]);
  async function saveTerms() {
    if (!edit) return;
    setErr(""); setDone("");
    try { await api.put(`/v1/suppliers/${edit.partner_id}/terms`, edit); setEdit(null); setDone("Supplier terms saved."); load(); } catch (e) { setErr(msg(e)); }
  }
  async function saveExp() {
    if (!draft) return;
    setErr(""); setDone("");
    const body = { ...draft, price_minor: toMinor(price), cost_minor: toMinor(cost) };
    try {
      if (draft.id) await api.put(`/v1/experiences/${draft.id}`, body); else await api.post("/v1/experiences", body);
      setDraft(null); setDone("Experience saved."); load();
    } catch (e) { setErr(msg(e)); }
  }
  const openExp = (e: Exp) => { setDraft(e); setPrice(e.price_minor ? (e.price_minor / 100).toFixed(2) : ""); setCost(e.cost_minor ? (e.cost_minor / 100).toFixed(2) : ""); };
  const setT = (p: Partial<Terms>) => edit && setEdit({ ...edit, ...p });
  const setD = (p: Partial<Exp>) => draft && setDraft({ ...draft, ...p });
  return (
    <div className="page">
      <h1>Experiences</h1>
      <p className="muted">Suppliers who run experiences (tours, tastings, boat trips), what they run and when, and what each one earns. Add an experience to a booking from the Dispatch board.</p>
      {err && <p className="error">{err}</p>}
      {done && <p className="muted">{done}</p>}

      <div className="card">
        <h2>Suppliers</h2>
        <PagedTable>
          <thead><tr><th>Supplier</th><th>Our commission</th><th>We pay after</th><th>Cancellation terms</th><th>Contact</th><th /></tr></thead>
          <tbody>
            {terms.length === 0 && <tr><td colSpan={6} className="muted">No supplier terms yet. Pick a partner below to add them.</td></tr>}
            {terms.map((t) => (
              <tr key={t.partner_id}><td>{t.partner_name}</td><td>{t.commission_pct}%</td><td>{t.payment_days} days</td>
                <td>{t.cancellation_terms || "—"}</td><td>{[t.contact_name, t.contact_phone, t.contact_email].filter(Boolean).join(" · ") || "—"}</td>
                <td><button className="secondary small" onClick={() => setEdit(t)}>Change</button></td></tr>
            ))}
          </tbody>
        </PagedTable>
        {!edit && (
          <label>Add terms for <select value="" onChange={(e) => {
            const p = partners.find((x) => x.id === e.target.value);
            if (p) setEdit(terms.find((t) => t.partner_id === p.id) ?? { partner_id: p.id, partner_name: p.name, commission_pct: 0, payment_days: 30 });
          }}>
            <option value="">Choose a partner</option>
            {partners.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select></label>
        )}
        {edit && (
          <div className="card">
            <h3>{edit.partner_name}</h3>
            <div className="row" style={{ gap: 8, flexWrap: "wrap" }}>
              <label>Our commission (%) <input type="number" min={0} max={100} value={edit.commission_pct} onChange={(e) => setT({ commission_pct: Number(e.target.value) })} style={{ width: 80 }} /></label>
              <label>We pay after (days) <input type="number" min={0} max={365} value={edit.payment_days} onChange={(e) => setT({ payment_days: Number(e.target.value) })} style={{ width: 80 }} /></label>
              <label>Contact name <input value={edit.contact_name ?? ""} onChange={(e) => setT({ contact_name: e.target.value })} /></label>
              <label>Contact phone <input value={edit.contact_phone ?? ""} onChange={(e) => setT({ contact_phone: e.target.value })} /></label>
              <label>Contact e-mail <input value={edit.contact_email ?? ""} onChange={(e) => setT({ contact_email: e.target.value })} /></label>
            </div>
            <label>Cancellation terms <textarea value={edit.cancellation_terms ?? ""} onChange={(e) => setT({ cancellation_terms: e.target.value })} rows={2} /></label>
            <label>Notes <textarea value={edit.notes ?? ""} onChange={(e) => setT({ notes: e.target.value })} rows={2} /></label>
            <button onClick={() => void saveTerms()}>Save terms</button>{" "}
            <button className="secondary" onClick={() => setEdit(null)}>Cancel</button>
          </div>
        )}
      </div>

      <div className="card">
        <h2>What they run</h2>
        <PagedTable>
          <thead><tr><th>Experience</th><th>Supplier</th><th>Price per guest</th><th>Supplier cost</th><th>Days</th><th>Starts</th><th>Places</th><th>On sale</th><th /></tr></thead>
          <tbody>
            {exps.length === 0 && <tr><td colSpan={9} className="muted">No experiences yet.</td></tr>}
            {exps.map((e) => (
              <tr key={e.id}><td>{e.name}</td><td>{e.supplier_name}</td><td>{money(e.price_minor, e.currency)}</td><td>{money(e.cost_minor, e.currency)}</td>
                <td>{e.weekdays.length ? e.weekdays.map((d) => DAYS[d]).join(", ") : "Every day"}</td><td>{e.start_times.join(", ")}</td>
                <td>{e.capacity}</td><td>{e.active ? "Yes" : "No"}</td>
                <td><button className="secondary small" onClick={() => openExp(e)}>Change</button></td></tr>
            ))}
          </tbody>
        </PagedTable>
        {!draft && <button className="secondary" disabled={partners.length === 0} onClick={() => openExp(blankExp(terms[0]?.partner_id ?? partners[0]?.id ?? ""))}>Add an experience</button>}
        {draft && (
          <div className="card">
            <div className="row" style={{ gap: 8, flexWrap: "wrap" }}>
              <label>Name <input value={draft.name} onChange={(e) => setD({ name: e.target.value })} placeholder="e.g. Sintra palaces half-day tour" /></label>
              <label>Supplier <select value={draft.supplier_id} onChange={(e) => setD({ supplier_id: e.target.value })}>
                {partners.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
              </select></label>
              <label>Price per guest <input type="number" min={0} step="0.01" value={price} onChange={(e) => setPrice(e.target.value)} style={{ width: 100 }} /></label>
              <label>Supplier cost per guest <input type="number" min={0} step="0.01" value={cost} onChange={(e) => setCost(e.target.value)} style={{ width: 100 }} /></label>
              <label>Currency <input value={draft.currency} onChange={(e) => setD({ currency: e.target.value.toUpperCase() })} placeholder="EUR" style={{ width: 70 }} /></label>
              <label>Start times <input value={draft.start_times.join(", ")} onChange={(e) => setD({ start_times: e.target.value.split(/[\s,]+/).filter(Boolean) })} placeholder="10:00, 15:00" /></label>
              <label>Lasts (minutes) <input type="number" min={15} max={1440} value={draft.duration_minutes} onChange={(e) => setD({ duration_minutes: Number(e.target.value) })} style={{ width: 80 }} /></label>
              <label>Places per start <input type="number" min={1} max={500} value={draft.capacity} onChange={(e) => setD({ capacity: Number(e.target.value) })} style={{ width: 80 }} /></label>
              <label>Notice needed (hours) <input type="number" min={0} max={720} value={draft.lead_hours} onChange={(e) => setD({ lead_hours: Number(e.target.value) })} style={{ width: 80 }} /></label>
            </div>
            <fieldset><legend>Days it runs (none ticked = every day)</legend>
              {DAYS.map((d, i) => (
                <label key={d} className="desk-check"><input type="checkbox" checked={draft.weekdays.includes(i)}
                  onChange={(e) => setD({ weekdays: e.target.checked ? [...draft.weekdays, i] : draft.weekdays.filter((x) => x !== i) })} /> {d}</label>
              ))}
            </fieldset>
            <label>Description <textarea value={draft.description ?? ""} onChange={(e) => setD({ description: e.target.value })} rows={2} /></label>
            <label className="desk-check"><input type="checkbox" checked={draft.active} onChange={(e) => setD({ active: e.target.checked })} /> On sale</label>
            <p><button onClick={() => void saveExp()}>Save experience</button>{" "}
              <button className="secondary" onClick={() => setDraft(null)}>Cancel</button></p>
          </div>
        )}
      </div>

      <div className="card">
        <h2>What they earn</h2>
        <div className="row" style={{ gap: 8 }}>
          <label>From <input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></label>
          <label>To <input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></label>
        </div>
        <p className="muted">Counted by the day the experience takes place.</p>
        <ReportTable title="By experience" rows={rep?.experiences ?? []} />
        <ReportTable title="By supplier" rows={rep?.suppliers ?? []} />
      </div>
    </div>
  );
}
