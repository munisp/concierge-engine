import { useState } from "react";
import { api } from "../api";
import { fmtDateTime } from "../time";
import PagedTable from "./PagedTable";
import { newestFirst } from "../lists";

// DDPortugal BKG-03: change a confirmed booking with a reason; every change is kept (who, when, why, before
// and after) and the guest and partner get the "booking updated" e-mail. The price is changed separately.
type Item = { pickup_at: number; pickup_address: string; dropoff_address?: string; passengers: number; vehicle_class?: string;
  hours?: number; notes?: string; flight_number?: string; client_reference?: string; child_seat?: string;
  billing_name?: string; billing_email?: string; payment_method?: string };
type Change = { field: string; before: string; after: string };
type Amendment = { id: string; actor: string; reason: string; changes: Change[]; created_at: string };
type Details = { details?: Item; amendments: Amendment[] };

const LABEL: Record<string, string> = {
  pickup_at: "Pick-up time", pickup_address: "Pick-up", dropoff_address: "Drop-off", passengers: "Passengers",
  vehicle_class: "Vehicle type", hours: "Hours", notes: "Notes", flight_number: "Flight", client_reference: "Client reference",
  child_seat: "Child seat", billing_name: "Billing contact", billing_email: "Billing e-mail", payment_method: "Payment method",
};
const TEXT = ["pickup_address", "dropoff_address", "vehicle_class", "flight_number", "client_reference", "child_seat",
  "billing_name", "billing_email", "payment_method", "notes"] as const;

const toLocal = (u: number) => {
  if (!u) return "";
  const d = new Date(u * 1000);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
};

export default function ChangeBooking({ bookingID, onError, onSaved }: { bookingID: string; onError: (m: string) => void; onSaved?: () => void }) {
  const [open, setOpen] = useState(false);
  const [data, setData] = useState<Details | null>(null);
  const [form, setForm] = useState<Record<string, string>>({});
  const [reason, setReason] = useState("");
  const [msg, setMsg] = useState("");
  const [busy, setBusy] = useState(false);
  const be = (form.billing_email ?? "").trim();
  const emailBad = be !== "" && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(be);

  const load = async () => {
    try {
      const d = await api.get<Details>(`/v1/bookings/${bookingID}/amendments`);
      setData(d);
      const it = d.details;
      if (it) {
        const f: Record<string, string> = { pickup_at: toLocal(it.pickup_at), passengers: String(it.passengers || ""), hours: String(it.hours || "") };
        for (const k of TEXT) f[k] = String(it[k] ?? "");
        setForm(f);
      }
    } catch (e) { onError(String(e)); }
  };

  async function save() {
    const it = data?.details;
    if (!it) return;
    const body: Record<string, unknown> = { reason };
    for (const k of TEXT) if ((form[k] ?? "") !== String(it[k] ?? "")) body[k] = form[k];
    if (form.pickup_at && form.pickup_at !== toLocal(it.pickup_at)) body.pickup_at = Math.floor(new Date(form.pickup_at).getTime() / 1000);
    if (form.passengers && Number(form.passengers) !== it.passengers) body.passengers = Number(form.passengers);
    if ((form.hours || "") !== String(it.hours || "")) body.hours = Number(form.hours || 0);
    setBusy(true); setMsg("");
    try {
      const res = await api.post<{ warnings?: string[] }>(`/v1/bookings/${bookingID}/amend`, body);
      setReason("");
      setMsg(["Saved. The guest and the partner get the updated details by e-mail (if guest e-mails are on).", ...(res.warnings ?? [])].join(" "));
      await load();
      onSaved?.();
    } catch (e) { onError(String(e)); } finally { setBusy(false); }
  }

  if (!open) return <button className="secondary small" onClick={() => { setOpen(true); void load(); }}>Change booking</button>;
  return (
    <div className="card" style={{ marginTop: 8 }}>
      <div className="row" style={{ justifyContent: "space-between" }}>
        <strong>Change booking</strong>
        <button className="secondary small" onClick={() => setOpen(false)}>Close</button>
      </div>
      {!data?.details ? <p className="muted">Loading…</p> : (
        <>
          <form className="form" onSubmit={(e) => { e.preventDefault(); if (!busy && reason.trim() && !emailBad) void save(); }} noValidate>
            <fieldset className="form-section">
              <legend>Trip</legend>
              <div className="form-grid">
                <div className="field"><label htmlFor={`cb-${bookingID}-pickup_at`}>{LABEL.pickup_at}</label><input id={`cb-${bookingID}-pickup_at`} type="datetime-local" value={form.pickup_at ?? ""} onChange={(e) => setForm({ ...form, pickup_at: e.target.value })} /></div>
                <div className="field"><label htmlFor={`cb-${bookingID}-passengers`}>{LABEL.passengers}</label><input id={`cb-${bookingID}-passengers`} type="number" min={1} max={60} value={form.passengers ?? ""} onChange={(e) => setForm({ ...form, passengers: e.target.value })} /></div>
                <div className="field"><label htmlFor={`cb-${bookingID}-hours`}>{LABEL.hours}</label><input id={`cb-${bookingID}-hours`} type="number" min={0} max={72} value={form.hours ?? ""} onChange={(e) => setForm({ ...form, hours: e.target.value })} /></div>
                {TEXT.map((k) => (
                  <div key={k} className={"field" + (k === "notes" || k === "pickup_address" || k === "dropoff_address" ? " span-2" : "")}>
                    <label htmlFor={`cb-${bookingID}-${k}`}>{LABEL[k]}</label>
                    {k === "notes"
                      ? <textarea id={`cb-${bookingID}-${k}`} rows={2} value={form[k] ?? ""} onChange={(e) => setForm({ ...form, [k]: e.target.value })} />
                      : <input id={`cb-${bookingID}-${k}`} type={k === "billing_email" ? "email" : "text"} value={form[k] ?? ""}
                          aria-invalid={k === "billing_email" ? emailBad : undefined}
                          onChange={(e) => setForm({ ...form, [k]: e.target.value })} />}
                    {k === "billing_email" && emailBad && <small className="field-error">This does not look like an e-mail address.</small>}
                  </div>
                ))}
              </div>
            </fieldset>
            <div className="field span-2">
              <label htmlFor={`cb-${bookingID}-reason`}>Reason for the change (kept in the history) <span className="req">*</span></label>
              <input id={`cb-${bookingID}-reason`} required value={reason} onChange={(e) => setReason(e.target.value)} placeholder="e.g. the guest's flight moved" />
              <small className="hint">This doesn't change the price. To charge the client for something extra, use Costs & extras on the booking.</small>
            </div>
            <div className="form-actions">
              <button type="submit" disabled={busy || !reason.trim() || emailBad}>{busy ? "Saving…" : "Save changes"}</button>
              <button type="button" className="secondary" onClick={() => setOpen(false)}>Cancel</button>
            </div>
            {msg && <p className="muted" role="status">{msg}</p>}
          </form>
        </>
      )}
      {data && data.amendments.length > 0 && (
        <PagedTable style={{ marginTop: 8 }}>
          <thead><tr><th>When</th><th>Who</th><th>Why</th><th>What changed</th></tr></thead>
          <tbody>{newestFirst(data.amendments).map((a) => (
            <tr key={a.id}>
              <td>{fmtDateTime(a.created_at)}</td>
              <td>{a.actor}</td>
              <td>{a.reason}</td>
              <td>{a.changes.map((c) => <div key={c.field}>{LABEL[c.field] ?? c.field}: {c.before || "—"} → {c.after || "—"}</div>)}</td>
            </tr>
          ))}</tbody>
        </PagedTable>
      )}
    </div>
  );
}
