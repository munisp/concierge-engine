import { useEffect, useState } from "react";
import { api } from "../api";
import { fmtDateTime } from "../time";
import PagedTable from "./PagedTable";
import { newestFirst } from "../lists";

// DDPortugal TRK-06: guest e-mails of the last week that did not reach anyone.
type Notice = { booking_id: string; kind: string; recipients: string[]; subject: string; sent_at: string; follow_up?: string };
const KIND: Record<string, string> = { confirmation: "Confirmation", chauffeur: "Chauffeur details", cancellation: "Cancellation",
  on_the_way: "On the way", arrived: "Arrived", changed: "Booking updated" };

export default function EmailFollowUps() {
  const [list, setList] = useState<Notice[] | null>(null);
  useEffect(() => { api.get<{ notices: Notice[] }>("/v1/notices/follow-up?days=7").then((r) => setList(r.notices)).catch(() => setList(null)); }, []);
  if (!list || list.length === 0) return null;
  return (
    <div className="card">
      <h2>Guest e-mails to follow up ({list.length})</h2>
      <p className="muted">These did not reach the guest in the last 7 days. Call or message them, or fix the address on the booking.</p>
      <PagedTable>
        <thead><tr><th>When</th><th>E-mail</th><th>Booking</th><th>To</th><th>Why</th></tr></thead>
        <tbody>
          {newestFirst(list, "sent_at").map((n) => (
            <tr key={n.booking_id + n.kind + n.sent_at}>
              <td>{fmtDateTime(n.sent_at)}</td><td>{KIND[n.kind] ?? n.kind}</td><td>{n.booking_id.slice(0, 8).toUpperCase()}</td>
              <td>{n.recipients?.join(", ") || "—"}</td><td>{n.follow_up ? n.follow_up[0].toUpperCase() + n.follow_up.slice(1) : "—"}</td>
            </tr>
          ))}
        </tbody>
      </PagedTable>
    </div>
  );
}
