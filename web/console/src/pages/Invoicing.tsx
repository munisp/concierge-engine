import { useEffect, useState } from "react";
import { api } from "../api";
import { money } from "../types";
import ExportCSV from "../components/ExportCSV";
import PagedTable from "../components/PagedTable";
import { newestFirst } from "../lists";

// DDPortugal FIN-07: statements and direct bookings to invoice in the certified invoicing software, each
// partner's legal name and NIF, and the certified invoice number once it is made.
type Row = { kind: string; doc_id: string; reference: string; customer: string; tax_id: string; date: string; currency: string;
  net_minor: number; vat_minor: number; total_minor: number; vat_rate_pct: number; invoice?: string; invoiced_on?: string; problem?: string };
type Partner = { id: string; name: string };
type Billing = { party_id: string; legal_name: string; tax_id: string; country: string; address?: string; postcode?: string; city?: string; email?: string };

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const month = (d: Date) => d.toLocaleDateString("en-CA").slice(0, 7);

export default function Invoicing() {
  const [period, setPeriod] = useState(month(new Date()));
  const [rows, setRows] = useState<Row[]>([]);
  const [partners, setPartners] = useState<Partner[]>([]);
  const [bill, setBill] = useState<Billing | null>(null);
  const [ref, setRef] = useState<{ row: Row; number: string; issued_on: string } | null>(null);
  const [err, setErr] = useState(""); const [done, setDone] = useState("");
  const load = () => api.get<{ rows: Row[] }>(`/v1/folios/invoicing?period=${period}`).then((l) => setRows(l.rows)).catch((e) => setErr(msg(e)));
  useEffect(() => { void load(); }, [period]);
  useEffect(() => { api.get<Partner[]>("/v1/partners").then((l) => setPartners(Array.isArray(l) ? l : [])).catch(() => setPartners([])); }, []);
  async function openBilling(id: string) { try { setBill(await api.get<Billing>(`/v1/partners/${id}/billing`)); } catch (e) { setErr(msg(e)); } }
  async function saveBilling() {
    if (!bill) return; setErr(""); setDone("");
    try { await api.put(`/v1/partners/${bill.party_id}/billing`, bill); setBill(null); setDone("Invoicing details saved."); void load(); } catch (e) { setErr(msg(e)); }
  }
  async function issue(r: Row) {
    if (!window.confirm(`Issue the certified invoice for ${r.kind === "statement" ? "statement" : "booking"} ${r.reference} in InvoiceXpress now? A certified invoice cannot be deleted, only cancelled with a credit note.`)) return;
    setErr(""); setDone("");
    try {
      const out = await api.post<{ number: string }>("/v1/folios/invoice-issue", { period, kind: r.kind, doc_id: r.doc_id });
      setDone(`Invoice ${out.number} issued and saved.`); void load();
    } catch (e) { setErr(msg(e)); }
  }
  async function saveRef() {
    if (!ref) return; setErr(""); setDone("");
    try { await api.put("/v1/folios/invoice-ref", { doc_kind: ref.row.kind, doc_id: ref.row.doc_id, number: ref.number, issued_on: ref.issued_on }); setRef(null); setDone("Invoice number saved."); void load(); }
    catch (e) { setErr(msg(e)); }
  }
  const set = (p: Partial<Billing>) => bill && setBill({ ...bill, ...p });
  return (
    <div className="page">
      <h1>Invoicing</h1>
      <p className="muted">Everything to invoice for a month: issued partner statements and direct bookings, with net, VAT and total. Download the file for your accountant or certified invoicing software, then record each certified invoice number here.</p>
      {err && <p className="error">{err}</p>}{done && <p className="muted">{done}</p>}
      <div className="row" style={{ gap: 8, alignItems: "end" }}>
        <label htmlFor="inv-month">Month <input id="inv-month" type="month" value={period} onChange={(e) => setPeriod(e.target.value)} /></label>
        <ExportCSV list={`invoicing?period=${period}`} label="Download the invoicing file (CSV)" />
      </div>
      <div className="card">
        <PagedTable>
          <thead><tr><th>What</th><th>Customer</th><th>NIF</th><th>Date</th><th>Net</th><th>VAT</th><th>Total</th><th>Certified invoice</th><th /></tr></thead>
          <tbody>
            {rows.length === 0 && <tr><td colSpan={9} className="muted">Nothing to invoice for this month.</td></tr>}
            {newestFirst(rows, "date").map((r) => (
              <tr key={r.kind + r.doc_id}>
                <td>{r.kind === "statement" ? "Statement" : "Booking"} {r.reference}</td><td>{r.customer || "—"}</td>
                <td>{r.tax_id || (r.kind === "booking" ? "Final consumer" : "—")}{r.problem && <div className="error">{r.problem}</div>}</td>
                <td>{r.date}</td><td>{money(r.net_minor, r.currency)}</td><td>{money(r.vat_minor, r.currency)}{r.vat_rate_pct > 0 && ` (${r.vat_rate_pct}%)`}</td>
                <td>{money(r.total_minor, r.currency)}</td><td>{r.invoice ? `${r.invoice} · ${r.invoiced_on}` : "—"}</td>
                <td>{!r.invoice && !r.problem && <button className="small" onClick={() => void issue(r)}>Issue in InvoiceXpress</button>}{" "}<button className="secondary small" onClick={() => setRef({ row: r, number: r.invoice ?? "", issued_on: r.invoiced_on ?? new Date().toLocaleDateString("en-CA") })}>Invoice number</button></td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      </div>
      {ref && (
        <div className="card">
          <h3>Certified invoice for {ref.row.reference}</h3>
          <form className="form" onSubmit={(e) => { e.preventDefault(); void saveRef(); }}>
            <div className="form-grid">
              <div className="field">
                <label htmlFor="inv-number">Invoice number <span className="req">*</span></label>
                <input id="inv-number" required value={ref.number} onChange={(e) => setRef({ ...ref, number: e.target.value })} placeholder="e.g. FT 2027/41" />
                <small className="hint">As printed by the certified invoicing software.</small>
              </div>
              <div className="field">
                <label htmlFor="inv-date">Invoice date <span className="req">*</span></label>
                <input id="inv-date" type="date" required value={ref.issued_on} onChange={(e) => setRef({ ...ref, issued_on: e.target.value })} />
              </div>
            </div>
            <div className="form-actions">
              <button type="submit">Save</button>
              <button type="button" className="secondary" onClick={() => setRef(null)}>Cancel</button>
            </div>
          </form>
        </div>
      )}
      <div className="card">
        <h2>Partners' invoicing details</h2>
        <div className="form">
          <div className="form-grid">
            <div className="field">
              <label htmlFor="bill-partner">Partner</label>
              <select id="bill-partner" value={bill?.party_id ?? ""} onChange={(e) => e.target.value && void openBilling(e.target.value)}>
                <option value="">Choose a partner</option>
                {partners.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
              </select>
            </div>
          </div>
        </div>
        {bill && (
          <form className="form" onSubmit={(e) => { e.preventDefault(); void saveBilling(); }}>
            <fieldset className="form-section">
              <legend>Company</legend>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="bill-legal">Legal name</label>
                  <input id="bill-legal" autoComplete="organization" value={bill.legal_name ?? ""} onChange={(e) => set({ legal_name: e.target.value })} />
                </div>
                <div className="field">
                  <label htmlFor="bill-nif">NIF</label>
                  <input id="bill-nif" inputMode="numeric" value={bill.tax_id ?? ""} onChange={(e) => set({ tax_id: e.target.value })} />
                  <small className="hint">Tax number shown on the invoice.</small>
                </div>
                <div className="field">
                  <label htmlFor="bill-email">Invoice e-mail</label>
                  <input id="bill-email" type="email" autoComplete="email" value={bill.email ?? ""} onChange={(e) => set({ email: e.target.value })} />
                </div>
              </div>
            </fieldset>
            <fieldset className="form-section">
              <legend>Address</legend>
              <div className="form-grid">
                <div className="field span-2">
                  <label htmlFor="bill-address">Address</label>
                  <input id="bill-address" autoComplete="street-address" value={bill.address ?? ""} onChange={(e) => set({ address: e.target.value })} />
                </div>
                <div className="field">
                  <label htmlFor="bill-postcode">Postcode</label>
                  <input id="bill-postcode" autoComplete="postal-code" value={bill.postcode ?? ""} onChange={(e) => set({ postcode: e.target.value })} />
                </div>
                <div className="field">
                  <label htmlFor="bill-city">City</label>
                  <input id="bill-city" autoComplete="address-level2" value={bill.city ?? ""} onChange={(e) => set({ city: e.target.value })} />
                </div>
                <div className="field">
                  <label htmlFor="bill-country">Country</label>
                  <input id="bill-country" maxLength={2} autoComplete="country" value={bill.country ?? "PT"} onChange={(e) => set({ country: e.target.value.toUpperCase() })} />
                  <small className="hint">Two-letter code, e.g. PT.</small>
                </div>
              </div>
            </fieldset>
            <div className="form-actions">
              <button type="submit">Save details</button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
}
