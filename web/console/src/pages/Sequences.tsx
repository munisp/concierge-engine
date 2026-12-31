import { useCallback, useEffect, useState } from "react";
import { api } from "../api";
import PagedList from "../components/PagedList";

// Phase 53: visual campaign builder (Mautic feature-borrow A1).
// The canvas edits the drip engine directly — every counter on a node is
// derived live from the sends ledger, the same records the hourly sweep
// acts on. No parallel state, no invented numbers.

type Step = {
  after_hours: number;
  body: string;
  label?: string;
  template_id?: string;
  channel?: string; // whatsapp (default) | email
  subject?: string;
  require_engagement?: boolean;
  engagement_timeout_hours?: number;
};

type Sequence = {
  name: string;
  purpose?: string;
  steps: Step[];
  segment?: Record<string, unknown>;
};

type StepStats = {
  index: number;
  label?: string;
  sent: number;
  scheduled: number;
  held: number;
  failed: number;
  halted: number;
  waiting: number;
};

type Progress = {
  sequence: Sequence;
  enrolled: number;
  steps: StepStats[];
};

type Template = { id: string; name: string; purpose: string; body: string };

const emptyStep = (afterHours: number): Step => ({ after_hours: afterHours, body: "" });

export default function Sequences() {
  const [rows, setRows] = useState<Progress[]>([]);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [selected, setSelected] = useState<string>("");
  const [draft, setDraft] = useState<Sequence | null>(null);
  const [dirty, setDirty] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [creating, setCreating] = useState(false);
  const [newName, setNewName] = useState("");

  const load = useCallback(async () => {
    const [p, t] = await Promise.all([
      api.get<{ sequences: Progress[] }>("/v1/outreach/sequences"),
      api.get<Template[]>("/v1/outreach/templates"),
    ]);
    setRows(p.sequences ?? []);
    setTemplates(t ?? []);
  }, []);

  useEffect(() => {
    load().catch((e) => setError(String(e)));
  }, [load]);

  const current = rows.find((r) => r.sequence.name === selected);

  const select = (name: string) => {
    setSelected(name);
    setDirty(false);
    const row = rows.find((r) => r.sequence.name === name);
    setDraft(row ? structuredClone(row.sequence) : null);
  };

  const save = async () => {
    if (!draft) return;
    setError("");
    try {
      await api.put(`/v1/outreach/sequences/${encodeURIComponent(draft.name)}`, draft);
      setNotice(`Saved "${draft.name}" — the next hourly sweep picks it up.`);
      setDirty(false);
      await load();
    } catch (e) {
      setError(String(e));
    }
  };

  const remove = async (name: string) => {
    if (!window.confirm(`Delete sequence "${name}"? Ledger history is kept; re-creating the same name resumes it.`)) return;
    setError("");
    try {
      await api.del(`/v1/outreach/sequences/${encodeURIComponent(name)}`);
      if (selected === name) {
        setSelected("");
        setDraft(null);
      }
      await load();
    } catch (e) {
      setError(String(e));
    }
  };

  const runNow = async () => {
    setError("");
    try {
      const res = await api.post<{ sent: number; held: number; failed: number; clients_scanned: number }>(
        "/v1/outreach/sequences/run",
      );
      setNotice(`Sweep run: ${res.sent} sent, ${res.held} held, ${res.failed} failed across ${res.clients_scanned} clients.`);
      await load();
    } catch (e) {
      setError(String(e));
    }
  };

  const create = async () => {
    const name = newName.trim();
    if (!name) return;
    setError("");
    try {
      await api.put(`/v1/outreach/sequences/${encodeURIComponent(name)}`, {
        name,
        purpose: "marketing",
        steps: [emptyStep(1)],
      });
      setCreating(false);
      setNewName("");
      await load();
      select(name);
    } catch (e) {
      setError(String(e));
    }
  };

  const mutate = (fn: (d: Sequence) => void) => {
    if (!draft) return;
    const d = structuredClone(draft);
    fn(d);
    setDraft(d);
    setDirty(true);
  };

  const moveStep = (i: number, dir: -1 | 1) =>
    mutate((d) => {
      const j = i + dir;
      if (j < 0 || j >= d.steps.length) return;
      [d.steps[i], d.steps[j]] = [d.steps[j], d.steps[i]];
    });

  const statsFor = (i: number): StepStats | undefined => current?.steps[i];

  return (
    <div>
      <h1>Campaigns</h1>
      <p className="lede">Build drip sequences on a visual canvas.</p>
      <p className="muted">
        Node counters are read live from the sends ledger — the same records the hourly sweep acts on.
        A gated step waits for a real open, click or reply; on timeout it halts visibly, never silently.
      </p>
      {error && <p className="error">{error}</p>}
      {notice && <p className="notice">{notice}</p>}

      <div className="row" style={{ gap: 16, alignItems: "flex-start", flexWrap: "wrap" }}>
        {/* sequence list */}
        <div className="card" style={{ minWidth: 240 }}>
          <h3>Sequences</h3>
          {rows.length === 0 && <p className="muted">None yet — build the first one.</p>}
          <PagedList items={rows} render={(r) => (
            <div key={r.sequence.name} className="row" style={{ justifyContent: "space-between", gap: 8 }}>
              <button className="secondary" style={{ flex: 1, textAlign: "left" }} onClick={() => select(r.sequence.name)}>
                {r.sequence.name} <span className="muted">{r.sequence.steps.length} steps · {r.enrolled} enrolled</span>
              </button>
              <button className="secondary" aria-label={`Delete ${r.sequence.name}`} onClick={() => void remove(r.sequence.name)}>✕</button>
            </div>
          )} />
          {creating ? (
            <form className="form" style={{ marginTop: 8 }} onSubmit={(e) => { e.preventDefault(); void create(); }}>
              <div className="field">
                <label htmlFor="seq-new-name">Sequence name <span className="req">*</span></label>
                <input id="seq-new-name" required autoFocus placeholder="e.g. welcome-series" value={newName} onChange={(e) => setNewName(e.target.value)} />
              </div>
              <div className="form-actions">
                <button type="submit" disabled={!newName.trim()}>Create</button>
                <button type="button" className="secondary" onClick={() => { setCreating(false); setNewName(""); }}>Cancel</button>
              </div>
            </form>
          ) : (
            <button style={{ marginTop: 8 }} onClick={() => setCreating(true)}>New sequence</button>
          )}
        </div>

        {/* canvas */}
        <div style={{ flex: 1, minWidth: "min(420px, 100%)" }}>
          {!draft && <div className="card"><p className="muted">Select a sequence to open its canvas.</p></div>}
          {draft && (
            <>
              <div className="row" style={{ gap: 8, marginBottom: 8 }}>
                <button onClick={() => void save()} disabled={!dirty}>Save</button>
                <button className="secondary" onClick={() => select(draft.name)} disabled={!dirty}>Discard</button>
                <button className="secondary" onClick={() => void runNow()}>Run sweep now</button>
                <span className="muted">
                  {current?.enrolled ?? 0} enrolled · purpose {draft.purpose || "marketing"}
                </span>
              </div>

              {/* start node */}
              <div className="card" style={{ textAlign: "center", borderStyle: "dashed" }}>
                <strong>Enrolled clients</strong>{" "}
                <span className="muted">
                  {draft.segment ? "segment-filtered audience" : "every client"} — enrolled at signup
                </span>
              </div>

              {draft.steps.map((step, i) => {
                const stats = statsFor(i);
                return (
                  <div key={i}>
                    <div style={{ textAlign: "center", color: "#999", lineHeight: 1.2 }}>
                      │<br />
                      <span className="muted">+{step.after_hours}h</span>
                      <br />▼
                    </div>
                    <div className="card">
                      <div className="row" style={{ justifyContent: "space-between", gap: 8 }}>
                        <strong>
                          {i + 1}. {step.label || "Step " + (i + 1)}
                        </strong>
                        <span>
                          <span className="badge">{step.channel === "email" ? "email" : "whatsapp"}</span>{" "}
                          {step.template_id && <span className="badge">template</span>}{" "}
                          {step.require_engagement && (
                            <span className="badge">
                              gate: engagement{step.engagement_timeout_hours ? ` ≤${step.engagement_timeout_hours}h` : ""}
                            </span>
                          )}
                        </span>
                      </div>
                      {step.channel === "email" && <p className="muted" style={{ margin: "4px 0" }}>Subject: {step.subject}</p>}
                      <p style={{ margin: "6px 0" }}>{step.body || <span className="muted">(template renders the body)</span>}</p>
                      {stats && (
                        <p className="muted" style={{ margin: "4px 0" }}>
                          {stats.sent} sent · {stats.scheduled} scheduled · {stats.held} held · {stats.failed} failed
                          {stats.halted > 0 && <> · <strong>{stats.halted} halted</strong></>}
                          {stats.waiting > 0 && <> · {stats.waiting} waiting</>}
                        </p>
                      )}
                      {/* editor */}
                      <div className="form" style={{ marginTop: 6 }}>
                        <div className="form-grid">
                          <div className="field">
                            <label htmlFor={`seq-${i}-label`}>Label</label>
                            <input id={`seq-${i}-label`} value={step.label ?? ""}
                              onChange={(e) => mutate((d) => { d.steps[i].label = e.target.value; })} />
                          </div>
                          <div className="field">
                            <label htmlFor={`seq-${i}-after`}>Send after (hours)</label>
                            <input id={`seq-${i}-after`} type="number" min={0} max={8760} value={step.after_hours}
                              aria-invalid={step.after_hours < 0 || step.after_hours > 8760 || undefined}
                              onChange={(e) => mutate((d) => { d.steps[i].after_hours = Number(e.target.value); })} />
                            {(step.after_hours < 0 || step.after_hours > 8760) && <small className="field-error">Use 0 to 8760 hours.</small>}
                          </div>
                          <div className="field">
                            <label htmlFor={`seq-${i}-channel`}>Channel</label>
                            <select id={`seq-${i}-channel`} value={step.channel || "whatsapp"}
                              onChange={(e) => mutate((d) => { d.steps[i].channel = e.target.value === "whatsapp" ? "" : "email"; })}>
                              <option value="whatsapp">whatsapp</option>
                              <option value="email">email</option>
                            </select>
                          </div>
                          <div className="field">
                            <label htmlFor={`seq-${i}-template`}>Message</label>
                            <select id={`seq-${i}-template`} value={step.template_id ?? ""}
                              onChange={(e) => mutate((d) => { d.steps[i].template_id = e.target.value || undefined; })}>
                              <option value="">freeform body</option>
                              {templates.map((t) => (
                                <option key={t.id} value={t.id}>template: {t.name}</option>
                              ))}
                            </select>
                          </div>
                          {step.channel === "email" && (
                            <div className="field span-2">
                              <label htmlFor={`seq-${i}-subject`}>Email subject <span className="req">*</span></label>
                              <input id={`seq-${i}-subject`} required value={step.subject ?? ""} aria-invalid={!step.subject?.trim() || undefined}
                                onChange={(e) => mutate((d) => { d.steps[i].subject = e.target.value; })} />
                              {!step.subject?.trim() && <small className="field-error">An email step needs a subject.</small>}
                            </div>
                          )}
                          {!step.template_id && (
                            <div className="field span-2">
                              <label htmlFor={`seq-${i}-body`}>Body</label>
                              <textarea id={`seq-${i}-body`} rows={2} value={step.body}
                                onChange={(e) => mutate((d) => { d.steps[i].body = e.target.value; })} />
                              <small className="hint">{"{{client_name}}"} and {"{{tenant_name}}"} are filled in when sent.</small>
                            </div>
                          )}
                          {i > 0 && (
                            <div className="field">
                              <label className="muted" htmlFor={`seq-${i}-gate`}>
                                <input id={`seq-${i}-gate`} type="checkbox" checked={step.require_engagement ?? false}
                                  onChange={(e) => mutate((d) => { d.steps[i].require_engagement = e.target.checked; })} />{" "}
                                wait for engagement
                              </label>
                            </div>
                          )}
                          {i > 0 && step.require_engagement && (
                            <div className="field">
                              <label htmlFor={`seq-${i}-timeout`}>Timeout (hours)</label>
                              <input id={`seq-${i}-timeout`} type="number" min={0} max={8760} value={step.engagement_timeout_hours ?? 0}
                                onChange={(e) => mutate((d) => { d.steps[i].engagement_timeout_hours = Number(e.target.value); })} />
                              <small className="hint">0 = wait forever.</small>
                            </div>
                          )}
                        </div>
                      </div>
                      <div className="row" style={{ gap: 12, flexWrap: "wrap", marginTop: 6 }}>
                        <span style={{ flex: 1 }} />
                        <button className="secondary" aria-label="Move step up" onClick={() => moveStep(i, -1)} disabled={i === 0}>↑</button>
                        <button className="secondary" aria-label="Move step down" onClick={() => moveStep(i, 1)} disabled={i === draft.steps.length - 1}>↓</button>
                        <button
                          className="secondary"
                          disabled={draft.steps.length <= 1}
                          onClick={() => mutate((d) => { d.steps.splice(i, 1); })}
                        >
                          delete
                        </button>
                      </div>
                    </div>
                  </div>
                );
              })}

              <div style={{ textAlign: "center", marginTop: 8 }}>
                <button
                  className="secondary"
                  disabled={draft.steps.length >= 24}
                  onClick={() =>
                    mutate((d) => {
                      const last = d.steps[d.steps.length - 1];
                      d.steps.push(emptyStep(last ? Math.max(last.after_hours, 24) : 24));
                    })
                  }
                >
                  + add step
                </button>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
