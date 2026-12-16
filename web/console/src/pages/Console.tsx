import { useEffect, useState } from "react";
import { api, getTenantId } from "../api";
import type { HandoffItem, Message } from "../types";
import { fmtDateTime, fmtTime } from "../time";

// Concierge console v0 (AI spec 5): thread view + handoff brief +
// approve / edit / reject. The human replies as the tenant from the same
// thread, then can hand back to the AI ("return to AI").
// The AI's guardrails explain a held reply in engineer's terms
// ("factuality: numeric claim '2027' not in tool outputs"). Staff see a
// plain sentence; the raw text stays one click away (audit BUG-12).
const PLAIN: [RegExp, (m: RegExpMatchArray) => string][] = [
  [/factuality: numeric claim '([^']*)'/i, (m) => `The AI mentioned "${m[1]}" but couldn't check it against the booking system.`],
  [/policy: availability guarantee/i, () => "The AI was about to promise availability you haven't confirmed."],
  [/policy: refund promise/i, () => "The AI was about to promise a refund; a person has to confirm refunds."],
  [/privacy: foreign conversation/i, () => "The reply mentioned another guest's conversation."],
  [/schema: tool JSON leaked|tool JSON leaked/i, () => "The reply contained raw system data."],
  [/internal jargon(?: leaked)?: (.*)/i, (m) => `The reply used internal wording ("${m[1]}").`],
  [/emoji-slop/i, () => "The reply had too many emoji for your brand's tone."],
  [/too long|over-long/i, () => "The reply was too long."],
  [/empty reply/i, () => "The AI had no reply to give."],
  [/escalation decision mismatch/i, () => "The AI wasn't sure whether to hand this to a person."],
];

export function plainReason(reason: string): string {
  const parts = reason.split(/;\s*/).map((r) => r.trim()).filter(Boolean);
  const out = parts.map((r) => {
    for (const [re, say] of PLAIN) {
      const m = r.match(re);
      if (m) return say(m);
    }
    return "";
  }).filter(Boolean);
  return out.length ? Array.from(new Set(out)).join(" ") : reason;
}

export default function Console() {
  const [queue, setQueue] = useState<HandoffItem[]>([]);
  const [selected, setSelected] = useState<HandoffItem | null>(null);
  const [timeline, setTimeline] = useState<Message[]>([]);
  const [draft, setDraft] = useState("");
  const [error, setError] = useState("");

  async function refresh() {
    try {
      setQueue(await api.get<HandoffItem[]>("/v1/handoffs"));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  useEffect(() => {
    refresh();
    const t = setInterval(refresh, 5000);
    return () => clearInterval(t);
  }, []);

  async function open(item: HandoffItem) {
    setSelected(item);
    try {
      setTimeline(await api.get<Message[]>(`/v1/conversations/${item.conversation_id}/timeline`));
    } catch {
      setTimeline([]);
    }
  }

  async function resolve(id: string, resolution: string) {
    await api.post(`/v1/handoffs/${id}/resolve`, { resolution, owner: "staff:console" });
    setSelected(null);
    await refresh();
  }

  async function sendStaffReply() {
    if (!selected || !draft.trim()) return;
    await api.post(`/v1/conversations/${selected.conversation_id}/messages`, {
      author: "HUMAN_STAFF", body: draft,
    });
    setDraft("");
    await open(selected);
  }

  return (
    <div>
      <h1>Concierge console</h1>
      {!getTenantId() && <p className="error">Set a tenant in Admin first.</p>}
      {error && <p className="error">{error}</p>}
      <div className="row">
        <div>
          <h2>Handoff queue</h2>
          {queue.length === 0 && <p className="muted">Queue clear.</p>}
          {queue.map((h) => (
            <div key={h.id} className="card" onClick={() => open(h)} style={{ cursor: "pointer" }}>
              <span className={`badge ${h.status}`}>{h.trigger}</span>{" "}
              <strong>{plainReason(h.reason)}</strong>
              <p className="muted">{fmtDateTime(h.created_at)}</p>
            </div>
          ))}
        </div>
        <div style={{ flex: 2 }}>
          {selected ? (
            <div className="card">
              <h2>Handoff brief</h2>
              <p><strong>Why a person is needed:</strong> {plainReason(selected.reason)}</p>
              {plainReason(selected.reason) !== selected.reason && (
                <details className="muted"><summary>Technical detail</summary>{selected.trigger} · {selected.reason}</details>
              )}
              <p className="muted">{selected.brief.message_count} messages in thread</p>
              <ul>
                {selected.brief.recent_messages.map((m, i) => <li key={i}>{m}</li>)}
              </ul>
              <h3>Thread</h3>
              <div className="thread">
                {timeline.map((m) => (
                  <div key={m.id} className={`msg ${m.author}`}>
                    <div className="who">{m.author} · {fmtTime(m.sent_at)}</div>
                    <div>{m.body}</div>
                  </div>
                ))}
              </div>
              <p />
              <textarea rows={2} value={draft} onChange={(e) => setDraft(e.target.value)}
                placeholder="Reply as the tenant…" />
              <p />
              <div className="row">
                <button onClick={sendStaffReply}>Send reply</button>
                <button className="secondary" onClick={() => resolve(selected.id, "RESOLVED")}>
                  Return to AI
                </button>
                <button className="danger" onClick={() => resolve(selected.id, "REJECTED")}>
                  Reject action
                </button>
              </div>
            </div>
          ) : (
            <p className="muted">Select a handoff to view the structured brief.</p>
          )}
        </div>
      </div>
    </div>
  );
}
