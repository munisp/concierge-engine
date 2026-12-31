import { useEffect, useState } from "react";
import { api } from "../api";
import { fmtDateTime } from "../time";
import PagedTable from "../components/PagedTable";
import { newestFirst } from "../lists";

// DDPortugal FLTAPI-03: flights that need a look, and the rules that move pick-ups when flights change.
type OriginRule = { label: string; airports: string[]; extra_minutes: number };
type Rules = { base_buffer_minutes: number; heavy_luggage_extra_minutes: number; assistance_extra_minutes: number; origin_rules: OriginRule[];
  max_buffer_minutes: number; min_shift_minutes: number; move_earlier: boolean; flag_delay_minutes: number; notify_guest: boolean; auto_follow: boolean };
type Followed = { booking_id?: string; flight_number: string; status: string; delay_minutes: number; arrival?: string; pickup?: string;
  source: string; updated_at: string; stale: boolean; note?: string };
const SOURCE: Record<string, string> = { live: "Live flight data", manual: "Typed in by the team", scheduled: "Timetable only" };
type Attention = { booking_id: string; flight_number: string; status: string; delay_minutes: number; pickup: string; reason: string };

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

export default function Flights() {
  const [rules, setRules] = useState<Rules | null>(null);
  const [att, setAtt] = useState<Attention[]>([]);
  const [followed, setFollowed] = useState<Followed[]>([]);
  const [err, setErr] = useState("");
  const [done, setDone] = useState("");
  const [newRule, setNewRule] = useState({ label: "", airports: "", extra: 15 });
  useEffect(() => {
    api.get<Rules>("/v1/flight-rules").then(setRules).catch((e) => setErr(msg(e)));
    api.get<Attention[]>("/v1/flights/attention").then(setAtt).catch((e) => setErr(msg(e)));
    api.get<Followed[]>("/v1/flights/followed").then((l) => setFollowed(l ?? [])).catch(() => setFollowed([]));
  }, []);
  if (!rules) return <div className="page"><h1>Flights</h1>{err && <p className="error">{err}</p>}</div>;
  const r = rules;
  const set = (p: Partial<Rules>) => setRules({ ...r, ...p });
  const num = (v: string) => (v === "" ? 0 : Number(v));
  async function save() {
    setErr(""); setDone("");
    try { setRules(await api.put<Rules>("/v1/flight-rules", r)); setDone("Saved."); } catch (e) { setErr(msg(e)); }
  }
  const field = (label: string, k: keyof Rules, max: number, hint?: string) => (
    <div className="field">
      <label htmlFor={`fr-${k}`}>{label}</label>
      <input id={`fr-${k}`} type="number" min={0} max={max} value={Number(r[k])} onChange={(e) => set({ [k]: num(e.target.value) } as Partial<Rules>)} />
      <small className="hint">{hint ?? `Minutes, up to ${max}.`}</small>
    </div>
  );
  const addRule = () => {
    if (!newRule.label.trim() || !newRule.airports.trim()) return;
    set({ origin_rules: [...r.origin_rules, { label: newRule.label.trim(), airports: newRule.airports.split(/[\s,]+/).filter(Boolean).map((a) => a.toUpperCase()), extra_minutes: newRule.extra }] });
    setNewRule({ label: "", airports: "", extra: 15 });
  };
  return (
    <div className="page">
      <h1>Flights</h1>
      {err && <p className="error">{err}</p>}
      <div className="card">
        <h2>Needs attention</h2>
        <p className="muted">Cancelled flights and long delays on jobs from yesterday to three days ahead.</p>
        <PagedTable>
          <thead><tr><th>Flight</th><th>Status</th><th>Delay</th><th>Pick-up now</th><th>Booking</th><th>What to do</th></tr></thead>
          <tbody>
            {att.length === 0 && <tr><td colSpan={6} className="muted">Nothing needs attention.</td></tr>}
            {att.map((a) => (
              <tr key={a.booking_id + a.flight_number}>
                <td>{a.flight_number}</td><td>{a.status.toLowerCase()}</td><td>{a.delay_minutes} min</td>
                <td>{fmtDateTime(a.pickup)}</td><td><code>{a.booking_id.slice(0, 8)}</code></td><td>{a.reason}</td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      </div>
      <div className="card">
        <h2>Flights we follow</h2>
        <p className="muted">Flights on jobs from yesterday to three days ahead, where the information comes from and when it last changed.</p>
        <PagedTable>
          <thead><tr><th>Flight</th><th>Status</th><th>Lands</th><th>Pick-up</th><th>Information from</th><th>Last updated</th><th /></tr></thead>
          <tbody>
            {followed.length === 0 && <tr><td colSpan={7} className="muted">No flights followed right now.</td></tr>}
            {newestFirst(followed, "updated_at").map((f) => (
              <tr key={(f.booking_id ?? "") + f.flight_number}>
                <td>{f.flight_number}</td><td>{f.status.toLowerCase()}{f.delay_minutes > 0 && ` · ${f.delay_minutes} min late`}</td>
                <td>{f.arrival ? fmtDateTime(f.arrival) : "—"}</td><td>{f.pickup ? fmtDateTime(f.pickup) : "—"}</td>
                <td>{SOURCE[f.source] ?? (f.source || "—")}</td><td>{fmtDateTime(f.updated_at)}</td>
                <td>{f.stale && <strong className="error" title={f.note}>Check by hand</strong>}</td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      </div>
      <div className="card">
        <h2>Flight rules</h2>
        <p className="muted">How long after landing the chauffeur meets the guest, and what happens when a flight changes.</p>
        <form id="flight-rules" className="form" onSubmit={(e) => { e.preventDefault(); void save(); }}>
          <fieldset className="form-section">
            <legend>Meeting time</legend>
            <div className="form-grid">
              {field("Minutes after landing", "base_buffer_minutes", 240)}
              {field("Extra for heavy luggage", "heavy_luggage_extra_minutes", 120)}
              {field("Extra for assistance", "assistance_extra_minutes", 120)}
              {field("Most minutes in total", "max_buffer_minutes", 360)}
            </div>
          </fieldset>
          <fieldset className="form-section">
            <legend>When a flight changes</legend>
            <div className="form-grid">
              {field("Ignore changes under (minutes)", "min_shift_minutes", 120)}
              {field("Flag delays from (minutes, 0 = never)", "flag_delay_minutes", 1440, "0 means never flag.")}
              <div className="field span-2">
                <label className="desk-check"><input type="checkbox" checked={r.move_earlier} onChange={(e) => set({ move_earlier: e.target.checked })} /> Move the pick-up earlier when a flight lands early</label>
                <label className="desk-check"><input type="checkbox" checked={r.notify_guest} onChange={(e) => set({ notify_guest: e.target.checked })} /> Tell the guest when the pick-up time changes</label>
                <label className="desk-check"><input type="checkbox" checked={r.auto_follow} onChange={(e) => set({ auto_follow: e.target.checked })} /> Follow the flight of every confirmed booking that has a flight number</label>
              </div>
            </div>
          </fieldset>
        </form>
        <h3>Extra time by where the flight comes from</h3>
        <PagedTable>
          <thead><tr><th>Name</th><th>Airports</th><th>Extra minutes</th><th /></tr></thead>
          <tbody>
            {r.origin_rules.length === 0 && <tr><td colSpan={4} className="muted">None yet.</td></tr>}
            {r.origin_rules.map((o, i) => ({ o, i })).reverse().map(({ o, i }) => (
              <tr key={i}><td>{o.label}</td><td>{o.airports.join(", ")}</td><td>{o.extra_minutes}</td>
                <td><button className="secondary small" onClick={() => set({ origin_rules: r.origin_rules.filter((_, j) => j !== i) })}>Remove</button></td></tr>
            ))}
          </tbody>
        </PagedTable>
        <form className="form" onSubmit={(e) => { e.preventDefault(); addRule(); }}>
          <fieldset className="form-section">
            <legend>Add a rule</legend>
            <div className="form-grid">
              <div className="field span-2">
                <label htmlFor="or-label">Name <span className="req">*</span></label>
                <input id="or-label" required value={newRule.label} onChange={(e) => setNewRule({ ...newRule, label: e.target.value })} placeholder="Name, e.g. Outside Schengen (passport control)" />
              </div>
              <div className="field">
                <label htmlFor="or-airports">Airports <span className="req">*</span></label>
                <input id="or-airports" required value={newRule.airports} onChange={(e) => setNewRule({ ...newRule, airports: e.target.value })} placeholder="Airports, e.g. LHR, JFK" />
                <small className="hint">Airport codes, separated by commas.</small>
              </div>
              <div className="field">
                <label htmlFor="or-extra">Extra minutes</label>
                <input id="or-extra" type="number" min={0} max={180} value={newRule.extra} onChange={(e) => setNewRule({ ...newRule, extra: num(e.target.value) })} />
              </div>
            </div>
          </fieldset>
          <div className="form-actions">
            <button type="submit" className="secondary" disabled={!newRule.label.trim() || !newRule.airports.trim()}>Add</button>
          </div>
        </form>
        <div className="form-actions">
          <button type="submit" form="flight-rules">Save</button> {done && <span className="muted" role="status">{done}</span>}
        </div>
      </div>
    </div>
  );
}
