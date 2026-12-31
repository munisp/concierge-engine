import { useState } from "react";
import { api, errStatus } from "../api";

// Manual bug #6 (2026-12-31): cancel a confirmed booking from the console. It uses the same cancellation as
// everywhere else: the business's cancellation policy sets any fee, a partner's open statement is adjusted,
// a trip not yet under way is called off and the guest gets the cancellation e-mail (if guest e-mails are on).
type Charge = { kind: string; fee_minor: number; fee_pct: number; booking_minor: number; currency: string; billed_to: string };
const money = (minor: number, cur: string) => {
  try { return new Intl.NumberFormat(undefined, { style: "currency", currency: cur }).format(minor / 100); }
  catch { return `${(minor / 100).toFixed(2)} ${cur}`; }
};
const KIND: Record<string, string> = { free: "No fee", late: "Late cancellation fee", no_show: "No-show fee" };

export default function CancelBooking({ bookingID, requestID, onError, onDone }:
  { bookingID: string; requestID?: string; onError: (m: string) => void; onDone?: () => void }) {
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState("");
  if (!requestID) return null;
  async function cancel() {
    if (!window.confirm("Cancel this booking? The business's cancellation policy decides any fee, and the guest is told the booking is cancelled.")) return;
    setBusy(true);
    try {
      await api.post(`/v1/requests/${requestID}/transition`, { to: "CANCELLED" });
      let words = "Booking cancelled.";
      try {
        const c = await api.get<Charge>(`/v1/bookings/${bookingID}/cancellation`);
        words += c.fee_minor > 0
          ? ` ${KIND[c.kind] ?? "Fee"}: ${money(c.fee_minor, c.currency)} (${c.fee_pct}%)${c.billed_to === "partner_statement" ? ", on the partner's statement" : ""}.`
          : " No cancellation fee.";
      } catch { /* no charge recorded */ }
      setDone(words);
      onDone?.();
    } catch (e) {
      onError(errStatus(e) === 409 ? "This booking can no longer be cancelled here: its trip has already started or it was cancelled before." : String(e));
    } finally { setBusy(false); }
  }
  if (done) return <span className="muted" role="status">{done}</span>;
  return <button className="secondary small danger" disabled={busy} onClick={() => void cancel()}>{busy ? "Cancelling…" : "Cancel booking"}</button>;
}
