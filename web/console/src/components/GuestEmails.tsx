import { useState } from "react";
import { api, apiFetch } from "../api";
import { fmtDateTime } from "../time";
import PagedTable from "./PagedTable";
import { newestFirst } from "../lists";

// DDPortugal guest e-mails for one booking: what was sent, a preview in English or Portuguese, and send again.
type Notice = { key: string; kind: string; lang: string; recipients: string[]; status: string; subject: string; sent_at: string; delivery?: string; follow_up?: string; channel?: string };
const KINDS: [string, string][] = [["confirmation", "Booking confirmation"], ["chauffeur", "Chauffeur details"],
  ["on_the_way", "Chauffeur on the way"], ["arrived", "Chauffeur arrived"], ["changed", "Booking updated"], ["cancellation", "Cancellation"]];
const STATUS: Record<string, string> = { sent: "Sent", sandbox: "Test mode (not delivered)",
  "skipped:no-phone": "Not sent: no phone number", "skipped:no-adapter": "Not sent: this channel is not set up" };
// The send result in plain words: never the mail provider's own error text (manual bug #12).
function resultText(status: string): string {
  if (STATUS[status]) return STATUS[status];
  if (status.startsWith("held")) return "Held back: the mail service was busy. Use Send again later.";
  if (status.startsWith("failed")) return "Not sent: the message service didn't accept it. Use Send again later.";
  if (status.startsWith("skipped")) return "Not sent";
  return status;
}
const CHANNEL: Record<string, string> = { email: "E-mail", whatsapp: "WhatsApp", sms: "SMS" };
const DELIVERY: Record<string, string> = { delivered: "Delivered", read: "Opened", failed: "Not delivered", sent: "Sent" };

export default function GuestEmails({ bookingID, onError }: { bookingID: string; onError: (m: string) => void }) {
  const [open, setOpen] = useState(false);
  const [rows, setRows] = useState<Notice[]>([]);
  const [preview, setPreview] = useState("");
  const load = () => void api.get<Notice[]>(`/v1/bookings/${bookingID}/notices`).then(setRows).catch((e) => onError(String(e)));
  async function show(kind: string, lang: string) {
    const r = await apiFetch(`/v1/bookings/${bookingID}/notices/${kind}/preview?lang=${lang}`);
    if (!r.ok) { onError("Couldn't show the preview. Please try again."); return; }
    setPreview(await r.text());
  }
  const ref = bookingID.slice(0, 8).toUpperCase();
  async function download(kind: string, name: string) {
    const r = await apiFetch(`/v1/bookings/${bookingID}/notices/${kind}/files/${name}`);
    if (!r.ok) { onError(r.status === 404 ? "This file needs a pick-up time on the booking." : "Couldn't download the file. Please try again."); return; }
    const url = URL.createObjectURL(await r.blob());
    const a = document.createElement("a");
    a.href = url; a.download = name; a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  async function send(kind: string, label: string) {
    if (!window.confirm(`Send the "${label}" e-mail for this booking again now?`)) return;
    try { await api.post(`/v1/bookings/${bookingID}/notices/${kind}`); load(); } catch (e) { onError(String(e)); }
  }
  if (!open) return <button className="secondary small" onClick={() => { setOpen(true); load(); }}>Guest e-mails</button>;
  return (
    <div className="card" style={{ marginTop: 8 }}>
      <div className="row" style={{ justifyContent: "space-between" }}>
        <strong>Guest e-mails</strong>
        <button className="secondary small" onClick={() => { setOpen(false); setPreview(""); }}>Close</button>
      </div>
      {rows.length === 0 ? <p className="muted">None sent yet.</p> : (
        <PagedTable>
          <thead><tr><th>When</th><th>By</th><th>Message</th><th>To</th><th>Result</th><th>Delivery</th></tr></thead>
          <tbody>{newestFirst(rows, "sent_at").map((n) => (
            <tr key={n.key}>
              <td>{fmtDateTime(n.sent_at)}</td>
              <td>{CHANNEL[n.channel ?? "email"] ?? n.channel}</td>
              <td>{n.subject}</td>
              <td>{n.recipients.join(", ") || "—"}</td>
              <td>{resultText(n.status)}</td>
              <td>{n.delivery ? (DELIVERY[n.delivery] ?? n.delivery) : "—"}{n.follow_up && <div className="error">Follow up: {n.follow_up}</div>}</td>
            </tr>
          ))}</tbody>
        </PagedTable>
      )}
      {KINDS.map(([k, label]) => (
        <div key={k} className="row" style={{ gap: 6, alignItems: "center", marginTop: 6 }}>
          <span style={{ minWidth: 170 }}>{label}</span>
          <button className="secondary small" onClick={() => void show(k, "en")}>Preview (English)</button>
          <button className="secondary small" onClick={() => void show(k, "pt")}>Preview (Português)</button>
          <button className="small" onClick={() => void send(k, label)}>Send again</button>
          {k === "confirmation" && <>
            <button className="secondary small" onClick={() => void download(k, `Reservation_${ref}.pdf`)}>Reservation PDF</button>
            <button className="secondary small" onClick={() => void download(k, `confirmation-${ref}.ics`)}>Calendar file</button>
          </>}
        </div>
      ))}
      {preview && <iframe title="E-mail preview" sandbox="" srcDoc={preview} style={{ width: "100%", height: 560, border: "1px solid #ddd", marginTop: 8 }} />}
    </div>
  );
}
