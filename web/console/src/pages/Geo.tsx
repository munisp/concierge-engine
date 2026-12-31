import { useEffect, useState } from "react";
import { api } from "../api";
import { fmtDateTime } from "../time";
import PagedTable from "../components/PagedTable";
import { newestFirst } from "../lists";

// Phase 11 geo console: service-area CRUD, serviceability tester, partner
// proximity — operator UI over the Phase 6 geo routes.

type ServiceArea = {
  id: string;
  name: string;
  polygon: [number, number][];
  created_at: string;
};

type PartnerDistance = {
  partner: { id: string; name: string; status: string };
  distance_km: number;
};

export default function Geo() {
  const [areas, setAreas] = useState<ServiceArea[]>([]);
  const [name, setName] = useState("");
  const [ring, setRing] = useState("6.41,3.39\n6.41,3.44\n6.45,3.44\n6.45,3.39");
  const [err, setErr] = useState("");

  const [checkLat, setCheckLat] = useState("6.4281");
  const [checkLng, setCheckLng] = useState("3.4219");
  const [checkResult, setCheckResult] = useState("");

  const [nearest, setNearest] = useState<PartnerDistance[]>([]);

  const load = () => api.get<ServiceArea[]>("/v1/geo/areas").then(setAreas).catch((e) => setErr(String(e)));
  useEffect(() => { load(); }, []);

  const create = async () => {
    setErr("");
    try {
      const polygon = ring.split("\n").map((l) => l.trim()).filter(Boolean)
        .map((l) => {
          const [lat, lng] = l.split(",").map(Number);
          if (Number.isNaN(lat) || Number.isNaN(lng)) throw new Error(`bad vertex: ${l}`);
          return [lat, lng] as [number, number];
        });
      await api.post("/v1/geo/areas", { name, polygon });
      setName("");
      await load();
    } catch (e) { setErr(String(e)); }
  };

  const check = async () => {
    setErr("");
    try {
      const res = await api.get<{ serviceable: boolean; areas: string[] }>(
        `/v1/geo/check?lat=${checkLat}&lng=${checkLng}`);
      setCheckResult(res.serviceable
        ? `serviceable — inside: ${res.areas.join(", ") || "(unnamed)"}`
        : "outside all service areas");
      const ranked = await api.get<PartnerDistance[]>(
        `/v1/geo/nearest-partners?lat=${checkLat}&lng=${checkLng}&limit=5`);
      setNearest(ranked);
    } catch (e) { setErr(String(e)); }
  };

  const lines = ring.split("\n").map((l) => l.trim()).filter(Boolean);
  const badLine = lines.find((l) => { const [la, ln] = l.split(",").map(Number); return Number.isNaN(la) || Number.isNaN(ln) || l.split(",").length !== 2; });
  const ringBad = badLine ? `This line isn't lat,lng: ${badLine}` : lines.length < 3 ? "Add at least 3 corners." : "";
  const coordBad = (v: string, lim: number) => v.trim() === "" || Number.isNaN(Number(v)) || Math.abs(Number(v)) > lim;
  const latBad = coordBad(checkLat, 90);
  const lngBad = coordBad(checkLng, 180);

  return (
    <section>
      <h1>Service areas</h1>
      {err && <p className="error">{err}</p>}

      <h2>Areas ({areas.length})</h2>
      <PagedTable>
        <thead><tr><th>Name</th><th>Vertices</th><th>Created</th></tr></thead>
        <tbody>
          {newestFirst(areas, "created_at").map((a) => (
            <tr key={a.id}>
              <td>{a.name}</td>
              <td>{a.polygon.length}</td>
              <td>{fmtDateTime(a.created_at)}</td>
            </tr>
          ))}
          {areas.length === 0 && <tr><td colSpan={3}>No service areas defined yet.</td></tr>}
        </tbody>
      </PagedTable>

      <h2>Define an area</h2>
      <form className="form" onSubmit={(e) => { e.preventDefault(); if (name.trim() && !ringBad) void create(); }}>
        <div className="form-grid">
          <div className="field span-2">
            <label htmlFor="geo-name">Area name <span className="req">*</span></label>
            <input id="geo-name" required placeholder="e.g. Victoria Island" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="field span-2">
            <label htmlFor="geo-ring">Corners <span className="req">*</span></label>
            <textarea id="geo-ring" rows={5} value={ring} aria-invalid={!!ringBad || undefined} aria-describedby="geo-ring-help"
              onChange={(e) => setRing(e.target.value)} />
            {ringBad
              ? <small className="field-error" id="geo-ring-help">{ringBad}</small>
              : <small className="hint" id="geo-ring-help">One corner per line as <code>lat,lng</code> (at least 3).</small>}
          </div>
        </div>
        <div className="form-actions"><button type="submit" disabled={!name.trim()}>Create area</button></div>
      </form>

      <h2>Serviceability check</h2>
      <form className="form" onSubmit={(e) => { e.preventDefault(); if (!latBad && !lngBad) void check(); }}>
        <div className="form-grid">
          <div className="field">
            <label htmlFor="geo-lat">Latitude <span className="req">*</span></label>
            <input id="geo-lat" required inputMode="decimal" value={checkLat} aria-invalid={latBad || undefined} onChange={(e) => setCheckLat(e.target.value)} />
            {latBad && <small className="field-error">Use a number between -90 and 90.</small>}
          </div>
          <div className="field">
            <label htmlFor="geo-lng">Longitude <span className="req">*</span></label>
            <input id="geo-lng" required inputMode="decimal" value={checkLng} aria-invalid={lngBad || undefined} onChange={(e) => setCheckLng(e.target.value)} />
            {lngBad && <small className="field-error">Use a number between -180 and 180.</small>}
          </div>
        </div>
        <div className="form-actions"><button type="submit">Check point</button></div>
      </form>
      {checkResult && <p><strong>{checkResult}</strong></p>}

      {nearest.length > 0 && (
        <>
          <h2>Nearest vetted partners</h2>
          <PagedTable>
            <thead><tr><th>Partner</th><th>Distance (km)</th></tr></thead>
            <tbody>
              {nearest.map((p) => (
                <tr key={p.partner.id}>
                  <td>{p.partner.name}</td>
                  <td>{Number.isFinite(p.distance_km) ? p.distance_km.toFixed(1) : "unlocated"}</td>
                </tr>
              ))}
            </tbody>
          </PagedTable>
        </>
      )}
    </section>
  );
}
