import { useBusinessCurrency } from "../currency";
import { useEffect, useState } from "react";
import { api } from "../api";
import { fmtDate, fmtDateTime, fmtTime, msToZonedInput, zonedInputToMs } from "../time";
import { money } from "../types";
import PagedTable from "../components/PagedTable";
import Field from "../components/Field";
import { newestFirst } from "../lists";

// DDPortugal fleet release: week calendar (DSP-04), expiries and records (FLT-03/04), chauffeur shifts (FLT-05),
// utilisation, hours and punctuality (FLT-04/05/06), and the fleet rules.
type Row = { id: string; kind: "vehicle" | "chauffeur"; label: string };
type Block = { row: string; row_kind: string; kind: string; label: string; start_at: string; end_at: string; booking_id?: string; status?: string };
type Calendar = { rows: Row[]; blocks: Block[] };
type Alert = { subject_kind: string; subject_id: string; subject_name: string; kind_label: string; expires_at?: string; days: number; state: string };
type RecordKind = { key: string; label: string; subject?: string; expires?: boolean };
type FleetRecord = { id: string; subject_kind: string; subject_id: string; kind: string; title?: string; reference?: string; expires_at?: string;
  start_at?: string; end_at?: string; downtime?: boolean; cost_minor?: number; currency?: string; note?: string; created_at?: string };
type Shift = { id: string; crew_id: string; kind: string; start_at: string; end_at: string; note?: string; created_at?: string };
type Settings = { record_kinds: RecordKind[]; exception_kinds: RecordKind[]; expiry_warn_days: number; max_day_hours?: number; max_week_hours?: number;
  require_shift?: boolean; gate_mode: string; punctuality_grace_minutes: number; auto_waiting_extra?: boolean; operating_hours_per_day: number };

const COLORS: Record<string, string> = { job: "#2f6f4f", shift: "#cfe3d6", off: "#e9d8b4", leave: "#e9d8b4", downtime: "#c96b5b" };
const msg = (e: unknown) => { const m = String(e).match(/"message":"([^"]+)"/); return m ? m[1].replace(/^(validation|conflict): /, "") : String(e); };
const today = () => msToZonedInput(Date.now()).slice(0, 10);
function addDays(day: string, n: number) { const d = new Date(day + "T12:00:00Z"); d.setUTCDate(d.getUTCDate() + n); return d.toISOString().slice(0, 10); }
function mondayOf(day: string) { const d = new Date(day + "T12:00:00Z"); return addDays(day, -((d.getUTCDay() + 6) % 7)); }
const iso = (local: string) => new Date(zonedInputToMs(local)).toISOString();

export default function Fleet() {
  const [tab, setTab] = useState("calendar");
  const [week, setWeek] = useState(mondayOf(today()));
  const [cal, setCal] = useState<Calendar | null>(null);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [error, setError] = useState("");
  const loadCal = () => api.get<Calendar>(`/v1/fleet/calendar?from=${addDays(week, -1)}&to=${addDays(week, 7)}`).then(setCal).catch((e) => setError(msg(e)));
  useEffect(() => { void loadCal(); }, [week]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { api.get<Settings>("/v1/fleet-settings").then(setSettings).catch((e) => setError(msg(e))); }, []);
  const rows = cal?.rows ?? [];
  const TABS: [string, string][] = [["calendar", "Week"], ["records", "Records & expiries"], ["shifts", "Shifts"], ["reports", "Reports"], ["settings", "Rules"]];
  return (
    <div className="page">
      <h1>Fleet</h1>
      <div className="tabs" role="tablist" aria-label="Sections">
        {TABS.map(([k, l]) => <button key={k} type="button" role="tab" aria-selected={tab === k} className={tab === k ? "tab on" : "tab"} onClick={() => setTab(k)}>{l}</button>)}
      </div>
      {error && <p className="error">{error}</p>}
      {tab === "calendar" && <WeekView week={week} setWeek={setWeek} cal={cal} />}
      {tab === "records" && settings && <Records rows={rows} settings={settings} onError={setError} onChange={loadCal} />}
      {tab === "shifts" && <Shifts rows={rows} week={week} onError={setError} onChange={loadCal} />}
      {tab === "reports" && <Reports onError={setError} />}
      {tab === "settings" && settings && <Rules settings={settings} onSaved={setSettings} onError={setError} />}
    </div>
  );
}

function WeekView({ week, setWeek, cal }: { week: string; setWeek: (w: string) => void; cal: Calendar | null }) {
  const start = zonedInputToMs(`${week}T00:00`);
  const end = zonedInputToMs(`${addDays(week, 7)}T00:00`);
  const days = Array.from({ length: 7 }, (_, i) => addDays(week, i));
  const place = (b: Block) => {
    const s = Math.max(start, Date.parse(b.start_at)), e = Math.min(end, Date.parse(b.end_at));
    return { left: `${((s - start) / (end - start)) * 100}%`, width: `${Math.max(0.4, ((e - s) / (end - start)) * 100)}%` };
  };
  const visible = (b: Block) => Date.parse(b.end_at) > start && Date.parse(b.start_at) < end;
  const [busyOnly, setBusyOnly] = useState((cal?.rows.length ?? 0) > 15);
  const busy = new Set((cal?.blocks ?? []).filter(visible).map((b) => b.row));
  const rows = (cal?.rows ?? []).filter((r) => !busyOnly || busy.has(r.id));
  return (
    <div className="card">
      <div className="row" style={{ gap: 6, alignItems: "center" }}>
        <button className="secondary small" onClick={() => setWeek(addDays(week, -7))}>← Previous week</button>
        <strong>{fmtDate(start)} – {fmtDate(end - 1)}</strong>
        <button className="secondary small" onClick={() => setWeek(addDays(week, 7))}>Next week →</button>
        <button className="secondary small" onClick={() => setWeek(mondayOf(today()))}>This week</button>
        <label className="desk-check"><input type="checkbox" checked={busyOnly} onChange={(e) => setBusyOnly(e.target.checked)} /> Hide vehicles and chauffeurs with nothing this week</label>
      </div>
      <div style={{ display: "grid", gridTemplateColumns: "180px 1fr", marginTop: 8, fontSize: 13 }}>
        <div />
        <div style={{ display: "grid", gridTemplateColumns: "repeat(7, 1fr)" }}>
          {days.map((d) => <div key={d} className="muted" style={{ borderLeft: "1px solid #ddd", padding: "2px 4px" }}>{fmtDate(zonedInputToMs(`${d}T12:00`))}</div>)}
        </div>
        {rows.length === 0 && <div className="muted" style={{ gridColumn: "1 / span 2", padding: 8 }}>Nothing planned this week.</div>}
        {rows.map((r) => (
          <div key={r.id} style={{ display: "contents" }}>
            <div style={{ padding: "6px 4px", borderTop: "1px solid #eee" }}>{r.kind === "vehicle" ? "🚘 " : "👤 "}{r.label}</div>
            <div style={{ position: "relative", height: 30, borderTop: "1px solid #eee",
              background: "repeating-linear-gradient(90deg, transparent 0, transparent calc(100%/7 - 1px), #e5e5e5 calc(100%/7 - 1px), #e5e5e5 calc(100%/7))" }}>
              {(cal?.blocks ?? []).filter((b) => b.row === r.id && visible(b)).map((b, i) => (
                <div key={i} title={`${b.label}\n${fmtDateTime(b.start_at)} – ${fmtTime(b.end_at)}${b.status ? `\n${b.status}` : ""}`}
                  style={{ position: "absolute", top: b.kind === "job" ? 8 : 3, height: b.kind === "job" ? 16 : 24, ...place(b),
                    background: COLORS[b.kind] ?? "#999", borderRadius: 3, overflow: "hidden", whiteSpace: "nowrap", fontSize: 11,
                    color: b.kind === "job" || b.kind === "downtime" ? "#fff" : "#333", padding: "0 3px", zIndex: b.kind === "job" ? 2 : 1 }}>
                  {b.kind === "job" ? fmtTime(b.start_at) : b.label}
                </div>
              ))}
            </div>
          </div>
        ))}
      </div>
      <p className="muted">Dark green: jobs · light green: shifts · sand: time off or leave · red: off the road. Hover a bar for details.</p>
    </div>
  );
}

function Records({ rows, settings, onError, onChange }: { rows: Row[]; settings: Settings; onError: (m: string) => void; onChange: () => void }) {
  const biz = useBusinessCurrency();
  const [alerts, setAlerts] = useState<Alert[]>([]);
  const [showMissing, setShowMissing] = useState(false);
  const [subject, setSubject] = useState("");
  const [list, setList] = useState<FleetRecord[]>([]);
  const [f, setF] = useState({ kind: "", title: "", reference: "", expires: "", downtime: false, start: "", end: "", cost: "", note: "" });
  const row = rows.find((r) => r.id === subject);
  const kinds = settings.record_kinds.filter((k) => k.subject === row?.kind);
  const kind = kinds.find((k) => k.key === f.kind);
  const loadAlerts = () => api.get<Alert[]>("/v1/fleet/alerts").then(setAlerts).catch((e) => onError(msg(e)));
  const loadList = (id: string) => api.get<FleetRecord[]>(`/v1/fleet/records?subject_id=${id}`).then((l) => setList(newestFirst(l, "created_at"))).catch((e) => onError(msg(e)));
  useEffect(() => { void loadAlerts(); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (subject) void loadList(subject); }, [subject]); // eslint-disable-line react-hooks/exhaustive-deps
  const kindLabel = (k: string) => settings.record_kinds.find((x) => x.key === k)?.label ?? k;

  const [tried, setTried] = useState(false);
  const [saved, setSaved] = useState("");
  const recErr = {
    kind: f.kind ? "" : "Choose what this record is.",
    expires: kind?.expires && !f.expires ? "This record needs an expiry date." : "",
    cost: f.cost && !/^\d+([.,]\d{1,2})?$/.test(f.cost.trim()) ? "An amount such as 120 or 120.50." : "",
    end: f.downtime && (!f.start || !f.end) ? "Give both the start and the end." : f.downtime && f.end <= f.start ? "Must be after the start." : "",
  };
  async function add() {
    setTried(true); setSaved("");
    if (Object.values(recErr).some(Boolean)) return;
    try {
      await api.post("/v1/fleet/records", {
        subject_kind: row!.kind, subject_id: subject, kind: f.kind, title: f.title, reference: f.reference, note: f.note,
        ...(f.expires ? { expires_at: iso(`${f.expires}T23:59`) } : {}),
        ...(f.start ? { start_at: iso(f.start) } : {}), ...(f.end ? { end_at: iso(f.end) } : {}),
        downtime: f.downtime, cost_minor: f.cost ? Math.round(Number(f.cost.replace(",", ".")) * 100) : 0, currency: biz,
      });
      setF({ kind: "", title: "", reference: "", expires: "", downtime: false, start: "", end: "", cost: "", note: "" });
      setTried(false); setSaved(`${kindLabel(f.kind)} record added.`);
      void loadList(subject); void loadAlerts(); onChange();
    } catch (e) { onError(msg(e)); }
  }
  async function remove(r: FleetRecord) {
    if (!window.confirm(`Delete this ${kindLabel(r.kind).toLowerCase()} record?`)) return;
    try { await api.del(`/v1/fleet/records/${r.id}`); void loadList(subject); void loadAlerts(); onChange(); } catch (e) { onError(msg(e)); }
  }
  const shown = alerts.filter((a) => showMissing || a.state !== "missing");
  const STATE: Record<string, string> = { expired: "Expired", due_soon: "Due soon", missing: "Not recorded" };
  return (
    <>
      <div className="card">
        <h2>Expiries to act on</h2>
        <label className="desk-check"><input type="checkbox" checked={showMissing} onChange={(e) => setShowMissing(e.target.checked)} /> Also show what has never been recorded</label>
        {shown.length === 0 ? <p className="muted">Nothing expired or due within {settings.expiry_warn_days} days.</p> : (
          <PagedTable>
            <thead><tr><th>Vehicle / chauffeur</th><th>What</th><th>Expires</th><th>State</th></tr></thead>
            <tbody>{shown.map((a, i) => (
              <tr key={i}>
                <td>{a.subject_name}</td><td>{a.kind_label}</td>
                <td>{a.expires_at ? `${fmtDate(a.expires_at)} (${a.days < 0 ? `${-a.days} days ago` : `in ${a.days} days`})` : "—"}</td>
                <td><span className={a.state === "expired" ? "badge badge-bad" : "badge"}>{STATE[a.state]}</span></td>
              </tr>
            ))}</tbody>
          </PagedTable>
        )}
      </div>
      <div className="card">
        <h2>Records</h2>
        <div className="field" style={{ maxWidth: 420, marginBottom: 14 }}>
          <label htmlFor="rec-subject">Vehicle or chauffeur</label>
          <select id="rec-subject" value={subject} onChange={(e) => { setSubject(e.target.value); setF({ ...f, kind: "" }); setSaved(""); }}>
            <option value="">Choose…</option>
            {rows.map((r) => <option key={r.id} value={r.id}>{r.kind === "vehicle" ? "Vehicle" : "Chauffeur"}: {r.label}</option>)}
          </select>
        </div>
        {subject && (
          <>
            {list.length === 0 ? <p className="muted">No records yet.</p> : (
              <PagedTable>
                <thead><tr><th>What</th><th>Reference</th><th>Expires</th><th>Off the road</th><th>Cost</th><th>Note</th><th /></tr></thead>
                <tbody>{list.map((r) => (
                  <tr key={r.id}>
                    <td>{kindLabel(r.kind)}{r.title ? `: ${r.title}` : ""}</td><td>{r.reference}</td>
                    <td>{r.expires_at ? fmtDate(r.expires_at) : "—"}</td>
                    <td>{r.downtime && r.start_at && r.end_at ? `${fmtDateTime(r.start_at)} – ${fmtDateTime(r.end_at)}` : "—"}</td>
                    <td>{r.cost_minor ? money(r.cost_minor, r.currency || biz) : ""}</td><td>{r.note}</td>
                    <td><button className="secondary small" onClick={() => void remove(r)}>Delete</button></td>
                  </tr>
                ))}</tbody>
              </PagedTable>
            )}
            <h3>Add a record</h3>
            {saved && <p className="form-banner" role="status">{saved}</p>}
            <form className="form" noValidate onSubmit={(e) => { e.preventDefault(); void add(); }}>
              <fieldset className="form-section">
                <legend>The record</legend>
                <div className="form-grid">
                  <Field id="rec-kind" label="What" required error={tried ? recErr.kind : ""}>
                    <select value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })}>
                      <option value="">Choose…</option>{kinds.map((k) => <option key={k.key} value={k.key}>{k.label}</option>)}
                    </select>
                  </Field>
                  <Field id="rec-expires" label="Expires" required={!!kind?.expires} error={tried ? recErr.expires : ""} hint="You are warned before this date.">
                    <input type="date" value={f.expires} onChange={(e) => setF({ ...f, expires: e.target.value })} />
                  </Field>
                  <Field id="rec-title" label="Title" hint="Optional, e.g. Annual inspection.">
                    <input value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} />
                  </Field>
                  <Field id="rec-ref" label="Reference" hint="Policy or certificate number.">
                    <input value={f.reference} onChange={(e) => setF({ ...f, reference: e.target.value })} />
                  </Field>
                  <Field id="rec-cost" label={`Cost${biz ? ` (${biz})` : ""}`} error={tried ? recErr.cost : ""}>
                    <input inputMode="decimal" value={f.cost} onChange={(e) => setF({ ...f, cost: e.target.value })} placeholder="0.00" />
                  </Field>
                  <Field id="rec-note" label="Note">
                    <input value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} />
                  </Field>
                </div>
              </fieldset>
              <fieldset className="form-section">
                <legend>{row?.kind === "vehicle" ? "Off the road" : "Unavailable"}</legend>
                <label className="desk-check" style={{ margin: "0 0 8px" }}><input type="checkbox" checked={f.downtime} onChange={(e) => setF({ ...f, downtime: e.target.checked })} />
                  {row?.kind === "vehicle" ? "Off the road (cannot be assigned) for a time" : "Unavailable for a time"}</label>
                {f.downtime && (
                  <div className="form-grid">
                    <Field id="rec-start" label="From" required>
                      <input type="datetime-local" value={f.start} onChange={(e) => setF({ ...f, start: e.target.value })} />
                    </Field>
                    <Field id="rec-end" label="Until" required error={tried ? recErr.end : ""}>
                      <input type="datetime-local" value={f.end} min={f.start || undefined} onChange={(e) => setF({ ...f, end: e.target.value })} />
                    </Field>
                  </div>
                )}
              </fieldset>
              <div className="form-actions"><button type="submit">Add record</button></div>
            </form>
          </>
        )}
      </div>
    </>
  );
}

function Shifts({ rows, week, onError, onChange }: { rows: Row[]; week: string; onError: (m: string) => void; onChange: () => void }) {
  const crew = rows.filter((r) => r.kind === "chauffeur");
  const [list, setList] = useState<Shift[]>([]);
  const [f, setF] = useState({ crew_id: "", kind: "shift", day: week, from: "08:00", to: "18:00", until_day: "", repeat: "0", note: "" });
  const load = () => api.get<Shift[]>(`/v1/fleet/shifts?from=${week}&to=${addDays(week, 13)}`).then((l) => setList(newestFirst(l, "created_at"))).catch((e) => onError(msg(e)));
  useEffect(() => { void load(); }, [week]); // eslint-disable-line react-hooks/exhaustive-deps
  const name = (id: string) => crew.find((c) => c.id === id)?.label ?? id;
  const [tried, setTried] = useState(false);
  const [saved, setSaved] = useState("");
  async function add() {
    setTried(true); setSaved("");
    if (!f.crew_id || (f.until_day && f.until_day < f.day)) return;
    const endDay = f.until_day || (f.to <= f.from ? addDays(f.day, 1) : f.day); // a night shift ends the next day
    try {
      await api.post("/v1/fleet/shifts", { crew_id: f.crew_id, kind: f.kind, start_at: iso(`${f.day}T${f.from}`), end_at: iso(`${endDay}T${f.to}`),
        repeat_weeks: Number(f.repeat), note: f.note });
      setTried(false); setSaved(`Added for ${name(f.crew_id)}.`); setF({ ...f, note: "" });
      void load(); onChange();
    } catch (e) { onError(msg(e)); }
  }
  async function remove(s: Shift) {
    try { await api.del(`/v1/fleet/shifts/${s.id}`); void load(); onChange(); } catch (e) { onError(msg(e)); }
  }
  return (
    <div className="card">
      <h2>Chauffeur shifts and time off</h2>
      {saved && <p className="form-banner" role="status">{saved}</p>}
      <form className="form" noValidate onSubmit={(e) => { e.preventDefault(); void add(); }}>
        <fieldset className="form-section">
          <legend>Add a shift or time off</legend>
          <div className="form-grid">
            <Field id="sh-crew" label="Chauffeur" required error={tried && !f.crew_id ? "Choose a chauffeur." : ""}>
              <select value={f.crew_id} onChange={(e) => setF({ ...f, crew_id: e.target.value })}>
                <option value="">Choose…</option>{crew.map((c) => <option key={c.id} value={c.id}>{c.label}</option>)}
              </select>
            </Field>
            <Field id="sh-kind" label="Type" required>
              <select value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })}>
                <option value="shift">On shift</option><option value="off">Time off</option><option value="leave">Leave</option>
              </select>
            </Field>
            <Field id="sh-day" label="Day" required>
              <input type="date" value={f.day} onChange={(e) => setF({ ...f, day: e.target.value })} />
            </Field>
            <Field id="sh-until" label="Last day" hint="Only for several days in a row." error={f.until_day && f.until_day < f.day ? "Must be on or after the first day." : ""}>
              <input type="date" value={f.until_day} min={f.day} onChange={(e) => setF({ ...f, until_day: e.target.value })} />
            </Field>
            <Field id="sh-from" label="From" required>
              <input type="time" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} />
            </Field>
            <Field id="sh-to" label="To" required hint="Earlier than the start means the shift ends the next day.">
              <input type="time" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} />
            </Field>
            <Field id="sh-repeat" label="Repeat weekly">
              <select value={f.repeat} onChange={(e) => setF({ ...f, repeat: e.target.value })}>
                {[0, 1, 2, 3, 4, 8, 12, 26].map((n) => <option key={n} value={n}>{n === 0 ? "No repeat" : `For ${n} more weeks`}</option>)}
              </select>
            </Field>
            <Field id="sh-note" label="Note">
              <input value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} />
            </Field>
          </div>
        </fieldset>
        <div className="form-actions"><button type="submit">Add</button></div>
      </form>
      <h3>This week and next</h3>
      {list.length === 0 ? <p className="muted">No shifts yet.</p> : (
        <PagedTable>
          <thead><tr><th>Chauffeur</th><th>Type</th><th>From</th><th>Until</th><th /></tr></thead>
          <tbody>{list.map((s) => (
            <tr key={s.id}><td>{name(s.crew_id)}</td><td>{{ shift: "On shift", off: "Time off", leave: "Leave" }[s.kind]}</td>
              <td>{fmtDateTime(s.start_at)}</td><td>{fmtDateTime(s.end_at)}</td>
              <td><button className="secondary small" onClick={() => void remove(s)}>Delete</button></td></tr>
          ))}</tbody>
        </PagedTable>
      )}
    </div>
  );
}

type Util = { vehicle_id: string; label: string; trips: number; busy_hours: number; downtime_hours: number; available_hours: number; utilisation_pct: number };
type Hours = { crew_id: string; name: string; week: string; shift_hours: number; assigned_hours: number; max_day_hours: number; over_day?: boolean; over_week?: boolean };
type Punct = { crew_id: string; name: string; trips: number; on_time: number; late: number; on_time_pct: number; avg_late_minutes: number; exceptions: number; reviews: number; avg_rating?: number };

function Reports({ onError }: { onError: (m: string) => void }) {
  const [from, setFrom] = useState(addDays(today(), -30));
  const [to, setTo] = useState(today());
  const [util, setUtil] = useState<Util[]>([]);
  const [hours, setHours] = useState<Hours[]>([]);
  const [punct, setPunct] = useState<Punct[]>([]);
  useEffect(() => {
    const q = `from=${from}&to=${to}`;
    api.get<Util[]>(`/v1/fleet/utilisation?${q}`).then(setUtil).catch((e) => onError(msg(e)));
    api.get<Hours[]>(`/v1/fleet/hours?${q}`).then(setHours).catch((e) => onError(msg(e)));
    api.get<Punct[]>(`/v1/fleet/punctuality?${q}`).then(setPunct).catch((e) => onError(msg(e)));
  }, [from, to]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div className="card">
      <div className="form-grid" style={{ maxWidth: 520, marginBottom: 16 }}>
        <Field id="rep-from" label="From"><input type="date" value={from} max={to} onChange={(e) => setFrom(e.target.value)} /></Field>
        <Field id="rep-to" label="To"><input type="date" value={to} min={from} onChange={(e) => setTo(e.target.value)} /></Field>
      </div>
      <h2>Vehicle utilisation</h2>
      <PagedTable>
        <thead><tr><th>Vehicle</th><th>Jobs</th><th>Hours on jobs</th><th>Hours off the road</th><th>Hours it could work</th><th>Utilisation</th></tr></thead>
        <tbody>{util.map((u) => <tr key={u.vehicle_id}><td>{u.label}</td><td>{u.trips}</td><td>{u.busy_hours}</td><td>{u.downtime_hours}</td><td>{u.available_hours}</td><td>{u.utilisation_pct}%</td></tr>)}</tbody>
      </PagedTable>
      <h2>Chauffeur hours</h2>
      <PagedTable>
        <thead><tr><th>Chauffeur</th><th>Week</th><th>Shift hours</th><th>Hours on jobs</th><th>Longest day</th><th /></tr></thead>
        <tbody>{hours.map((h) => (
          <tr key={h.crew_id + h.week}><td>{h.name}</td><td>{h.week}</td><td>{h.shift_hours}</td><td>{h.assigned_hours}</td><td>{h.max_day_hours}</td>
            <td>{h.over_week ? <span className="badge badge-bad">Over the weekly limit</span> : h.over_day ? <span className="badge badge-bad">Over the daily limit</span> : ""}</td></tr>
        ))}</tbody>
      </PagedTable>
      <h2>Punctuality</h2>
      <PagedTable>
        <thead><tr><th>Chauffeur</th><th>Trips timed</th><th>On time</th><th>Late</th><th>Average lateness</th><th>Problems reported</th><th>Guest reviews</th></tr></thead>
        <tbody>{punct.map((p) => (
          <tr key={p.crew_id}><td>{p.name}</td><td>{p.trips}</td><td>{p.on_time} ({p.on_time_pct}%)</td><td>{p.late}</td>
            <td>{p.late ? `${p.avg_late_minutes} min` : "—"}</td><td>{p.exceptions}</td>
            <td>{p.reviews ? `${p.avg_rating} / 5 (${p.reviews})` : "—"}</td></tr>
        ))}</tbody>
      </PagedTable>
      <p className="muted">Guest reviews come from the review form on the guest's tracking page after the trip. Times come from the chauffeur's link (set off, arrived, guest on board, dropped off). Utilisation and hours use each job's planned window.</p>
    </div>
  );
}

function Rules({ settings, onSaved, onError }: { settings: Settings; onSaved: (s: Settings) => void; onError: (m: string) => void }) {
  const [s, setS] = useState(settings);
  const [done, setDone] = useState("");
  const [newKind, setNewKind] = useState({ label: "", subject: "vehicle", expires: true });
  const [newProblem, setNewProblem] = useState("");
  const keyOf = (l: string) => l.toLowerCase().normalize("NFD").replace(/[^a-z0-9]+/g, "_").replace(/^_|_$/g, "").slice(0, 30);
  const num = (v: string) => (v === "" ? 0 : Number(v));
  async function save() {
    try { const out = await api.put<Settings>("/v1/fleet-settings", s); setS(out); onSaved(out); setDone("Saved."); } catch (e) { onError(msg(e)); }
  }
  return (
    <div className="card">
      <h2>Fleet rules</h2>
      <label>When a job breaks a rule
        <select value={s.gate_mode} onChange={(e) => setS({ ...s, gate_mode: e.target.value })}>
          <option value="warn">Assign it and show a warning</option><option value="block">Do not assign it</option>
        </select></label>
      <div className="form-grid">
        <label>Warn about expiries (days ahead)<input type="number" min={0} max={365} value={s.expiry_warn_days} onChange={(e) => setS({ ...s, expiry_warn_days: num(e.target.value) })} /></label>
        <label>Most hours a day (0 = no limit)<input type="number" min={0} max={24} value={s.max_day_hours ?? 0} onChange={(e) => setS({ ...s, max_day_hours: num(e.target.value) })} /></label>
        <label>Most hours a week (0 = no limit)<input type="number" min={0} max={168} value={s.max_week_hours ?? 0} onChange={(e) => setS({ ...s, max_week_hours: num(e.target.value) })} /></label>
        <label>Late after (minutes past the pick-up time)<input type="number" min={0} max={120} value={s.punctuality_grace_minutes} onChange={(e) => setS({ ...s, punctuality_grace_minutes: num(e.target.value) })} /></label>
        <label>Vehicle working hours a day<input type="number" min={1} max={24} value={s.operating_hours_per_day} onChange={(e) => setS({ ...s, operating_hours_per_day: num(e.target.value) })} /></label>
      </div>
      <label className="desk-check"><input type="checkbox" checked={!!s.require_shift} onChange={(e) => setS({ ...s, require_shift: e.target.checked })} /> Chauffeurs only get jobs inside their shifts</label>
      <label className="desk-check"><input type="checkbox" checked={!!s.auto_waiting_extra} onChange={(e) => setS({ ...s, auto_waiting_extra: e.target.checked })} />
        Charge waiting time automatically when the guest boards (uses the waiting price and free minutes on the Profit page)</label>
      <h3>Records kept</h3>
      <PagedTable>
        <thead><tr><th>Name</th><th>For</th><th>Has an expiry date</th><th /></tr></thead>
        <tbody>{s.record_kinds.map((k, i) => (
          <tr key={k.key}>
            <td><input value={k.label} onChange={(e) => setS({ ...s, record_kinds: s.record_kinds.map((x, j) => (j === i ? { ...x, label: e.target.value } : x)) })} /></td>
            <td>{k.subject === "vehicle" ? "Vehicles" : "Chauffeurs"}</td>
            <td><input type="checkbox" checked={!!k.expires} onChange={(e) => setS({ ...s, record_kinds: s.record_kinds.map((x, j) => (j === i ? { ...x, expires: e.target.checked } : x)) })} /></td>
            <td><button className="secondary small" onClick={() => setS({ ...s, record_kinds: s.record_kinds.filter((_, j) => j !== i) })}>Remove</button></td>
          </tr>
        ))}</tbody>
      </PagedTable>
      <div className="row" style={{ gap: 6 }}>
        <input value={newKind.label} onChange={(e) => setNewKind({ ...newKind, label: e.target.value })} placeholder="New record, e.g. Tachograph check" />
        <select value={newKind.subject} onChange={(e) => setNewKind({ ...newKind, subject: e.target.value })}><option value="vehicle">Vehicles</option><option value="chauffeur">Chauffeurs</option></select>
        <label className="desk-check"><input type="checkbox" checked={newKind.expires} onChange={(e) => setNewKind({ ...newKind, expires: e.target.checked })} /> expires</label>
        <button className="secondary small" disabled={!keyOf(newKind.label)} onClick={() => {
          setS({ ...s, record_kinds: [...s.record_kinds, { key: keyOf(newKind.label), label: newKind.label.trim(), subject: newKind.subject, expires: newKind.expires }] });
          setNewKind({ label: "", subject: "vehicle", expires: true });
        }}>Add</button>
      </div>
      <h3>Problems a chauffeur can report</h3>
      <p>{s.exception_kinds.map((k, i) => (
        <span key={k.key} className="badge" style={{ marginRight: 6 }}>{k.label}{" "}
          <button className="secondary small" aria-label={`Remove ${k.label}`} onClick={() => setS({ ...s, exception_kinds: s.exception_kinds.filter((_, j) => j !== i) })}>×</button></span>
      ))}</p>
      <div className="row" style={{ gap: 6 }}>
        <input value={newProblem} onChange={(e) => setNewProblem(e.target.value)} placeholder="New problem, e.g. Flight diverted" />
        <button className="secondary small" disabled={!keyOf(newProblem)} onClick={() => { setS({ ...s, exception_kinds: [...s.exception_kinds, { key: keyOf(newProblem), label: newProblem.trim() }] }); setNewProblem(""); }}>Add</button>
      </div>
      <div className="form-actions" style={{ marginTop: 16 }}><button onClick={() => void save()}>Save rules</button> {done && <span className="ok" role="status">{done}</span>}</div>
    </div>
  );
}
