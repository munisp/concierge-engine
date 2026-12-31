import { useEffect, useState } from "react";
import { api, apiFetch, setTenantId } from "../api";
import BusinessForm, { BUSINESS_FIELDS } from "../components/BusinessForm";
import PagedList from "../components/PagedList";
import { newestFirst } from "../lists";
import PagedTable from "../components/PagedTable";
import Tabs from "../components/Tabs";
import { fmtDateTime } from "../time";
import { emptyForm, readAnswer, toBody, type RegForm } from "../registerShared";

// Platform admin: businesses on the platform, requests from "Register your business" to approve or turn down,
// and New business (create a business and its owner's login straight away).
type Reg = {
  id: string; business_name: string; country: string; currency: string; time_zone: string; owner_name: string; email: string;
  phone?: string; website?: string; fleet_size?: number; note?: string; status: string; source: string; tenant_id?: string;
  login_status?: string; liveryos_status?: string; reason?: string; created_at: string; confirmed_at?: string; decided_at?: string;
};
type Tenant = { id: string; name: string; slug: string; time_zone?: string; pricing_rules?: { currency?: string } };
type Link = { tenant_id: string; fleet_id: string; market: string; updated_at: string };
const LIVERY_CURRENCIES = ["EUR", "NGN"];
const STATUS: Record<string, string> = { email_pending: "E-mail not confirmed yet", awaiting_approval: "Waiting for approval",
  approved: "Approved", rejected: "Turned down" };

function open(id: string) { setTenantId(id, true); window.location.assign("/onboarding"); }

export default function Businesses() {
  const [regs, setRegs] = useState<Reg[]>([]);
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [msg, setMsg] = useState("");
  const [links, setLinks] = useState<{ configured: boolean; links: Link[] }>({ configured: false, links: [] });
  const [linking, setLinking] = useState("");
  const [linkMsg, setLinkMsg] = useState("");
  async function connect(t: Tenant) {
    setLinking(t.id); setLinkMsg("");
    const a = await readAnswer(await apiFetch(`/v1/platform/businesses/${t.id}/liveryos`, { method: "POST" }));
    setLinking("");
    setLinkMsg(a.ok ? `${t.name} is connected to LiveryOS (fleet ${a.data.fleet_id}).` : `${t.name}: ${a.message ?? "not connected"}`);
    load();
  }
  const load = () => {
    void api.get<{ configured: boolean; links: Link[] }>("/v1/platform/liveryos-links").then(setLinks).catch(() => undefined);
    void api.get<Reg[]>("/v1/platform/registrations").then(setRegs).catch((e) => setMsg(String(e)));
    void api.get<Tenant[]>("/v1/platform/tenants").then(setTenants).catch(() => setTenants([]));
  };
  useEffect(load, []);
  const waiting = regs.filter((r) => r.status === "awaiting_approval");
  return (
    <div>
      <h1>Businesses</h1>
      {msg && <p className="error" role="alert">{msg}</p>}
      <Tabs tabs={[
        { id: "requests", label: `Requests to approve (${waiting.length})`, content: <Requests regs={regs} reload={load} /> },
        { id: "new", label: "New business", content: <NewBusiness done={load} /> },
        { id: "all", label: `All businesses (${tenants.length})`, content: (
          <div className="card">
            <p className="muted">LiveryOS: each business gets its own fleet there, so the rides it hands out are booked in its own
              name and currency. New businesses are connected when they are created; connect older ones here.</p>
            {linkMsg && <p className="notice" role="status">{linkMsg}</p>}
            <PagedTable>
              <thead><tr><th>Business</th><th>Web address</th><th>Currency</th><th>Time zone</th><th>LiveryOS</th><th /></tr></thead>
              <tbody>{newestFirst(tenants).map((t) => {
                const link = links.links.find((l) => l.tenant_id === t.id);
                const cur = t.pricing_rules?.currency ?? "";
                return (
                <tr key={t.id}><td>{t.name}</td><td>{t.slug}</td><td>{cur || "—"}</td><td>{t.time_zone ?? "—"}</td>
                  <td>{link ? <>Connected<div className="muted">Fleet {link.fleet_id} ({link.market})</div></>
                    : !links.configured ? <span className="muted">Not set up on this server</span>
                    : !LIVERY_CURRENCIES.includes(cur) ? <span className="muted" title={`LiveryOS does not take businesses that work in ${cur}`}>Not offered in this currency</span>
                    : <button className="secondary small" disabled={!!linking} onClick={() => void connect(t)}>
                        {linking === t.id ? "Connecting…" : "Connect to LiveryOS"}</button>}</td>
                  <td><button className="secondary small" onClick={() => open(t.id)}>Open</button></td></tr>);
              })}</tbody>
            </PagedTable>
          </div>) },
      ]} />
    </div>
  );
}

function Requests({ regs, reload }: { regs: Reg[]; reload: () => void }) {
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState("");
  const [rejecting, setRejecting] = useState<string>("");
  const [reason, setReason] = useState("");
  async function act(id: string, what: "approve" | "reject" | "resend-login", body?: unknown) {
    setBusy(id + what); setErr("");
    const a = await readAnswer(await apiFetch(`/v1/platform/registrations/${id}/${what}`, { method: "POST",
      headers: { "Content-Type": "application/json" }, body: JSON.stringify(body ?? {}) }));
    setBusy("");
    if (!a.ok) { setErr(a.message ?? "failed"); return; }
    setRejecting(""); setReason(""); reload();
  }
  const waiting = newestFirst(regs.filter((r) => r.status === "awaiting_approval"), "created_at");
  const rest = newestFirst(regs.filter((r) => r.status !== "awaiting_approval"), "created_at");
  return (
    <>
      {err && <p className="error" role="alert">{err}</p>}
      {waiting.length === 0 && <div className="card"><p className="muted">No requests are waiting. New ones appear here once the business has confirmed its e-mail.</p></div>}
      <PagedList items={waiting} render={(r) => (
        <div className="card reg-request" key={r.id}>
          <div className="row" style={{ justifyContent: "space-between", flexWrap: "wrap", gap: 8 }}>
            <h2 style={{ margin: 0 }}>{r.business_name}</h2>
            <span className="muted">Asked {fmtDateTime(r.created_at)}</span>
          </div>
          <dl className="reg-facts">
            <dt>Owner</dt><dd>{r.owner_name} · {r.email}{r.phone ? ` · ${r.phone}` : ""}</dd>
            <dt>Works in</dt><dd>{r.country} · {r.currency} · {r.time_zone}</dd>
            {!!r.fleet_size && <><dt>Fleet</dt><dd>{r.fleet_size} cars</dd></>}
            {r.website && <><dt>Website</dt><dd><a href={r.website} target="_blank" rel="noreferrer noopener">{r.website}</a></dd></>}
            {r.note && <><dt>About them</dt><dd>{r.note}</dd></>}
          </dl>
          {rejecting === r.id ? (
            <div>
              <div className="field">
                <label htmlFor={`why-${r.id}`}>Why</label>
                <textarea id={`why-${r.id}`} rows={2} value={reason} onChange={(e) => setReason(e.target.value)} />
                <small className="hint">This is e-mailed to them.</small>
              </div>
              <div className="form-actions">
                <button className="danger" disabled={!!busy} onClick={() => void act(r.id, "reject", { reason })}>Turn down</button>
                <button className="secondary" onClick={() => setRejecting("")}>Back</button>
              </div>
            </div>
          ) : (
            <div className="row" style={{ gap: 8 }}>
              <button disabled={!!busy} onClick={() => void act(r.id, "approve")}>{busy === r.id + "approve" ? "Creating…" : "Approve and create"}</button>
              <button className="secondary" onClick={() => setRejecting(r.id)}>Turn down…</button>
            </div>
          )}
        </div>
      )} />
      {rest.length > 0 && (
        <div className="card">
          <h2>Earlier requests</h2>
          <PagedTable>
            <thead><tr><th>Business</th><th>Owner</th><th>Status</th><th>Owner login</th><th /></tr></thead>
            <tbody>{rest.map((r) => (
              <tr key={r.id}>
                <td>{r.business_name}<div className="muted">{r.source === "platform" ? "Created by the platform team" : "Registered online"} · {fmtDateTime(r.created_at)}</div></td>
                <td>{r.owner_name}<div className="muted">{r.email}</div></td>
                <td>{STATUS[r.status] ?? r.status}{r.reason && <div className="muted">{r.reason}</div>}</td>
                <td>{r.login_status ?? "—"}{r.liveryos_status && <div className="muted">LiveryOS: {r.liveryos_status}</div>}</td>
                <td>{r.status === "approved" && r.tenant_id && <div className="row" style={{ gap: 6 }}>
                  <button className="secondary small" onClick={() => open(r.tenant_id!)}>Open</button>
                  <button className="secondary small" disabled={!!busy} onClick={() => void act(r.id, "resend-login")}>Resend login e-mail</button></div>}</td>
              </tr>
            ))}</tbody>
          </PagedTable>
        </div>
      )}
    </>
  );
}

function NewBusiness({ done }: { done: () => void }) {
  const [f, setF] = useState<RegForm>(emptyForm());
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<{ message?: string; field?: string }>({});
  const [made, setMade] = useState<Reg | null>(null);
  async function submit(e: React.FormEvent) {
    e.preventDefault(); setBusy(true); setErr({});
    const a = await readAnswer(await apiFetch("/v1/platform/businesses", { method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify(toBody(f)) }));
    setBusy(false);
    if (!a.ok) { setErr(a); return; }
    setMade(a.data); setF(emptyForm()); done();
  }
  return (
    <form className="card form" onSubmit={(e) => void submit(e)}>
      <h2>New business</h2>
      <p className="muted">Creates the business with a starter list of services in its currency, and the owner's login. The owner gets an
        e-mail to choose their password, then a short setup guide.</p>
      {made && <div className="notice" role="status"><strong>{made.business_name}</strong> is created. Owner login: {made.login_status}.{made.liveryos_status && <> LiveryOS: {made.liveryos_status}.</>}{" "}
        {made.tenant_id && <button type="button" className="link" onClick={() => open(made.tenant_id!)}>Open it</button>}</div>}
      <BusinessForm f={f} set={(p) => setF((x) => ({ ...x, ...p }))} field={err.field} message={err.message} full />
      {err.message && !BUSINESS_FIELDS.includes(err.field ?? "") && <p className="error" role="alert">{err.message}</p>}
      <div className="form-actions"><button type="submit" disabled={busy}>{busy ? "Creating…" : "Create business"}</button></div>
    </form>
  );
}
