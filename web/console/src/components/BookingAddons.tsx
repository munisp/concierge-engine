import { useState } from "react";
import { api } from "../api";
import { money } from "../types";
import { fmtDateTime } from "../time";
import PagedTable from "./PagedTable";

// DDPortugal CON-04: add an experience to a confirmed booking. The price goes on the booking (and the partner's
// open statement when it is billed to a desk); the supplier's cost goes on the booking's costs.
type Exp = { id: string; name: string; supplier_name?: string; price_minor: number; currency: string; duration_minutes: number; capacity: number };
type Slot = { at: string; time: string; left: number; bookable: boolean; why?: string };
type Booked = { id: string; experience_name?: string; slot_at: string; guests: number; status: string; price_minor: number; currency: string };
type Addons = { booked: Booked[]; offers: { experience: Exp; slots: Slot[] }[] };

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

export default function BookingAddons({ bookingID, onError }: { bookingID: string; onError: (m: string) => void }) {
  const [open, setOpen] = useState(false);
  const [data, setData] = useState<Addons | null>(null);
  const [guests, setGuests] = useState<Record<string, number>>({});
  const [busy, setBusy] = useState(false);
  const load = async () => { try { setData(await api.get<Addons>(`/v1/bookings/${bookingID}/addons`)); } catch (e) { onError(msg(e)); } };
  if (!open) return <button className="secondary small" onClick={() => { setOpen(true); void load(); }}>Experiences</button>;
  async function add(expID: string, slot: Slot) {
    setBusy(true);
    try {
      await api.post(`/v1/bookings/${bookingID}/addons`, { experience_id: expID, slot_at: Math.round(new Date(slot.at).getTime() / 1000), guests: guests[expID] ?? 1 });
      await load();
    } catch (e) { onError(msg(e)); } finally { setBusy(false); }
  }
  async function remove(id: string) {
    setBusy(true);
    try { await api.del(`/v1/bookings/${bookingID}/addons/${id}`); await load(); } catch (e) { onError(msg(e)); } finally { setBusy(false); }
  }
  const booked = (data?.booked ?? []).filter((b) => b.status === "BOOKED");
  return (
    <div className="card" style={{ marginTop: 8 }}>
      <div className="row" style={{ justifyContent: "space-between" }}>
        <strong>Experiences with this booking</strong>
        <button className="secondary small" onClick={() => setOpen(false)}>Close</button>
      </div>
      {!data && <p className="muted">Loading…</p>}
      {booked.length > 0 && (
        <PagedTable>
          <thead><tr><th>Experience</th><th>When</th><th>Guests</th><th>Price</th><th /></tr></thead>
          <tbody>{booked.map((b) => (
            <tr key={b.id}><td>{b.experience_name}</td><td>{fmtDateTime(b.slot_at)}</td><td>{b.guests}</td><td>{money(b.price_minor, b.currency)}</td>
              <td><button className="secondary small" disabled={busy} onClick={() => void remove(b.id)}>Remove</button></td></tr>
          ))}</tbody>
        </PagedTable>
      )}
      {data && data.offers.length === 0 && <p className="muted">No experiences run on this day.</p>}
      {data?.offers.map(({ experience: e, slots }) => (
        <div key={e.id} style={{ marginTop: 8 }}>
          <p><strong>{e.name}</strong> <span className="muted">· {e.supplier_name} · {money(e.price_minor, e.currency)} per guest · {e.duration_minutes} min</span></p>
          <div className="form-grid">
            <div className="field">
              <label htmlFor={`ad-${bookingID}-${e.id}`}>Guests</label>
              <input id={`ad-${bookingID}-${e.id}`} type="number" min={1} max={e.capacity} value={guests[e.id] ?? 1}
                onChange={(ev) => setGuests({ ...guests, [e.id]: Math.max(1, Number(ev.target.value) || 1) })} />
              <small className="hint">Up to {e.capacity} per start.</small>
            </div>
          </div>
          <div className="form-actions" role="group" aria-label={`Start times for ${e.name}`}>
            {slots.map((s) => (
              <button type="button" key={s.at} className="secondary small" disabled={busy || !s.bookable || s.left < (guests[e.id] ?? 1)} title={s.why}
                onClick={() => void add(e.id, s)}>{s.time} · {s.bookable ? `${s.left} left` : s.why}</button>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}
