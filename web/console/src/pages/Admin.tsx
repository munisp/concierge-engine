import { useEffect, useState } from "react";
import { api, getTenantId, setTenantId } from "../api";
import type { Tenant } from "../types";
import { getSession, isOwner } from "../auth";

// Tenant admin v0 (M8): brand, pricing rules, SLAs, autonomy dial.
// The autonomy dial rises only on eval evidence (AI spec 7) — enforced by the API.
export default function Admin() {
  const [tenantId, setTenantIdState] = useState(getTenantId());
  const [tenant, setTenant] = useState<Tenant | null>(null);
  const [dial, setDial] = useState(0);
  const [evidence, setEvidence] = useState("");
  const [message, setMessage] = useState("");

  useEffect(() => {
    if (!tenantId) return;
    api.get<Tenant>("/v1/tenant")
      .then((t) => { setTenant(t); setDial(t.autonomy_dial); })
      .catch(() => setTenant(null));
  }, [tenantId]);

  function saveTenantId() {
    setTenantId(tenantId);
    setTenantIdState(tenantId);
    window.location.reload();
  }

  async function saveDial() {
    try {
      await api.put("/v1/tenant/autonomy", { dial, evidence_ref: evidence });
      setMessage(`Autonomy dial set to ${dial}.`);
    } catch (e) {
      setMessage(e instanceof Error ? e.message : String(e));
    }
  }

  return (
    <div>
      <h1>Tenant admin</h1>
      {(!getSession() || getSession()!.isPlatformAdmin) && <form className="card form" onSubmit={(e) => { e.preventDefault(); saveTenantId(); }}>
        <div className="field">
          <label htmlFor="admin-tenant">Tenant ID<span className="req" aria-hidden="true"> *</span></label>
          <input id="admin-tenant" required spellCheck={false} autoComplete="off" value={tenantId} onChange={(e) => setTenantIdState(e.target.value)}
            placeholder="paste tenant UUID" />
        </div>
        <div className="form-actions"><button type="submit">Use this tenant</button></div>
      </form>}

      {tenant && (
        <>
          <div className="card">
            <h2>{tenant.name}</h2>
            <p className="muted">
              {tenant.archetype} · {tenant.slug} · currency {tenant.pricing_rules.currency} ·
              deposit {(tenant.pricing_rules.deposit_pct * 100).toFixed(0)}% ·
              platform fee {(tenant.pricing_rules.platform_fee_pct * 100).toFixed(1)}%
            </p>
          </div>
          <div className="card">
            <h2>AI autonomy dial</h2>
            <p className="muted">
              0 = draft-only · 1 = supervised · 2 = auto within limits · 3 = full auto within policy.
              Raised only on eval evidence.
            </p>
            <form className="form" onSubmit={(e) => { e.preventDefault(); void saveDial(); }}>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="admin-dial">Dial</label>
                  <select id="admin-dial" value={dial} onChange={(e) => setDial(Number(e.target.value))}>
                    {[0, 1, 2, 3].map((d) => <option key={d} value={d}>{d}</option>)}
                  </select>
                </div>
                <div className="field">
                  <label htmlFor="admin-evidence">Evidence reference (eval report)</label>
                  <input id="admin-evidence" value={evidence} onChange={(e) => setEvidence(e.target.value)} />
                  <small className="hint">Needed to raise the dial.</small>
                </div>
              </div>
              <div className="form-actions">
                <button type="submit" disabled={!isOwner()}>Save</button>
                {message && <span className="muted" role="status">{message}</span>}
              </div>
              {!isOwner() && <p className="muted">Only the business owner can change the AI autonomy dial.</p>}
            </form>
          </div>
        </>
      )}
    </div>
  );
}
