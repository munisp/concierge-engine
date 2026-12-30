import { useEffect, useRef, useState } from "react";
import { api } from "../api";
import { fmtTime } from "../time";
import { TILE, TILE_URL, fitZoom, project, type LatLng } from "../components/LiveMap";
import PagedTable from "../components/PagedTable";
import PagedList from "../components/PagedList";

// DDPortugal DSP-04: one day's jobs on a map, where the cars on a live trip are now, and chauffeurs who
// cannot reach their next pick-up in time. The jobs stay in pick-up order (not newest first): their numbers are the map's pins.
type Job = { booking_id: string; client_name?: string; pickup_at: number; pickup: string; dropoff?: string;
  pickup_lat?: number; pickup_lng?: number; dropoff_lat?: number; dropoff_lng?: number; status: string;
  chauffeur?: string; vehicle?: string; car_lat?: number; car_lng?: number; car_at?: string; no_location?: boolean };
type Conflict = { chauffeur: string; first_booking_id: string; second_booking_id: string; message: string };
type DayMap = { day: string; jobs: Job[]; conflicts: Conflict[] };

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const today = () => new Date().toLocaleDateString("en-CA");
const STATUS: Record<string, string> = {
  UNASSIGNED: "No chauffeur yet", ASSIGNED: "Chauffeur assigned", EN_ROUTE_TO_PICKUP: "On the way", ARRIVED: "Arrived",
  PASSENGER_ON_BOARD: "Guest on board", IN_TRIP: "On the trip", COMPLETED_TRIP: "Finished",
};

function DayMapView({ jobs, picked, onPick, height = 420 }: { jobs: Job[]; picked: string; onPick: (id: string) => void; height?: number }) {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(700);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth || 700));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const placed = jobs.filter((j) => !j.no_location);
  const pts: LatLng[] = [];
  placed.forEach((j) => {
    pts.push({ lat: j.pickup_lat!, lng: j.pickup_lng! });
    if (j.car_lat) pts.push({ lat: j.car_lat, lng: j.car_lng! });
  });
  if (pts.length === 0) return <div ref={box} className="muted">No job on this day has an address we could place on the map.</div>;
  const z = Math.min(fitZoom(pts, width, height), 14);
  const pp = pts.map((p) => project(p, z));
  const cx = (Math.min(...pp.map((p) => p.x)) + Math.max(...pp.map((p) => p.x))) / 2;
  const cy = (Math.min(...pp.map((p) => p.y)) + Math.max(...pp.map((p) => p.y))) / 2;
  const left = cx - width / 2, top = cy - height / 2;
  const at = (p: LatLng) => { const q = project(p, z); return { x: q.x - left, y: q.y - top }; };
  const n = 2 ** z;
  const tiles: { key: string; src: string; x: number; y: number }[] = [];
  for (let tx = Math.floor(left / TILE); tx <= Math.floor((left + width) / TILE); tx++) {
    for (let ty = Math.floor(top / TILE); ty <= Math.floor((top + height) / TILE); ty++) {
      if (ty < 0 || ty >= n) continue;
      tiles.push({ key: `${z}/${tx}/${ty}`, src: TILE_URL(z, ((tx % n) + n) % n, ty), x: tx * TILE - left, y: ty * TILE - top });
    }
  }
  return (
    <div ref={box} className="live-map" style={{ height }} role="img" aria-label={`Map of ${placed.length} pick-ups`}>
      {tiles.map((t) => <img key={t.key} src={t.src} alt="" draggable={false} style={{ left: t.x, top: t.y, width: TILE, height: TILE }} />)}
      <svg width={width} height={height}>
        {placed.map((j, i) => {
          const p = at({ lat: j.pickup_lat!, lng: j.pickup_lng! });
          const c = j.car_lat ? at({ lat: j.car_lat, lng: j.car_lng! }) : null;
          const on = j.booking_id === picked;
          return (
            <g key={j.booking_id} style={{ cursor: "pointer" }} onClick={() => onPick(j.booking_id)}>
              {c && <line x1={c.x} y1={c.y} x2={p.x} y2={p.y} stroke="#a3824c" strokeWidth={2} strokeDasharray="5 4" />}
              <g transform={`translate(${p.x},${p.y})`}>
                <path d="M0,0 C-10,-14 -12,-20 -12,-25 A12,12 0 1 1 12,-25 C12,-20 10,-14 0,0 Z" fill={j.status === "UNASSIGNED" ? "#9b2c2c" : "#1c1a17"} stroke={on ? "#c9a96a" : "none"} strokeWidth={3} />
                <text y={-21} textAnchor="middle" fontSize={11} fontWeight={700} fill="#f3ede2">{i + 1}</text>
              </g>
              {c && <g transform={`translate(${c.x},${c.y})`}><circle r={9} fill="#a3824c" stroke="#fff" strokeWidth={3} /></g>}
            </g>
          );
        })}
      </svg>
      <span className="live-map-credit">© OpenStreetMap contributors</span>
    </div>
  );
}

export default function DispatchMap() {
  const [day, setDay] = useState(today());
  const [data, setData] = useState<DayMap | null>(null);
  const [err, setErr] = useState("");
  const [picked, setPicked] = useState("");
  useEffect(() => {
    let live = true;
    const load = () => api.get<DayMap>(`/v1/dispatch/map?date=${day}`).then((d) => { if (live) { setData(d); setErr(""); } }).catch((e) => live && setErr(msg(e)));
    void load();
    const t = window.setInterval(load, 30000);
    return () => { live = false; window.clearInterval(t); };
  }, [day]);
  const jobs = data?.jobs ?? [];
  const placed = jobs.filter((j) => !j.no_location);
  const clash = new Set((data?.conflicts ?? []).flatMap((c) => [c.first_booking_id, c.second_booking_id]));
  return (
    <div className="page">
      <h1>Dispatch map</h1>
      <p className="muted">Every pick-up of the day. Red pins have no chauffeur yet; gold dots are cars on a live trip. Updates every 30 seconds.</p>
      <form className="form" style={{ maxWidth: 420 }} onSubmit={(e) => e.preventDefault()}>
        <div className="form-actions" style={{ alignItems: "flex-end" }}>
          <div className="field" style={{ flex: "1 1 180px" }}>
            <label htmlFor="map-day">Day</label>
            <input id="map-day" type="date" value={day} onChange={(e) => setDay(e.target.value || today())} />
          </div>
          <button type="button" className="secondary" disabled={day === today()} onClick={() => setDay(today())}>Today</button>
        </div>
      </form>
      {err && <p className="error">{err}</p>}
      {(data?.conflicts.length ?? 0) > 0 && (
        <div className="card">
          <h2>Chauffeurs who may not make it</h2>
          <p className="muted">Estimated from the distance between one job and the next, at city driving speed.</p>
          <ul><PagedList items={data!.conflicts} render={(c) => <li key={c.first_booking_id + c.second_booking_id}>{c.message}</li>} /></ul>
        </div>
      )}
      <div className="card">
        <DayMapView jobs={jobs} picked={picked} onPick={setPicked} />
        <PagedTable>
          <thead><tr><th>#</th><th>Pick-up</th><th>Guest</th><th>From</th><th>To</th><th>Chauffeur</th><th>Car</th><th>Now</th></tr></thead>
          <tbody>
            {jobs.length === 0 && <tr><td colSpan={8} className="muted">No jobs on this day.</td></tr>}
            {jobs.map((j) => (
              <tr key={j.booking_id} onClick={() => setPicked(j.booking_id)} className={j.booking_id === picked ? "selected" : undefined}>
                <td>{j.no_location ? "—" : placed.indexOf(j) + 1}</td>
                <td>{fmtTime(new Date(j.pickup_at * 1000).toISOString())}</td>
                <td>{j.client_name || "—"}</td>
                <td>{j.pickup}{j.no_location && <span className="muted"> (not on the map)</span>}</td>
                <td>{j.dropoff || "—"}</td>
                <td>{j.chauffeur || "—"}{clash.has(j.booking_id) && <strong className="error"> · tight</strong>}</td>
                <td>{j.vehicle || "—"}</td>
                <td>{STATUS[j.status] ?? j.status.toLowerCase()}</td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      </div>
    </div>
  );
}
