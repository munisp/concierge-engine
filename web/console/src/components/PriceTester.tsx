import { useState } from "react";
import { api } from "../api";
import { money } from "../types";
import { zonedInputToMs } from "../time";
import PagedTable from "./PagedTable";

// DDPortugal BKG-05: try a price the way a real booking would be priced, without saving anything.
type Result = { service?: string; km?: number; lines: { description: string; amount_minor: number }[]; total_minor: number;
  tax_minor: number; deposit_minor: number; currency: string; instant: boolean; notes: string[] };

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

export default function PriceTester({ services, partners }: { services: { id: string; name: string; vertical: string }[]; partners: { id: string; name: string }[] }) {
  const [svc, setSvc] = useState("");
  const [partner, setPartner] = useState("");
  const [pickup, setPickup] = useState("");
  const [dropoff, setDropoff] = useState("");
  const [km, setKm] = useState("");
  const [hours, setHours] = useState("");
  const [pax, setPax] = useState("2");
  const [when, setWhen] = useState("");
  const [res, setRes] = useState<Result | null>(null);
  const [err, setErr] = useState("");
  const paxBad = pax !== "" && Number(pax) < 1;
  async function run() {
    setErr(""); setRes(null);
    const s = services.find((x) => x.id === svc);
    try {
      setRes(await api.post<Result>("/v1/pricing/try", {
        catalog_service_id: svc, vertical: s?.vertical ?? "", partner_id: partner, pickup, dropoff,
        km: Number(km || 0), hours: Number(hours || 0), passengers: Number(pax || 1),
        pickup_at: when ? Math.round(zonedInputToMs(when) / 1000) : 0,
      }));
    } catch (e) { setErr(msg(e)); }
  }
  return (
    <div className="card">
      <h2>Try a price</h2>
      <p className="muted">See what a guest or partner would be charged before you change a price. Nothing is saved.</p>
      <form className="form" onSubmit={(e) => { e.preventDefault(); if (svc && !paxBad) void run(); }}>
        <fieldset className="form-section">
          <legend>The booking</legend>
          <div className="form-grid">
            <div className="field">
              <label htmlFor="pt-service">Service <span className="req">*</span></label>
              <select id="pt-service" required value={svc} onChange={(e) => setSvc(e.target.value)}>
                <option value="">Pick a service</option>
                {services.map((s) => <option key={s.id} value={s.id}>{s.name.split("|")[0]}</option>)}
              </select>
            </div>
            <div className="field">
              <label htmlFor="pt-partner">Booked by</label>
              <select id="pt-partner" value={partner} onChange={(e) => setPartner(e.target.value)}>
                <option value="">A direct client</option>
                {partners.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
              </select>
            </div>
            <div className="field">
              <label htmlFor="pt-when">When</label>
              <input id="pt-when" type="datetime-local" value={when} onChange={(e) => setWhen(e.target.value)} />
              <small className="hint">Leave empty for now.</small>
            </div>
            <div className="field">
              <label htmlFor="pt-pax">Passengers</label>
              <input id="pt-pax" type="number" min={1} step={1} value={pax} aria-invalid={paxBad || undefined} onChange={(e) => setPax(e.target.value)} />
              {paxBad && <small className="field-error">At least 1 passenger.</small>}
            </div>
          </div>
        </fieldset>
        <fieldset className="form-section">
          <legend>The trip</legend>
          <div className="form-grid">
            <div className="field">
              <label htmlFor="pt-from">From</label>
              <input id="pt-from" value={pickup} onChange={(e) => setPickup(e.target.value)} placeholder="e.g. Lisbon Airport" />
            </div>
            <div className="field">
              <label htmlFor="pt-to">To</label>
              <input id="pt-to" value={dropoff} onChange={(e) => setDropoff(e.target.value)} placeholder="e.g. Cascais" />
            </div>
            <div className="field">
              <label htmlFor="pt-km">Distance (km)</label>
              <input id="pt-km" type="number" min={0} step="any" value={km} onChange={(e) => setKm(e.target.value)} />
              <small className="hint">Optional.</small>
            </div>
            <div className="field">
              <label htmlFor="pt-hours">Hours</label>
              <input id="pt-hours" type="number" min={0} step="any" value={hours} onChange={(e) => setHours(e.target.value)} />
              <small className="hint">For by-the-hour services.</small>
            </div>
          </div>
        </fieldset>
        <div className="form-actions"><button type="submit" disabled={!svc || paxBad}>Work out the price</button></div>
      </form>
      {err && <p className="error">{err}</p>}
      {res && (
        <>
          <PagedTable>
            <tbody>
              {res.lines.map((l, i) => <tr key={i}><td>{l.description}</td><td>{money(l.amount_minor, res.currency)}</td></tr>)}
              {res.tax_minor > 0 && <tr><td className="muted">of which tax</td><td className="muted">{money(res.tax_minor, res.currency)}</td></tr>}
              <tr><td><strong>Total</strong></td><td><strong>{money(res.total_minor, res.currency)}</strong></td></tr>
              {res.deposit_minor > 0 && <tr><td>Deposit to confirm</td><td>{money(res.deposit_minor, res.currency)}</td></tr>}
            </tbody>
          </PagedTable>
          {res.km ? <p className="muted">Distance used: {res.km.toFixed(1)} km.</p> : null}
          <p>{res.instant ? "A real booking like this would be priced straight away." : "A real booking like this would wait for someone to price it."}</p>
          {res.notes.length > 0 && <ul>{res.notes.map((n, i) => <li key={i} className="muted">{n}</li>)}</ul>}
        </>
      )}
    </div>
  );
}
