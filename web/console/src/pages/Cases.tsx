import { useCallback, useEffect, useState } from "react";
import { api } from "../api";
import Stats from "../components/Stats";
import { fmtDateTime } from "../time";
import PagedTable from "../components/PagedTable";
import PagedList from "../components/PagedList";
import { newestFirst } from "../lists";

// Cases (Phase 4): next-generation case management on top of the CRM —
// owner, priority, SLA clock, tasks, timeline, and AI assist with engine
// provenance shown on every AI-produced field.

type Case = {
  id: string;
  title: string;
  kind: string;
  priority: string;
  state: string;
  owner_id?: string;
  summary: string;
  triage_engine: string;
  sla_due_at: string;
  escalated: boolean;
  created_at: string;
};

type Task = { id: string; title: string; done: boolean };
type Note = { id: string; author: string; body: string; created_at: string };
type Similar = { case_id: string; title: string; kind: string; state: string; score: number };

type Metrics = {
  open: number;
  triaged: number;
  in_progress: number;
  waiting: number;
  resolved: number;
  closed: number;
  sla_breached: number;
  avg_resolution_hours: number;
  ai_triage_share: number;
  by_kind: Record<string, number>;
  by_priority: Record<string, number>;
  channel_intake: number;
};

const NEXT_STATES: Record<string, string[]> = {
  OPEN: ["TRIAGED", "IN_PROGRESS", "CLOSED"],
  TRIAGED: ["IN_PROGRESS", "WAITING_CLIENT", "WAITING_PARTNER", "CLOSED"],
  IN_PROGRESS: ["WAITING_CLIENT", "WAITING_PARTNER", "RESOLVED"],
  WAITING_CLIENT: ["IN_PROGRESS", "RESOLVED", "CLOSED"],
  WAITING_PARTNER: ["IN_PROGRESS", "RESOLVED"],
  RESOLVED: ["CLOSED"],
  CLOSED: [],
};

export default function Cases() {
  const [cases, setCases] = useState<Case[]>([]);
  const [metrics, setMetrics] = useState<Metrics | null>(null);
  const [selected, setSelected] = useState<Case | null>(null);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [notes, setNotes] = useState<Note[]>([]);
  const [similar, setSimilar] = useState<Similar[]>([]);
  const [aiSummary, setAiSummary] = useState("");
  const [nextAction, setNextAction] = useState("");
  const [replyOpen, setReplyOpen] = useState(false);
  const [replyBody, setReplyBody] = useState("");
  const [replyEngine, setReplyEngine] = useState("");
  const [replyResult, setReplyResult] = useState("");
  const [filter, setFilter] = useState("");
  const [title, setTitle] = useState("");
  const [text, setText] = useState("");
  const [newTask, setNewTask] = useState("");
  const [newNote, setNewNote] = useState("");
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      setCases(await api.get<Case[]>(`/v1/cases${filter ? `?state=${filter}` : ""}`));
      setMetrics(await api.get<Metrics>("/v1/cases/metrics"));
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "load failed");
    }
  }, [filter]);

  useEffect(() => {
    void load();
  }, [load]);

  async function open(c: Case) {
    setSelected(c);
    setAiSummary("");
    setNextAction("");
    try {
      setTasks(await api.get<Task[]>(`/v1/cases/${c.id}/tasks`));
      setNotes(await api.get<Note[]>(`/v1/cases/${c.id}/notes`));
      setSimilar(await api.get<Similar[]>(`/v1/cases/${c.id}/similar?limit=5`) ?? []);
    } catch (e) {
      setError(e instanceof Error ? e.message : "detail load failed");
    }
  }

  async function createCase() {
    try {
      const c = await api.post<Case>("/v1/cases", {
        title, text, idempotency_key: `console-${Date.now()}`,
      });
      setTitle(""); setText("");
      await load();
      await open(c);
    } catch (e) {
      setError(e instanceof Error ? e.message : "create failed");
    }
  }

  async function transition(to: string) {
    if (!selected) return;
    try {
      const c = await api.post<Case>(`/v1/cases/${selected.id}/transition`, { to });
      setSelected(c);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "transition failed");
    }
  }

  async function addTask() {
    if (!selected || !newTask) return;
    try {
      await api.post(`/v1/cases/${selected.id}/tasks`, { title: newTask });
      setNewTask("");
      setTasks(await api.get<Task[]>(`/v1/cases/${selected.id}/tasks`));
    } catch (e) {
      setError(e instanceof Error ? e.message : "task failed");
    }
  }

  async function completeTask(taskID: string) {
    if (!selected) return;
    try {
      await api.post(`/v1/cases/${selected.id}/tasks/${taskID}/complete`, {});
      setTasks(await api.get<Task[]>(`/v1/cases/${selected.id}/tasks`));
    } catch (e) {
      setError(e instanceof Error ? e.message : "complete failed");
    }
  }

  async function addNote() {
    if (!selected || !newNote) return;
    try {
      await api.post(`/v1/cases/${selected.id}/notes`, { author: "operator", body: newNote });
      setNewNote("");
      setNotes(await api.get<Note[]>(`/v1/cases/${selected.id}/notes`));
    } catch (e) {
      setError(e instanceof Error ? e.message : "note failed");
    }
  }

  async function summarize() {
    if (!selected) return;
    try {
      const res = await api.get<{ summary: string; engine: string }>(`/v1/cases/${selected.id}/summary`);
      setAiSummary(`${res.summary}  [engine: ${res.engine}]`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "summarize failed");
    }
  }

  async function suggestNext() {
    if (!selected) return;
    try {
      const res = await api.get<{ action: string; rationale: string; engine: string }>(
        `/v1/cases/${selected.id}/next-action`);
      setNextAction(`${res.action} — ${res.rationale}  [engine: ${res.engine}]`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "next-action failed");
    }
  }

  async function draftReply() {
    if (!selected) return;
    try {
      const res = await api.get<{ draft: string; engine: string }>(
        `/v1/cases/${selected.id}/draft-reply`);
      setReplyBody(res.draft);
      setReplyEngine(res.engine);
      setReplyResult("");
      setReplyOpen(true);
    } catch (e) {
      setError(e instanceof Error ? e.message : "draft failed");
    }
  }

  async function sendReply() {
    if (!selected) return;
    try {
      const res = await api.post<{ sent: boolean; recorded: boolean; detail: string }>(
        `/v1/cases/${selected.id}/send-reply`,
        { body: replyBody, operator: "console", engine: replyEngine });
      setReplyResult(
        `${res.sent ? "Sent to client" : "Recorded (not sent)"} — ${res.detail}`);
      setNotes(await api.get<Note[]>(`/v1/cases/${selected.id}/notes`));
    } catch (e) {
      setError(e instanceof Error ? e.message : "send failed");
    }
  }

  const overdue = (c: Case) =>
    !["RESOLVED", "CLOSED"].includes(c.state) && new Date(c.sla_due_at) < new Date();

  return (
    <div>
      <h1>Cases</h1>
      {error && <p className="error">{error}</p>}
      {metrics && (
        <Stats items={[
          { label: "Open", value: metrics.open + metrics.triaged + metrics.in_progress + metrics.waiting },
          { label: "SLA breached", value: metrics.sla_breached, tone: metrics.sla_breached > 0 ? "bad" : undefined },
          { label: "Resolved", value: metrics.resolved },
          { label: "Closed", value: metrics.closed },
          { label: "Avg resolution", value: `${metrics.avg_resolution_hours.toFixed(1)}h` },
          { label: "AI triaged", value: `${(metrics.ai_triage_share * 100).toFixed(0)}%` },
          { label: "From channels", value: metrics.channel_intake },
        ]} />
      )}
      {metrics && (
        <p className="breakdown">
          <span className="muted">Priority</span>
          {["P1", "P2", "P3", "P4"].map((p) => <span key={p} className="badge">{p} · {metrics.by_priority[p] ?? 0}</span>)}
          <span className="muted">Kind</span>
          {Object.entries(metrics.by_kind).map(([k, n]) => <span key={k} className="badge">{k} · {n}</span>)}
        </p>
      )}

      <section className="card">
        <h2>Open a case</h2>
        <form className="form" onSubmit={(e) => { e.preventDefault(); if (title && text) void createCase(); }}>
          <div className="form-grid">
            <div className="field span-2">
              <label htmlFor="case-title">Title <span className="req">*</span></label>
              <input id="case-title" required placeholder="title" value={title} onChange={(e) => setTitle(e.target.value)} />
            </div>
            <div className="field span-2">
              <label htmlFor="case-text">What the client asked for <span className="req">*</span></label>
              <textarea id="case-text" required rows={3}
                placeholder="describe the client request (AI triages kind/priority/SLA)"
                value={text} onChange={(e) => setText(e.target.value)}
              />
              <small className="hint">The assistant sets the kind, priority and response time from this.</small>
            </div>
          </div>
          <div className="form-actions"><button type="submit" disabled={!title || !text}>Open</button></div>
        </form>
      </section>

      <section>
        <h2>Board</h2>
        <div className="form-row">
          <select aria-label="Show cases" value={filter} onChange={(e) => setFilter(e.target.value)}>
            <option value="">all states</option>
            {Object.keys(NEXT_STATES).map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
        </div>
        <PagedTable>
          <thead>
            <tr><th>Title</th><th>Kind</th><th>Priority</th><th>State</th><th>SLA</th><th>Sorted by</th></tr>
          </thead>
          <tbody>
            {newestFirst(cases).map((c) => (
              <tr key={c.id} onClick={() => void open(c)} className="clickable">
                <td>{c.escalated && <span className="badge badge-bad" title="Escalated: SLA at risk">Escalated</span>} {c.title}</td>
                <td>{c.kind}</td>
                <td><span className={"badge prio-" + c.priority}>{c.priority}</span></td>
                <td><span className={"badge state-" + c.state}>{c.state.replace(/_/g, " ").toLowerCase()}</span></td>
                <td>
                  {overdue(c) ? <span className="badge badge-bad">Overdue</span> : fmtDateTime(c.sla_due_at)}
                </td>
                <td>{!c.triage_engine ? "—" : /^(staff|manual|human)/i.test(c.triage_engine) ? "Staff" : "AI assistant"}</td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      </section>

      {selected && (
        <section>
          <h2>{selected.title} <code>{selected.priority}</code> <code>{selected.state}</code></h2>
          <p>{selected.summary}</p>
          <div className="form-row">
            {NEXT_STATES[selected.state]?.map((s) => (
              <button key={s} onClick={() => void transition(s)}>{s}</button>
            ))}
            <button onClick={() => void summarize()}>AI summary</button>
            <button onClick={() => void suggestNext()}>Next action</button>
            <button onClick={() => void draftReply()}>Draft reply</button>
          </div>
          {aiSummary && <p className="notice">{aiSummary}</p>}
          {nextAction && <p className="notice">{nextAction}</p>}

          {replyOpen && (
            <div>
              <h3>Reply to client (operator approval required)</h3>
              <p className="notice">Draft engine: <code>{replyEngine}</code> — edit freely; nothing sends until you approve.</p>
              <form className="form" onSubmit={(e) => { e.preventDefault(); if (replyBody) void sendReply(); }}>
                <div className="field span-2">
                  <label htmlFor="case-reply">Reply</label>
                  <textarea id="case-reply" rows={4} value={replyBody} onChange={(e) => setReplyBody(e.target.value)} />
                </div>
                <div className="form-actions">
                  <button type="submit" disabled={!replyBody}>Approve & send</button>
                  <button type="button" className="secondary" onClick={() => setReplyOpen(false)}>Discard</button>
                </div>
              </form>
              {replyResult && <p className="notice">{replyResult}</p>}
            </div>
          )}

          <h3>Tasks</h3>
          <form className="form-inline form-row" onSubmit={(e) => { e.preventDefault(); if (newTask) void addTask(); }}>
            <input aria-label="New task" placeholder="new task" value={newTask} onChange={(e) => setNewTask(e.target.value)} />
            <button type="submit" disabled={!newTask}>Add</button>
          </form>
          <ul>
            {tasks.map((t) => (
              <li key={t.id}>
                {t.done ? "[done]" : <button onClick={() => void completeTask(t.id)}>done</button>} {t.title}
              </li>
            ))}
          </ul>

          <h3>Timeline</h3>
          <form className="form-inline form-row" onSubmit={(e) => { e.preventDefault(); if (newNote) void addNote(); }}>
            <input aria-label="Add a note" placeholder="add a note" value={newNote} onChange={(e) => setNewNote(e.target.value)} />
            <button type="submit" disabled={!newNote}>Note</button>
          </form>
          <div className="timeline">
            <PagedList items={newestFirst(notes)} render={(n) => (
              <p key={n.id}><b>{n.author}</b>: {n.body} <i>({fmtDateTime(n.created_at)})</i></p>
            )} />
          </div>

          {similar.length > 0 && (
            <>
              <h3>Similar past cases</h3>
              <ul>
                {similar.map((s) => (
                  <li key={s.case_id}>
                    {(s.score * 100).toFixed(0)}% — {s.title} <code>{s.state}</code>
                  </li>
                ))}
              </ul>
            </>
          )}
        </section>
      )}
    </div>
  );
}
