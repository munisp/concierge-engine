import { useState } from "react";
import { api } from "../api";
import { fmtDateTime } from "../time";
import PagedTable from "./PagedTable";
import PagedList from "./PagedList";
import { newestFirst } from "../lists";

// DDPortugal DSP-08: what really happened on a trip — times, lateness, waiting, distance and problems reported.
type LogEntry = { id: string; kind: string; value: string; note?: string; by?: string; at: string };
type Actuals = { scheduled_pickup?: string; started_at?: string; arrived_at?: string; on_board_at?: string; completed_at?: string;
  late_minutes: number; waiting_minutes: number; trip_minutes: number; distance_km?: number; on_time?: boolean; exceptions: LogEntry[] };

export default function TripTimes({ assignmentID, onError }: { assignmentID: string; onError: (m: string) => void }) {
  const [act, setAct] = useState<Actuals | null>(null);
  const [kinds, setKinds] = useState<{ key: string; label: string }[]>([]);
  const [kind, setKind] = useState("");
  const [note, setNote] = useState("");
  const load = () => api.get<Actuals>(`/v1/dispatch/assignments/${assignmentID}/actuals`).then(setAct).catch((e) => onError(String(e)));
  function open() {
    void load();
    api.get<{ exception_kinds: { key: string; label: string }[] }>("/v1/fleet-settings").then((s) => setKinds(s.exception_kinds)).catch(() => {});
  }
  async function report() {
    try {
      await api.post(`/v1/dispatch/assignments/${assignmentID}/report`, { kind: "exception", value: kind, note });
      setKind(""); setNote(""); void load();
    } catch (e) { onError(String(e)); }
  }
  if (!act) return <button className="secondary small" onClick={open}>Trip times</button>;
  const t = (v?: string) => (v ? fmtDateTime(v) : "—");
  const label = (k: string) => kinds.find((x) => x.key === k)?.label ?? k;
  return (
    <div className="card" style={{ marginTop: 8 }}>
      <div className="row" style={{ justifyContent: "space-between" }}>
        <strong>Trip times</strong>
        <button className="secondary small" onClick={() => setAct(null)}>Close</button>
      </div>
      <PagedTable>
        <tbody>
          <tr><td>Pick-up time</td><td>{t(act.scheduled_pickup)}</td></tr>
          <tr><td>Set off</td><td>{t(act.started_at)}</td></tr>
          <tr><td>Arrived</td><td>{t(act.arrived_at)}{act.on_time === undefined ? "" : act.on_time ? " · on time" : ` · ${act.late_minutes} min late`}</td></tr>
          <tr><td>Guest on board</td><td>{t(act.on_board_at)}{act.waiting_minutes ? ` · waited ${act.waiting_minutes} min` : ""}</td></tr>
          <tr><td>Dropped off</td><td>{t(act.completed_at)}{act.trip_minutes ? ` · ${act.trip_minutes} min trip` : ""}</td></tr>
          <tr><td>Distance</td><td>{act.distance_km ? `${act.distance_km} km` : "—"}</td></tr>
        </tbody>
      </PagedTable>
      {act.exceptions.length > 0 && (
        <div><PagedList items={newestFirst(act.exceptions)} render={(e) => <p key={e.id}>{fmtDateTime(e.at)} · <strong>{label(e.value)}</strong>{e.note ? `: ${e.note}` : ""} ({e.by})</p>} /></div>
      )}
      <form className="form" onSubmit={(e) => { e.preventDefault(); if (kind) void report(); }}>
        <fieldset className="form-section">
          <legend>Record a problem</legend>
          <div className="form-grid">
            <div className="field">
              <label htmlFor={`tt-${assignmentID}-kind`}>Problem <span className="req">*</span></label>
              <select id={`tt-${assignmentID}-kind`} required value={kind} onChange={(e) => setKind(e.target.value)}>
                <option value="">Record a problem…</option>
                {kinds.map((k) => <option key={k.key} value={k.key}>{k.label}</option>)}
              </select>
            </div>
            <div className="field">
              <label htmlFor={`tt-${assignmentID}-note`}>Note</label>
              <input id={`tt-${assignmentID}-note`} value={note} onChange={(e) => setNote(e.target.value)} placeholder="Note" />
            </div>
          </div>
        </fieldset>
        <div className="form-actions"><button type="submit" className="small" disabled={!kind}>Save</button></div>
      </form>
    </div>
  );
}
