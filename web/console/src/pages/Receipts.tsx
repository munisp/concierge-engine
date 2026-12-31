import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { fmtDateTime } from "../time";
import PagedTable from "../components/PagedTable";
import PagedList from "../components/PagedList";
import { newestFirst } from "../lists";

// Phase 12 receipts / SLA board: channel delivery health — per-status
// counts, recent failed deliveries correlated to cases, a message-id
// lifecycle lookup, and the full delivery evidence for one case.

type Receipt = {
  id: string;
  channel: string;
  external_ref: string;
  status: string;
  at: string;
};

type FailureRow = {
  receipt: Receipt;
  case_id?: string;
};

type CaseTimeline = {
  case_id: string;
  messages: Record<string, Receipt[]>;
};

const STATUSES = ["sent", "delivered", "read", "failed"];
const STATUS_LABEL: Record<string, string> = { sent: "Sent", delivered: "Delivered", read: "Read", failed: "Not delivered" };
const CHANNEL_LABEL: Record<string, string> = { whatsapp: "WhatsApp", email: "E-mail", sms: "SMS", telegram: "Telegram", web: "Website chat" };
const statusLabel = (s: string) => STATUS_LABEL[s] ?? s;
const channelLabel = (c: string) => CHANNEL_LABEL[c?.toLowerCase()] ?? c;
// Newest receipt time in a message's history, so the most recently active message shows first.
const latest = (rs: Receipt[]) => Math.max(0, ...rs.map((r) => Date.parse(r.at) || 0));

export default function Receipts() {
  const [counts, setCounts] = useState<Record<string, number>>({});
  const [failures, setFailures] = useState<FailureRow[]>([]);
  const [err, setErr] = useState("");

  const [ref, setRef] = useState("");
  const [lifecycle, setLifecycle] = useState<Receipt[] | null>(null);

  const [caseId, setCaseId] = useState("");
  const [timeline, setTimeline] = useState<CaseTimeline | null>(null);

  const load = () => {
    api.get<Record<string, number>>("/v1/channels/receipts-counts").then(setCounts).catch((e) => setErr(String(e)));
    api.get<FailureRow[]>("/v1/channels/receipts-failures?limit=20").then(setFailures).catch((e) => setErr(String(e)));
  };
  useEffect(() => { load(); }, []);

  const lookup = async () => {
    setErr(""); setLifecycle(null);
    try {
      setLifecycle(await api.get<Receipt[]>(`/v1/channels/receipts?external_ref=${encodeURIComponent(ref)}`));
    } catch (e) { setErr(String(e)); }
  };

  const loadCase = async () => {
    setErr(""); setTimeline(null);
    try {
      setTimeline(await api.get<CaseTimeline>(`/v1/channels/receipts-case?case_id=${encodeURIComponent(caseId)}`));
    } catch (e) { setErr(String(e)); }
  };

  // Each message gets a "sent" receipt, then "delivered", then maybe "read", so the counts overlap: the rate
  // is messages delivered (a read one was delivered too) out of messages sent (manual bug #14).
  const sent = Math.max(counts.sent ?? 0, (counts.delivered ?? 0) + (counts.failed ?? 0));
  const reached = Math.max(counts.delivered ?? 0, counts.read ?? 0);
  const deliveredPct = sent > 0 ? Math.min(100, Math.round((100 * reached) / sent)) : null;

  return (
    <section>
      <h1>Receipts &amp; SLA</h1>
      {err && <p className="error">{err}</p>}

      <div className="cards">
        {STATUSES.map((s) => (
          <div key={s} className={`card ${s === "failed" && (counts.failed ?? 0) > 0 ? "card-alert" : ""}`}>
            <div className="card-value">{counts[s] ?? 0}</div>
            <div className="card-label">{statusLabel(s)}</div>
          </div>
        ))}
        <div className="card">
          <div className="card-value">{deliveredPct === null ? "—" : `${deliveredPct}%`}</div>
          <div className="card-label">delivered of sent</div>
        </div>
      </div>

      <h2>Failed deliveries</h2>
      {failures.length === 0 ? <p>No failed deliveries — every approved reply reached its channel.</p> : (
        <PagedTable>
          <thead><tr><th>Channel</th><th>Case</th><th>At</th></tr></thead>
          <tbody>
            {newestFirst(failures.map((f) => ({ ...f, at: f.receipt.at })), "at").map((f) => (
              <tr key={f.receipt.id}>
                <td>{channelLabel(f.receipt.channel)}</td>
                <td>{f.case_id
                  ? <Link to={`/cases?id=${f.case_id}`}>Open the case</Link>
                  : "Not linked to a case (automatic message)"}</td>
                <td>{fmtDateTime(f.receipt.at)}</td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      )}

      <h2>Message lifecycle lookup</h2>
      <form className="form" onSubmit={(e) => { e.preventDefault(); if (ref) void lookup(); }}>
        <div className="form-grid">
          <div className="field">
            <label htmlFor="rc-ref">Message reference <span className="req">*</span></label>
            <input id="rc-ref" required value={ref} onChange={(e) => setRef(e.target.value)} placeholder="as shown by the message service" />
          </div>
        </div>
        <div className="form-actions"><button type="submit" disabled={!ref}>Lookup</button></div>
      </form>
      {lifecycle && (lifecycle.length === 0 ? <p>No receipts for that message.</p> : (
        <ol>
          {lifecycle.map((r) => (
            <li key={r.id}><strong>{statusLabel(r.status)}</strong> — {fmtDateTime(r.at)} ({channelLabel(r.channel)})</li>
          ))}
        </ol>
      ))}

      <h2>Case delivery evidence</h2>
      <form className="form" onSubmit={(e) => { e.preventDefault(); if (caseId) void loadCase(); }}>
        <div className="form-grid">
          <div className="field">
            <label htmlFor="rc-case">Case id <span className="req">*</span></label>
            <input id="rc-case" required value={caseId} onChange={(e) => setCaseId(e.target.value)} />
          </div>
        </div>
        <div className="form-actions"><button type="submit" disabled={!caseId}>Load</button></div>
      </form>
      {timeline && (Object.keys(timeline.messages).length === 0
        ? <p>No channel messages linked to this case yet.</p>
        : <PagedList items={Object.entries(timeline.messages).sort(([, a], [, b]) => latest(b) - latest(a))} render={([mref, rcs], i) => (
          <div key={mref}>
            <strong>Message {i + 1}</strong>
            <ol>
              {rcs.map((r) => (
                <li key={r.id}><strong>{statusLabel(r.status)}</strong> — {fmtDateTime(r.at)}</li>
              ))}
            </ol>
          </div>
        )} />)}
    </section>
  );
}
