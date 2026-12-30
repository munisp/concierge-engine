import { useEffect, useState } from "react";
import { api } from "../api";
import { money } from "../types";
import ExportCSV from "../components/ExportCSV";
import PagedTable from "../components/PagedTable";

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
        <label>Month <input type="month" value={period} onChange={(e) => setPeriod(e.target.value)} /></label>
        <ExportCSV list={`invoicing?period=${period}`} label="Download the invoicing file (CSV)" />
      </div>
      <div className="card">
        <PagedTable>
          <thead><tr><th>What</th><th>Customer</th><th>NIF</th><th>Date</th><th>Net</th><th>VAT</th><th>Total</th><th>Certified invoice</th><th /></tr></thead>
          <tbody>
            {rows.length === 0 && <tr><td colSpan={9} className="muted">Nothing to invoice for this month.</td></tr>}
            {rows.map((r) => (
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
          <label>Invoice number <input value={ref.number} onChange={(e) => setRef({ ...ref, number: e.target.value })} placeholder="e.g. FT 2027/41" /></label>
          <label>Invoice date <input type="date" value={ref.issued_on} onChange={(e) => setRef({ ...ref, issued_on: e.target.value })} /></label>
          <p><button onClick={() => void saveRef()}>Save</button> <button className="secondary" onClick={() => setRef(null)}>Cancel</button></p>
        </div>
      )}
      <div className="card">
        <h2>Partners' invoicing details</h2>
        <label>Partner <select value={bill?.party_id ?? ""} onChange={(e) => e.target.value && void openBilling(e.target.value)}>
          <option value="">Choose a partner</option>
          {partners.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select></label>
        {bill && (
          <div className="row" style={{ gap: 8, flexWrap: "wrap" }}>
            <label>Legal name <input value={bill.legal_name ?? ""} onChange={(e) => set({ legal_name: e.target.value })} /></label>
            <label>NIF <input value={bill.tax_id ?? ""} onChange={(e) => set({ tax_id: e.target.value })} style={{ width: 130 }} /></label>
            <label>Country <input value={bill.country ?? "PT"} onChange={(e) => set({ country: e.target.value.toUpperCase() })} style={{ width: 60 }} /></label>
            <label>Address <input value={bill.address ?? ""} onChange={(e) => set({ address: e.target.value })} /></label>
            <label>Postcode <input value={bill.postcode ?? ""} onChange={(e) => set({ postcode: e.target.value })} style={{ width: 100 }} /></label>
            <label>City <input value={bill.city ?? ""} onChange={(e) => set({ city: e.target.value })} /></label>
            <label>Invoice e-mail <input value={bill.email ?? ""} onChange={(e) => set({ email: e.target.value })} /></label>
            <button onClick={() => void saveBilling()}>Save details</button>
          </div>
        )}
      </div>
    </div>
  );
}
