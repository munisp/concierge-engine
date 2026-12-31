import { useEffect, useState } from "react";
import { api } from "../api";
import { money } from "../types";
import PagedTable from "../components/PagedTable";

// DDPortugal KPI-02 / KPI-05: enquiries to bookings by channel, and how long the team takes to price and confirm.
type Row = { channel: string; kind: string; leads: number; leads_converted: number; enquiries: number; quoted: number; quoted_auto: number;
  confirmed: number; cancelled: number; conversion_pct: number; median_minutes_to_quote: number; median_minutes_to_confirm: number;
  bookings_changed_by_hand: number; changes: number; revenue_minor: Record<string, number> };
type Report = { from: string; to: string; rows: Row[]; truncated?: boolean };

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const iso = (d: Date) => d.toLocaleDateString("en-CA");
const mins = (m: number) => (m <= 0 ? "—" : m < 90 ? `${Math.round(m)} min` : m < 2880 ? `${(m / 60).toFixed(1)} h` : `${(m / 1440).toFixed(1)} days`);

export default function ChannelReport() {
  const [from, setFrom] = useState(iso(new Date(Date.now() - 30 * 864e5)));
  const [to, setTo] = useState(iso(new Date()));
  const [rep, setRep] = useState<Report | null>(null);
  const [err, setErr] = useState("");
  useEffect(() => {
    setErr("");
    api.get<Report>(`/v1/reports/channels?from=${from}&to=${to}`).then(setRep).catch((e) => setErr(msg(e)));
  }, [from, to]);
  const rows = rep?.rows ?? [];
  const tot = rows.reduce((a, r) => ({ e: a.e + r.enquiries, q: a.q + r.quoted, c: a.c + r.confirmed }), { e: 0, q: 0, c: 0 });
  return (
    <div className="page">
      <h1>Channel report</h1>
      <p className="muted">Where bookings come from, how many enquiries become bookings, and how quickly the team prices and confirms them.</p>
      <div className="form">
        <div className="form-grid">
          <div className="field">
            <label htmlFor="cr-from">From</label>
            <input id="cr-from" type="date" value={from} max={to} onChange={(e) => setFrom(e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="cr-to">To</label>
            <input id="cr-to" type="date" value={to} min={from} aria-invalid={to < from || undefined} onChange={(e) => setTo(e.target.value)} />
            {to < from && <small className="field-error">The end date is before the start date.</small>}
          </div>
        </div>
      </div>
      {err && <p className="error">{err}</p>}
      {rep?.truncated && <p className="muted">Very many enquiries in this period: only the latest 20,000 are counted. Pick a shorter period.</p>}
      <div className="card">
        <p><strong>{tot.e}</strong> enquiries · <strong>{tot.q}</strong> priced · <strong>{tot.c}</strong> booked{tot.e > 0 && <> · {Math.round((tot.c / tot.e) * 100)}% became bookings</>}</p>
        <PagedTable>
          <thead><tr><th>Channel</th><th>Leads</th><th>Enquiries</th><th>Priced</th><th>Priced automatically</th><th>Booked</th><th>Cancelled</th>
            <th>Became bookings</th><th>Time to price</th><th>Time to book</th><th>Changed by hand</th><th>Revenue</th></tr></thead>
          <tbody>
            {rows.length === 0 && <tr><td colSpan={12} className="muted">No enquiries in this period.</td></tr>}
            {rows.map((r) => (
              <tr key={r.kind + r.channel}>
                <td>{r.channel}{r.kind === "partner" && <span className="muted"> (partner)</span>}</td>
                <td>{r.leads}{r.leads_converted > 0 && <span className="muted"> ({r.leads_converted} booked)</span>}</td>
                <td>{r.enquiries}</td><td>{r.quoted}</td><td>{r.quoted_auto}</td><td>{r.confirmed}</td><td>{r.cancelled}</td>
                <td>{r.enquiries ? `${Math.round(r.conversion_pct)}%` : "—"}</td>
                <td>{mins(r.median_minutes_to_quote)}</td><td>{mins(r.median_minutes_to_confirm)}</td>
                <td>{r.bookings_changed_by_hand}{r.changes > r.bookings_changed_by_hand && <span className="muted"> ({r.changes} changes)</span>}</td>
                <td>{Object.entries(r.revenue_minor ?? {}).map(([c, v]) => money(v, c)).join(" · ") || "—"}</td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
        <p className="muted">Times are the middle value: half the enquiries were faster, half slower.</p>
      </div>
    </div>
  );
}
