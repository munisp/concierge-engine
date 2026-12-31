import { useEffect, useState } from "react";
import { api } from "../api";
import PagedTable from "./PagedTable";

// DDPortugal PRT-05: how much notice a partner's desk must give, and which services it may book.
type Limit = { partner_id: string; min_notice_hours?: number; service_ids?: string[] };
type Limits = { default_min_notice_hours?: number; partners: Limit[] };
type Partner = { id: string; name: string; status?: string };
type Service = { id: string; name: string; active: boolean };

export default function DeskLimits() {
  const [l, setL] = useState<Limits | null>(null);
  const [partners, setPartners] = useState<Partner[]>([]);
  const [services, setServices] = useState<Service[]>([]);
  const [pick, setPick] = useState("");
  const [msg, setMsg] = useState("");
  useEffect(() => {
    api.get<Limits>("/v1/desk-limits").then(setL).catch((e) => setMsg(String(e)));
    api.get<Partner[] | { partners: Partner[] }>("/v1/partners").then((p) => setPartners(Array.isArray(p) ? p : p.partners ?? [])).catch(() => {});
    api.get<Service[]>("/v1/catalog").then((c) => setServices(c.filter((s) => s.active))).catch(() => {});
  }, []);
  if (!l) return msg ? <p className="error">{msg}</p> : null;
  const name = (id: string) => partners.find((p) => p.id === id)?.name ?? id;
  const setP = (i: number, p: Partial<Limit>) => setL({ ...l, partners: l.partners.map((x, j) => (j === i ? { ...x, ...p } : x)) });

  async function save() {
    try {
      setL(await api.put<Limits>("/v1/desk-limits", l));
      setMsg("Saved.");
    } catch (e) {
      const m = String(e).match(/"message":"([^"]+)"/);
      setMsg(m ? m[1].replace(/^validation: /, "") : String(e));
    }
  }

  return (
    <div className="card">
      <h2>Partner desk limits</h2>
      <p className="muted">Bookings made on a partner's desk must give at least this much notice; anything sooner, the partner calls you.
        Leave the services empty to allow every active service.</p>
      <div className="form-grid">
        <div className="field">
          <label htmlFor="desk-default-notice">Notice for every partner (hours)</label>
          <input id="desk-default-notice" type="number" inputMode="numeric" min={0} max={720} value={l.default_min_notice_hours ?? 0}
            onChange={(e) => setL({ ...l, default_min_notice_hours: Number(e.target.value) })} />
          <small className="hint">0 means no notice needed. Up to 720 hours (30 days).</small>
        </div>
        <div className="field">
          <label htmlFor="desk-add-partner">Set limits for one partner</label>
          <div className="row" style={{ gap: 6 }}>
            <select id="desk-add-partner" value={pick} onChange={(e) => setPick(e.target.value)}>
              <option value="">Choose a partner…</option>
              {partners.filter((p) => p.status !== "SUSPENDED" && !l.partners.some((x) => x.partner_id === p.id))
                .map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </select>
            <button type="button" className="secondary small" disabled={!pick} onClick={() => { setL({ ...l, partners: [...l.partners, { partner_id: pick, min_notice_hours: 24 }] }); setPick(""); }}>Add</button>
          </div>
        </div>
      </div>
      {l.partners.length > 0 && (
        <PagedTable style={{ marginTop: 8 }}>
          <thead><tr><th>Partner</th><th>Notice (hours)</th><th>Services it may book</th><th /></tr></thead>
          <tbody>{l.partners.map((p, i) => (
            <tr key={p.partner_id}>
              <td>{name(p.partner_id)}</td>
              <td><input aria-label={`Notice in hours for ${name(p.partner_id)}`} type="number" min={0} max={720} value={p.min_notice_hours ?? 0} onChange={(e) => setP(i, { min_notice_hours: Number(e.target.value) })} style={{ width: 80 }} /></td>
              <td>{services.map((s) => (
                <label key={s.id} className="desk-check" style={{ display: "block" }}>
                  <input type="checkbox" checked={(p.service_ids ?? []).includes(s.id)} onChange={(e) => setP(i, {
                    service_ids: e.target.checked ? [...(p.service_ids ?? []), s.id] : (p.service_ids ?? []).filter((x) => x !== s.id) })} />
                  {s.name}
                </label>
              ))}</td>
              <td><button className="secondary small" onClick={() => setL({ ...l, partners: l.partners.filter((_, j) => j !== i) })}>Remove</button></td>
            </tr>
          ))}</tbody>
        </PagedTable>
      )}
      <div className="form-actions">
        <button onClick={() => void save()}>Save limits</button>
        {msg && <span className={msg === "Saved." ? "muted" : "field-error"} role="status">{msg}</span>}
      </div>
    </div>
  );
}
