import { useState } from "react";
import { api } from "../api";

// DDPortugal FLTAPI-03: make this booking follow its flight, so delays move the pick-up.
export default function FollowFlight({ bookingID, onError }: { bookingID: string; onError: (m: string) => void }) {
  const [open, setOpen] = useState(false);
  const [origin, setOrigin] = useState("");
  const [done, setDone] = useState("");
  async function follow() {
    try {
      const out = await api.post<{ already_following?: boolean }>(`/v1/bookings/${bookingID}/follow-flight`, { origin: origin.trim().toUpperCase() });
      setDone(out.already_following ? "Already following its flight." : "Following the flight.");
      setOpen(false);
    } catch (e) { onError(e instanceof Error ? e.message : String(e)); }
  }
  if (done) return <span className="muted"> {done} </span>;
  if (!open) return <button className="secondary" onClick={() => setOpen(true)}>Follow flight</button>;
  return (
    <span className="row" style={{ gap: 4, display: "inline-flex" }}>
      <input value={origin} maxLength={3} onChange={(e) => setOrigin(e.target.value)} placeholder="From (e.g. LHR)" style={{ width: 110 }} />
      <button className="small" onClick={() => void follow()}>Follow</button>
      <button className="secondary small" onClick={() => setOpen(false)}>Cancel</button>
    </span>
  );
}
