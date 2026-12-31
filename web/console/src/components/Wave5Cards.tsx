import { useEffect, useState } from "react";
import { api } from "../api";
import PagedTable from "./PagedTable";
import { newestFirst } from "../lists";

// DDPortugal, the rows that were partly done (2026-12-30): capture share against its target (KPI-01), the
// business's own privacy notice (NFR-03) and the connected services with what to do by hand (NFR-10).

type KPIMonth = { month: string; in_platform: number; outside: number; share_pct: number; meets_target: boolean };
const pctBad = (v: number) => !Number.isFinite(v) || v < 0 || v > 100;
type KPI = { baseline_pct: number; target_pct: number; outside: Record<string, number>; months: KPIMonth[] };

export function CaptureKPICard() {
  const [k, setK] = useState<KPI | null>(null);
  const [err, setErr] = useState("");
  const [msg, setMsg] = useState("");
  const load = () => void api.get<KPI>("/v1/kpi/capture?months=6").then(setK).catch((e) => setErr(String(e)));
  useEffect(load, []);
  if (!k) return err ? <div className="card"><h2>Bookings captured in the platform</h2><p className="error">{err}</p></div> : null;
  const set = (patch: Partial<KPI>) => setK({ ...k, ...patch });
  async function save() {
    setErr(""); setMsg("");
    try {
      await api.put("/v1/kpi-settings", { baseline_pct: Number(k!.baseline_pct) || 0, target_pct: Number(k!.target_pct) || 0, outside: k!.outside });
      setMsg("Saved."); load();
    } catch (e) { setErr(String(e)); }
  }
  return (
    <div className="card">
      <h2>Bookings captured in the platform</h2>
      <p className="muted">The share of your bookings that went through the platform each month. Enter the bookings you still
        took another way (phone notes, spreadsheets) so the share is right.</p>
      <div className="form">
        <div className="form-grid">
          <div className="field">
            <label htmlFor="kpi-baseline">Starting point (%)</label>
            <input id="kpi-baseline" type="number" min={0} max={100} value={k.baseline_pct} aria-invalid={pctBad(k.baseline_pct) || undefined}
              onChange={(e) => set({ baseline_pct: Number(e.target.value) })} />
            {pctBad(k.baseline_pct) ? <small className="field-error">Use a share between 0 and 100.</small> : <small className="hint">The share before you started using the platform.</small>}
          </div>
          <div className="field">
            <label htmlFor="kpi-target">Target (%)</label>
            <input id="kpi-target" type="number" min={0} max={100} value={k.target_pct} aria-invalid={pctBad(k.target_pct) || undefined}
              onChange={(e) => set({ target_pct: Number(e.target.value) })} />
            {pctBad(k.target_pct) && <small className="field-error">Use a share between 0 and 100.</small>}
          </div>
        </div>
      </div>
      <PagedTable>
        <thead><tr><th>Month</th><th>In the platform</th><th>Taken another way</th><th>Share</th><th>Target met</th></tr></thead>
        <tbody>{newestFirst(k.months, "month").map((m) => (
          <tr key={m.month}>
            <td>{m.month}</td><td>{m.in_platform}</td>
            <td><input type="number" min={0} aria-label={`Bookings taken another way in ${m.month}`} style={{ width: 90 }}
              value={k.outside[m.month] ?? 0} onChange={(e) => set({ outside: { ...k.outside, [m.month]: Number(e.target.value) } })} /></td>
            <td>{m.share_pct < 0 ? "—" : `${m.share_pct}%`}</td>
            <td>{m.share_pct < 0 || !k.target_pct ? "—" : m.meets_target ? "Yes" : "No"}</td>
          </tr>
        ))}</tbody>
      </PagedTable>
      <div className="form-actions">
        <button disabled={pctBad(k.baseline_pct) || pctBad(k.target_pct)} onClick={() => void save()}>Save</button>
        {msg && <span className="muted" role="status">{msg}</span>}
      </div>
      {err && <p className="error" role="alert">{err}</p>}
    </div>
  );
}

export function PrivacyNoticeCard() {
  const [t, setT] = useState<Record<string, string> | null>(null);
  const [err, setErr] = useState("");
  const [msg, setMsg] = useState("");
  useEffect(() => { void api.get<{ text: Record<string, string> }>("/v1/privacy-notice").then((r) => setT(r.text ?? {})).catch((e) => setErr(String(e))); }, []);
  if (!t) return null;
  async function save() {
    setErr(""); setMsg("");
    try { await api.put("/v1/privacy-notice", { text: t }); setMsg("Saved. It shows on your website's privacy page."); } catch (e) { setErr(String(e)); }
  }
  return (
    <div className="card">
      <h2>Your privacy notice</h2>
      <p className="muted">Shown on your website's privacy page under the standard text, with the keeping periods you set above.
        Leave a blank line between paragraphs.</p>
      <form className="form" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <div className="form-grid">
          <div className="field">
            <label htmlFor="pn-en">English</label>
            <textarea id="pn-en" lang="en" rows={8} value={t.en ?? ""} onChange={(e) => setT({ ...t, en: e.target.value })} />
          </div>
          <div className="field">
            <label htmlFor="pn-pt">Português</label>
            <textarea id="pn-pt" lang="pt" rows={8} value={t.pt ?? ""} onChange={(e) => setT({ ...t, pt: e.target.value })} />
          </div>
        </div>
        <div className="form-actions">
          <button type="submit">Save</button>
          {msg && <span className="muted" role="status">{msg}</span>}
        </div>
      </form>
      {err && <p className="error" role="alert">{err}</p>}
    </div>
  );
}

type Health = { key: string; name: string; state: "ok" | "down" | "not_connected"; detail?: string; fallback: string };
const STATE: Record<string, string> = { ok: "Working", down: "Not working", not_connected: "Not connected yet" };

export function useServiceHealth() {
  const [h, setH] = useState<Health[] | null>(null);
  const [err, setErr] = useState("");
  const load = () => void api.get<Health[]>("/v1/integrations/health").then((x) => { setH(x); setErr(""); }).catch((e) => setErr(String(e)));
  useEffect(() => { load(); const t = setInterval(load, 60000); return () => clearInterval(t); }, []);
  return { h, err, load };
}

export function ConnectedServicesCard() {
  const { h, err, load } = useServiceHealth();
  return (
    <div className="card">
      <h2>Connected services</h2>
      <p className="muted">Checked every minute. When one is not working, the Dispatch board says so and shows what to do by hand.</p>
      {err && <p className="error">{err}</p>}
      {h && (
        <PagedTable>
          <thead><tr><th>Service</th><th>State</th><th>If it is not working</th></tr></thead>
          <tbody>{h.map((s) => (
            <tr key={s.key}>
              <td>{s.name}</td>
              <td><strong className={s.state === "down" ? "error" : undefined}>{STATE[s.state]}</strong>{s.detail && <div className="muted">{s.detail}</div>}</td>
              <td>{s.fallback}</td>
            </tr>
          ))}</tbody>
        </PagedTable>
      )}
      <button className="secondary small" onClick={load}>Check now</button>
    </div>
  );
}

// ServiceAlert: on the Dispatch board, only when something is not working.
export function ServiceAlert() {
  const { h } = useServiceHealth();
  const down = (h ?? []).filter((s) => s.state === "down");
  if (!down.length) return null;
  return (
    <div className="card" role="alert" style={{ borderLeft: "4px solid #b3261e" }}>
      <strong>{down.length === 1 ? "A connected service is not working" : "Some connected services are not working"}</strong>
      {down.map((s) => <p key={s.key} style={{ margin: "6px 0" }}><strong>{s.name}</strong>{s.detail ? ` (${s.detail})` : ""}: {s.fallback}</p>)}
    </div>
  );
}
