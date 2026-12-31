import { useEffect, useState } from "react";
import { api, getTenantId } from "../api";
import type { HandoffItem, Message } from "../types";
import { fmtDateTime, fmtTime } from "../time";
import PagedList from "../components/PagedList";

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
  [/^value\b|value threshold|high[- ]value/i, () => "The booking is worth more than the AI may handle on its own."],
  [/confidence/i, () => "The AI wasn't confident enough to reply on its own."],
  [/escalation decision mismatch/i, () => "The AI wasn't sure whether to hand this to a person."],
];

export function plainReason(reason: string): string {
  const parts = reason.split(/;\s*/).map((r) => r.trim()).filter(Boolean);
  // Several unchecked numbers read as one sentence, not one per number.
  const nums = parts.map((r) => r.match(/factuality: numeric claim '([^']*)'/i)?.[1]).filter(Boolean) as string[];
  const numSentence = nums.length > 1
    ? `The AI mentioned ${nums.slice(0, -1).map((n) => `"${n}"`).join(", ")} and "${nums[nums.length - 1]}" but couldn't check them against the booking system.`
    : "";
  const out = parts.map((r) => {
    if (numSentence && /factuality: numeric claim/i.test(r)) return numSentence;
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

  const WHO: Record<string, string> = { CLIENT: "Guest", AI: "AI assistant", AI_AGENT: "AI assistant", HUMAN_STAFF: "You (staff)", SYSTEM: "System" };
  const TRIGGER: Record<string, string> = { POLICY: "Held reply", ESCALATION: "Asked for a person", LOW_CONFIDENCE: "AI unsure",
    CONFIDENCE: "AI unsure", VALUE: "High-value booking", SENTIMENT: "Unhappy guest", SLA: "Waiting too long",
    COMPLAINT: "Complaint", HUMAN: "Asked for a person" };
  return (
    <div className="desk">
      <div className="desk-head">
        <div>
          <h1>Concierge desk</h1>
          <p className="muted">Conversations the AI assistant handed to a person. Read the thread, reply as your business, then hand it back.</p>
        </div>
        <span className="desk-count">{queue.length} waiting</span>
      </div>
      {!getTenantId() && <p className="error">Choose a business at the top first.</p>}
      {error && <p className="error">{error}</p>}
      <div className="desk-grid">
        <aside className="desk-queue" aria-label="Waiting for a person">
          {queue.length === 0 && <div className="card empty-state"><h2>All clear</h2><p className="muted">No conversation needs a person right now. New ones appear here by themselves.</p></div>}
          <PagedList items={queue} render={(h) => (
            <button key={h.id} className={"desk-item" + (selected?.id === h.id ? " on" : "")} onClick={() => void open(h)}>
              <span className="desk-item-top"><span className="badge">{TRIGGER[h.trigger.toUpperCase()] ?? h.trigger.toLowerCase().replace(/_/g, " ")}</span>
                <small>{fmtDateTime(h.created_at)}</small></span>
              <span className="desk-item-why">{plainReason(h.reason)}</span>
              {h.brief.recent_messages[0] && <span className="desk-item-last">“{h.brief.recent_messages[h.brief.recent_messages.length - 1].replace(/^[A-Z_]+:\s*/, "")}”</span>}
            </button>
          )} />
        </aside>
        <section className="desk-detail">
          {selected ? (
            <div className="card">
              <div className="desk-why">
                <small>Why a person is needed</small>
                <p>{plainReason(selected.reason)}</p>
                {plainReason(selected.reason) !== selected.reason && (
                  <details className="muted"><summary>Technical detail</summary>{selected.trigger} · {selected.reason}</details>
                )}
              </div>
              <h2>Conversation <span className="muted">· {selected.brief.message_count} messages</span></h2>
              <div className="thread">
                {timeline.length === 0 && <p className="muted">Loading the conversation…</p>}
                {timeline.map((m) => (
                  <div key={m.id} className={`msg ${m.author}`}>
                    <div className="bubble">{m.body}</div>
                    <div className="who">{WHO[m.author] ?? m.author} · {fmtTime(m.sent_at)}</div>
                  </div>
                ))}
              </div>
              <form className="form" onSubmit={(e) => { e.preventDefault(); void sendStaffReply(); }}>
                <div className="field span-2 desk-reply">
                  <label htmlFor="desk-reply">Your reply (sent as your business)</label>
                  <textarea id="desk-reply" rows={3} value={draft} onChange={(e) => setDraft(e.target.value)} placeholder="Write to the guest…" />
                </div>
                <div className="form-actions">
                  <button type="submit" disabled={!draft.trim()}>Send reply</button>
                  <button type="button" className="secondary" onClick={() => void resolve(selected.id, "RESOLVED")}>Done: hand back to the AI</button>
                  <button type="button" className="danger secondary" onClick={() => void resolve(selected.id, "REJECTED")}>Don't send the AI's reply</button>
                </div>
              </form>
            </div>
          ) : queue.length > 0 ? (
            <div className="card empty-state"><p className="muted">Choose a conversation on the left to read it and reply.</p></div>
          ) : null}
        </section>
      </div>
    </div>
  );
}
