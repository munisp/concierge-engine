import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import PagedTable from "../components/PagedTable";

// Aging (Phase 69): the operator's receivables queue — the Phase 67
// derived aging view as a first-class console page. Every number is
// computed server-side from live ISSUED folios against the tenant's
// payment terms on every load; there is no aging table to disagree
// with the statements. Currencies are never blended.

type AgingRow = {
  partner_id: string;
  partner_name: string;
  currency: string;
  terms_days: number;
  open_folios: number;
  current_minor: number;
  overdue_1_7_minor: number;
  overdue_8_30_minor: number;
  overdue_30_plus_minor: number;
  total_minor: number; // outstanding receivable (after partial payments)
  collected_minor: number; // already paid against the row's open folios
  oldest_overdue_days: number;
  disputed_folios?: number; // DDPortugal FIN-06
  disputed_minor?: number;
};

type AgingReport = { terms_days: number; rows: AgingRow[] };

type DunningReceipt = { sent: number; skipped: number };

const minor = (n: number) => (n / 100).toFixed(2);

export default function Aging() {
  const [report, setReport] = useState<AgingReport | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [receipt, setReceipt] = useState<DunningReceipt | null>(null);

  const load = useCallback(async () => {
    try {
      setReport(await api.get<AgingReport>("/v1/folios/aging"));
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "aging unavailable");
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function runDunning() {
    setBusy(true);
    setReceipt(null);
    try {
      // The receipt is verbatim: how many reminders the channel adapter
      // actually accepted vs recorded with a skip/failure status.
      setReceipt(await api.post<DunningReceipt>("/v1/dunning/run", {}));
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Couldn't send the reminders.");
    } finally {
      setBusy(false);
    }
  }

  if (error && !report) {
    return (
      <section>
        <h1>Receivables aging</h1>
        <p className="error">{error}</p>
      </section>
    );
  }
  if (!report) return <section><p>Loading…</p></section>;

  const rows = report.rows ?? [];
  // Per-currency totals — never blended across currencies.
  const byCurrency = new Map<string, { total: number; overdue: number; worst: number; collected: number }>();
  for (const r of rows) {
    const overdue = r.overdue_1_7_minor + r.overdue_8_30_minor + r.overdue_30_plus_minor;
    const agg = byCurrency.get(r.currency) ?? { total: 0, overdue: 0, worst: 0, collected: 0 };
    agg.total += r.total_minor;
    agg.overdue += overdue;
    agg.collected += r.collected_minor;
    if (r.overdue_30_plus_minor > 0) agg.worst += r.overdue_30_plus_minor;
    byCurrency.set(r.currency, agg);
  }

  return (
    <section>
      <div className="page-head">
        <h1>Receivables aging</h1>
        <span className="row" style={{ gap: 8, alignItems: "center" }}>
          {receipt && (
            <span className="muted">
              Reminders: {receipt.sent} sent · {receipt.skipped} not sent
            </span>
          )}
          <button disabled={busy} onClick={() => void runDunning()}>
            {busy ? "Sending…" : "Send payment reminders now"}
          </button>
        </span>
      </div>
      <p className="muted">
        Issued partner statements against {report.terms_days}-day payment terms, worked out afresh each time
        you open this page. Disputed statements get no reminders until resolved. Manage a partner's statements under <Link to="/partners">Partners</Link>.
      </p>

      {byCurrency.size > 0 && (
        <div className="card row" style={{ gap: 24, flexWrap: "wrap" }}>
          {[...byCurrency.entries()].map(([cur, agg]) => (
            <span key={cur}>
              {cur}: <strong>{minor(agg.total)}</strong> outstanding
              {agg.collected > 0 && <span className="muted"> · {minor(agg.collected)} collected</span>}
              {agg.overdue > 0 && <> · <span className="error">{minor(agg.overdue)} overdue</span></>}
              {agg.worst > 0 && <> · <span className="error">{minor(agg.worst)} 30+ days</span></>}
            </span>
          ))}
        </div>
      )}

      <PagedTable>
        <thead>
          <tr>
            <th>Partner</th><th>Currency</th><th>Open statements</th><th>Current</th>
            <th>1–7d</th><th>8–30d</th><th>30+d</th><th>Total</th><th>Disputed</th><th>Oldest</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.partner_id + "/" + r.currency}>
              <td><strong>{r.partner_name || r.partner_id}</strong></td>
              <td>{r.currency}</td>
              <td>{r.open_folios}</td>
              <td>{minor(r.current_minor)}</td>
              <td className={r.overdue_1_7_minor > 0 ? "error" : "muted"}>{minor(r.overdue_1_7_minor)}</td>
              <td className={r.overdue_8_30_minor > 0 ? "error" : "muted"}>{minor(r.overdue_8_30_minor)}</td>
              <td className={r.overdue_30_plus_minor > 0 ? "error" : "muted"}>{minor(r.overdue_30_plus_minor)}</td>
              <td><strong>{minor(r.total_minor)}</strong></td>
              <td className={r.disputed_minor ? "error" : "muted"}>
                {r.disputed_minor ? `${minor(r.disputed_minor)} (${r.disputed_folios})` : "—"}
              </td>
              <td className={r.oldest_overdue_days > 0 ? "error" : "muted"}>
                {r.oldest_overdue_days > 0 ? `${r.oldest_overdue_days}d overdue` : "in terms"}
              </td>
            </tr>
          ))}
          {rows.length === 0 && (
            <tr><td colSpan={10} className="muted">Nothing outstanding — no issued, unsettled statements.</td></tr>
          )}
        </tbody>
      </PagedTable>
      {error && <p className="error">{error}</p>}
    </section>
  );
}
