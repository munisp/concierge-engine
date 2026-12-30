import { useBusinessCurrency } from "../currency";
import { useCallback, useEffect, useState } from "react";
import Stats from "../components/Stats";
import { api } from "../api";
import PagedTable from "../components/PagedTable";
import { newestFirst } from "../lists";

// Referral network (Phase 3): cross-tenant demand handoffs with commission
// settlement — the network-effect KPI surface.

type Referral = {
  id: string;
  referring_tenant_id: string;
  receiving_tenant_id: string;
  client_name: string;
  client_contact: string;
  request_summary: string;
  est_value_minor: number;
  currency: string;
  fee_pct: number;
  state: string;
  commission_minor?: number;
};

type Metrics = {
  offered: number;
  accepted: number;
  settled: number;
  accept_rate: number;
  commission_earned_minor: number;
  commission_paid_minor: number;
};

export default function Referrals() {
  const biz = useBusinessCurrency();
  const [referrals, setReferrals] = useState<Referral[]>([]);
  const [metrics, setMetrics] = useState<Metrics | null>(null);
  const [receiver, setReceiver] = useState("");
  const [clientName, setClientName] = useState("");
  const [clientContact, setClientContact] = useState("");
  const [summary, setSummary] = useState("");
  const [estValue, setEstValue] = useState("");
  const [error, setError] = useState("");
  const valueBad = estValue.trim() !== "" && !(parseFloat(estValue) >= 0);

  const load = useCallback(async () => {
    try {
      setReferrals(await api.get<Referral[]>("/v1/referrals"));
      setMetrics(await api.get<Metrics>("/v1/referrals/metrics"));
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "load failed");
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function offer() {
    try {
      await api.post("/v1/referrals", {
        receiving_tenant_id: receiver,
        client_name: clientName,
        client_contact: clientContact,
        request_summary: summary,
        est_value_minor: Math.round(parseFloat(estValue) * 100),
        currency: biz,
        idempotency_key: `console-${Date.now()}`,
      });
      setClientName("");
      setClientContact("");
      setSummary("");
      setEstValue("");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "offer failed");
    }
  }

  async function act(id: string, action: "accept" | "decline") {
    try {
      await api.post(`/v1/referrals/${id}/${action}`, action === "decline" ? { reason: "console" } : {});
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : `${action} failed`);
    }
  }

  return (
    <div>
      <h1>Referral network</h1>
      {error && <p className="error">{error}</p>}
      {metrics && (
        <Stats items={[
          { label: "Offered", value: metrics.offered },
          { label: "Accepted", value: metrics.accepted },
          { label: "Settled", value: metrics.settled },
          { label: "Accept rate", value: `${(metrics.accept_rate * 100).toFixed(0)}%` },
          { label: "Commission earned", value: `€${(metrics.commission_earned_minor / 100).toFixed(2)}` },
          { label: "Commission paid", value: `€${(metrics.commission_paid_minor / 100).toFixed(2)}` },
        ]} />
      )}

      <section className="card">
        <h2>Offer a referral</h2>
        <form className="form" onSubmit={(e) => { e.preventDefault(); if (receiver && clientContact && summary && !valueBad) void offer(); }} noValidate>
          <div className="form-grid">
            <div className="field span-2">
              <label htmlFor="ref-receiver">Receiving business ID <span className="req">*</span></label>
              <input id="ref-receiver" required placeholder="receiving tenant id" value={receiver} onChange={(e) => setReceiver(e.target.value)} />
              <small className="hint">The business you are passing this client to.</small>
            </div>
            <div className="field">
              <label htmlFor="ref-name">Client name</label>
              <input id="ref-name" placeholder="client name" value={clientName} onChange={(e) => setClientName(e.target.value)} />
            </div>
            <div className="field">
              <label htmlFor="ref-contact">Client contact <span className="req">*</span></label>
              <input id="ref-contact" required placeholder="client contact" value={clientContact} onChange={(e) => setClientContact(e.target.value)} />
              <small className="hint">Phone or e-mail.</small>
            </div>
            <div className="field span-2">
              <label htmlFor="ref-summary">What they need <span className="req">*</span></label>
              <textarea id="ref-summary" required rows={2} placeholder="request summary" value={summary} onChange={(e) => setSummary(e.target.value)} />
            </div>
            <div className="field">
              <label htmlFor="ref-value">Estimated value ({biz})</label>
              <input id="ref-value" type="number" min={0} step="0.01" inputMode="decimal" placeholder={`est. value (${biz})`} value={estValue} onChange={(e) => setEstValue(e.target.value)} aria-invalid={valueBad} />
              {valueBad && <small className="field-error">Enter an amount of 0 or more.</small>}
            </div>
          </div>
          <div className="form-actions">
            <button type="submit" disabled={!receiver || !clientContact || !summary || valueBad}>Offer</button>
          </div>
        </form>
      </section>

      <section>
        <h2>Referrals</h2>
        <PagedTable>
          <thead>
            <tr><th>Client</th><th>Summary</th><th>Est. value</th><th>Fee</th><th>State</th><th>Commission</th><th /></tr>
          </thead>
          <tbody>
            {newestFirst(referrals).map((r) => (
              <tr key={r.id}>
                <td>{r.client_name}</td>
                <td>{r.request_summary}</td>
                <td>€{(r.est_value_minor / 100).toFixed(2)}</td>
                <td>{(r.fee_pct * 100).toFixed(0)}%</td>
                <td>{r.state}</td>
                <td>{r.commission_minor ? `€${(r.commission_minor / 100).toFixed(2)}` : "—"}</td>
                <td>
                  {r.state === "OFFERED" && (
                    <>
                      <button onClick={() => void act(r.id, "accept")}>Accept</button>
                      <button onClick={() => void act(r.id, "decline")}>Decline</button>
                    </>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      </section>
    </div>
  );
}
