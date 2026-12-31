import { currencyChoices, useDefaultCurrency } from "../currency";
import { useEffect, useState, useCallback } from "react";
import { api } from "../api";
import { fmtDate, fmtDateTime, zonedInputToMs } from "../time";
import PagedTable from "../components/PagedTable";
import PagedList from "../components/PagedList";
import { newestFirst } from "../lists";
import Tabs from "../components/Tabs";

// Phase 14 growth board: acquisition funnel (first-touch attributed),
// client referral codes, and the proactive outreach composer with live
// consent / frequency-cap verdicts.

type FunnelRow = {
  kind: string;
  channel: string;
  campaign: string;
  count: number;
  value_minor: number;
};

type Verdict = {
  allowed: boolean;
  reason?: string;
  marketing_sent_7d: number;
  marketing_cap: number;
  marketing_consent: boolean;
  // Phase 40: tenant email deliverability health (email marketing verdicts).
  email_sent_7d?: number;
  email_bounce_rate?: number;
  // Phase 41: the address is on the suppression list — all email lanes hold.
  email_suppressed?: boolean;
  // Phase 42: the WhatsApp number looks dead — 3+ failed deliveries, none
  // confirmed since. Marketing lane holds.
  wa_unreachable?: boolean;
  // Phase 43: the verdict allows a win-back touch through the sunset hold —
  // the client's one touch per 90 days on the held channel.
  reengagement_touch?: boolean;
};

// Phase 41: one row on the tenant's email suppression list.
type Suppression = {
  id: string;
  email: string;
  reason: string;
  source_ref?: string;
  created_at: string;
};

type RewardRow = {
  id: string;
  kind: string;
  amount_minor: number;
  currency: string;
  state: string;
  created_at: string;
  expires_at?: string;
  redeemed_intent_id?: string;
};

type RewardSummary = {
  client_id: string;
  balance_minor: number;
  rewards: RewardRow[];
};

type Promo = {
  id: string;
  code: string;
  credit_minor: number;
  currency: string;
  max_redemptions?: number;
  expires_at?: string;
  active: boolean;
  gift?: boolean;
  switch_offer?: boolean;
  created_at: string;
};

// Phase 26: acquisition cohort scoreboard + pay-for-performance invoice.
type Cohort = {
  goal_clients: number;
  goal_days: number;
  started_at: string;
  days_elapsed: number;
  new_clients: number;
  pacing_expected: number;
  projection: number;
  on_track: boolean;
  by_channel: Record<string, number>;
};

type FeeLine = {
  booking_id: string;
  client_id?: string;
  channel?: string;
  campaign?: string;
  amount_minor: number;
  fee_minor: number;
  refunded_minor?: number;
  currency: string;
  created_at: string;
};

type FeeInvoice = {
  from: string;
  to: string;
  lines: FeeLine[];
  attributed_gmv_minor: number;
  gross_fee_minor: number;
  clawback_minor: number;
  net_fee_minor: number;
  currency: string;
};

// Message results in plain words: never the message service's own error text (manual bug #12).
const SEND_STATUS: Record<string, string> = { sent: "Sent", failed: "Not sent", held: "Held back", scheduled: "Scheduled",
  queued: "Waiting to send", sandbox: "Test mode (not delivered)", cancelled: "Cancelled", delivered: "Delivered", read: "Opened" };
const sendStatus = (st: string) => SEND_STATUS[st] ?? st;
function sendDetail(st: string, detail?: string): string {
  const d = (detail ?? "").toLowerCase();
  if (!d) return "";
  if (st === "failed") {
    if (d.includes("not configured")) return "This channel is not set up yet.";
    if (d.includes("no device")) return "The client has no app installed to receive it.";
    if (d.includes("422") || d.includes("400")) return "The message service turned it down. Check the client's phone number or e-mail address.";
    return "The message service didn't accept it. Please try again later.";
  }
  if (st === "held") return d.includes("quiet") ? "Held until the client's quiet hours end." : "Held back by the sending rules or a busy service; it can be sent again later.";
  if (st === "sent") return d === "sandbox" ? "Test mode (not delivered)" : "";
  return "";
}

type Send = {
  id: string;
  client_id: string;
  channel?: string;
  purpose: string;
  body?: string;
  subject?: string;
  template?: string;
  status: string;
  detail?: string;
  external_ref?: string;
  scheduled_for?: string;
  created_at: string;
};

type MsgTemplate = {
  id: string;
  name: string;
  purpose: string;
  body: string;
  created_at: string;
  updated_at: string;
};

// Phase 35: acquisition & outreach surfaces.
type LeaderRow = {
  client_id: string;
  name: string;
  code: string;
  conversions: number;
  rewards_minor: number;
  currency?: string;
};

type SegmentRules = {
  locale?: string;
  loyalty_tier?: string;
  min_bookings?: number;
  no_booking_since_days?: number;
  has_bookings?: boolean;
  marketing_consent?: boolean;
  contact_basis?: string;
};

type BroadcastResult = {
  campaign: string;
  matched: number;
  sent: number;
  scheduled: number;
  held: number;
  failed: number;
  variant_a?: number;
  variant_b?: number;
};

type CampaignFunnel = {
  campaign: string;
  sent: number;
  scheduled: number;
  held: number;
  failed: number;
  converted: number;
  variants?: Record<string, number>;
  // Phase 40 economics: spend ledger × attribution spine.
  spend_minor: number;
  attributed_value_minor: number;
  cost_per_conversion_minor?: number;
  roas?: number;
  currency?: string;
  mixed_currency?: boolean;
};

type MarketingLinks = {
  capture_links: Record<string, string>;
  active_campaign: string;
  capture_page: string;
};

const KIND_ORDER = ["page_view", "ad_click", "conversation_started", "request_created", "booking", "outreach_sent", "referral_converted"];
const KIND_LABEL: Record<string, string> = { page_view: "Website visits", ad_click: "Ad clicks", conversation_started: "Chats started",
  request_created: "Trip requests", booking: "Bookings", outreach_sent: "Messages sent", referral_converted: "Referrals that booked" };
const kindLabel = (k: string) => KIND_LABEL[k] ?? k.replace(/[_.]/g, " ");
const LINK_CHANNEL: Record<string, string> = { whatsapp: "WhatsApp", instagram: "Instagram", facebook: "Facebook", tiktok: "TikTok",
  google: "Google", email: "E-mail", qr: "Printed QR code", web: "Website", sms: "SMS", telegram: "Telegram" };

export default function Growth() {
  const [funnel, setFunnel] = useState<FunnelRow[]>([]);
  const [sends, setSends] = useState<Send[]>([]);
  const [sendsView, setSendsView] = useState<"feed" | "table">("feed");
  const [err, setErr] = useState("");

  // referral code lookup
  const [clientId, setClientId] = useState("");
  const [code, setCode] = useState("");
  const [rewards, setRewards] = useState<RewardSummary | null>(null);

  // outreach composer
  const [oClient, setOClient] = useState("");
  const [oPurpose, setOPurpose] = useState("service");
  const [oChannel, setOChannel] = useState("whatsapp"); // Phase 40: email lane on single sends
  const [oSubject, setOSubject] = useState("");
  const [oBody, setOBody] = useState("");
  const [oTemplate, setOTemplate] = useState("");
  const [verdict, setVerdict] = useState<Verdict | null>(null);
  const [sentMsg, setSentMsg] = useState("");

  // message templates (Phase 21)
  const [templates, setTemplates] = useState<MsgTemplate[]>([]);
  const [tplName, setTplName] = useState("");
  const [tplPurpose, setTplPurpose] = useState("any");
  const [tplBody, setTplBody] = useState("");
  const [oTemplateId, setOTemplateId] = useState("");
  const [oWhen, setOWhen] = useState(""); // Phase 35 (O6): schedule for later

  const [promos, setPromos] = useState<Promo[]>([]);
  const [pCode, setPCode] = useState("");
  const [pGift, setPGift] = useState(false);
  const [pSwitch, setPSwitch] = useState(false);
  // Phase 26
  const [cohort, setCohort] = useState<Cohort | null>(null);
  const [invoice, setInvoice] = useState<FeeInvoice | null>(null);
  const [pCredit, setPCredit] = useState("");
  const [pCurrency, setPCurrency] = useState("");
  const [pMax, setPMax] = useState("");
  const [pDays, setPDays] = useState("");
  // Phase 35: leaderboard, broadcasts, campaign funnel, link builder.
  const [leaders, setLeaders] = useState<LeaderRow[]>([]);
  const [links, setLinks] = useState<MarketingLinks | null>(null);
  const [bCampaign, setBCampaign] = useState("");
  const [bBody, setBBody] = useState("");
  const [bTemplateId, setBTemplateId] = useState("");
  const [bAB, setBAB] = useState(false);
  const [bTier, setBTier] = useState("");
  const [bMinBookings, setBMinBookings] = useState("");
  const [bDormantDays, setBDormantDays] = useState("");
  const [bConsentOnly, setBConsentOnly] = useState(true);
  const [bBasis, setBBasis] = useState(""); // Phase 38: contact-basis segment rule
  const [bChannel, setBChannel] = useState("whatsapp"); // Phase 39: email lane
  const [bSubject, setBSubject] = useState("");
  const [segCount, setSegCount] = useState<number | null>(null);
  const [bResult, setBResult] = useState<BroadcastResult | null>(null);
  const [fName, setFName] = useState("");
  const [funnel35, setFunnel35] = useState<CampaignFunnel | null>(null);
  // Phase 40: spend entry + economics board.
  const [board, setBoard] = useState<CampaignFunnel[]>([]);
  const [spCampaign, setSpCampaign] = useState("");
  const [spChannel, setSpChannel] = useState("");
  const [spAmount, setSpAmount] = useState("");
  const [spCurrency, setSpCurrency] = useState("");
  const biz = useDefaultCurrency(spCurrency, setSpCurrency);
  useDefaultCurrency(pCurrency, setPCurrency);
  const [spNote, setSpNote] = useState("");
  const [spMsg, setSpMsg] = useState("");
  // Phase 41: email suppression list.
  const [suppressions, setSuppressions] = useState<Suppression[]>([]);
  const [supEmail, setSupEmail] = useState("");
  const [supReason, setSupReason] = useState("manual");
  const [supMsg, setSupMsg] = useState("");

  const segmentRules = (): SegmentRules => {
    const r: SegmentRules = {};
    if (bTier) r.loyalty_tier = bTier;
    if (bMinBookings) r.min_bookings = parseInt(bMinBookings, 10);
    if (bDormantDays) r.no_booking_since_days = parseInt(bDormantDays, 10);
    if (bConsentOnly) r.marketing_consent = true;
    if (bBasis) r.contact_basis = bBasis;
    return r;
  };

  const load = () => {
    api.get<FunnelRow[]>("/v1/attribution/funnel").then(setFunnel).catch((e) => setErr(String(e)));
    api.get<Send[]>("/v1/outreach/sends?limit=20").then(setSends).catch((e) => setErr(String(e)));
    api.get<Promo[]>("/v1/promos").then(setPromos).catch((e) => setErr(String(e)));
    api.get<MsgTemplate[]>("/v1/outreach/templates").then(setTemplates).catch((e) => setErr(String(e)));
    api.get<Cohort>("/v1/acquisition/cohort").then(setCohort).catch(() => setCohort(null));
    api.get<FeeInvoice>("/v1/billing/acquisition-fees").then(setInvoice).catch(() => setInvoice(null));
    api.get<{ leaderboard: LeaderRow[] }>("/v1/growth/referral-leaderboard?limit=10")
      .then((r) => setLeaders(r.leaderboard)).catch(() => setLeaders([]));
    api.get<MarketingLinks>("/v1/marketing/links").then(setLinks).catch(() => setLinks(null));
    api.get<{ campaigns: CampaignFunnel[] }>("/v1/outreach/campaigns")
      .then((r) => setBoard(r.campaigns)).catch(() => setBoard([]));
    api.get<{ suppressions: Suppression[] }>("/v1/email/suppressions")
      .then((r) => setSuppressions(r.suppressions)).catch(() => setSuppressions([]));
  };

  const addSuppression = async () => {
    setErr(""); setSupMsg("");
    try {
      await api.post("/v1/email/suppressions", { email: supEmail, reason: supReason });
      setSupMsg("Address suppressed — every email lane holds until removed.");
      setSupEmail("");
      load();
    } catch (e) { setErr(String(e)); }
  };

  const removeSuppression = async (email: string) => {
    setErr(""); setSupMsg("");
    try {
      await api.del(`/v1/email/suppressions/${encodeURIComponent(email)}`);
      setSupMsg(`${email} removed from the suppression list.`);
      load();
    } catch (e) { setErr(String(e)); }
  };

  const recordSpend = async () => {
    setErr(""); setSpMsg("");
    try {
      await api.post(`/v1/outreach/campaigns/${encodeURIComponent(spCampaign)}/spend`, {
        channel: spChannel || undefined,
        amount_minor: Math.round(parseFloat(spAmount) * 100),
        currency: spCurrency,
        note: spNote || undefined,
        idempotency_key: `ui-${spCampaign}-${Date.now()}`,
      });
      setSpMsg("Spend recorded — replay-safe, one cost booked once.");
      setSpAmount(""); setSpNote("");
      load();
    } catch (e) { setErr(String(e)); }
  };

  const previewSegment = async () => {
    setErr(""); setSegCount(null);
    try {
      const r = await api.post<{ count: number }>("/v1/outreach/segments/preview", segmentRules());
      setSegCount(r.count);
    } catch (e) { setErr(String(e)); }
  };

  const broadcast = async () => {
    setErr(""); setBResult(null);
    try {
      const r = await api.post<BroadcastResult>("/v1/outreach/broadcast", {
        campaign: bCampaign, purpose: "marketing",
        body: bBody || undefined, template_id: bTemplateId || undefined,
        ab_test: bAB || undefined, segment: segmentRules(),
        channel: bChannel,
        subject: bChannel === "email" ? bSubject || undefined : undefined,
      });
      setBResult(r);
      load();
    } catch (e) { setErr(String(e)); }
  };

  const loadFunnel = async () => {
    setErr(""); setFunnel35(null);
    try {
      setFunnel35(await api.get<CampaignFunnel>(`/v1/outreach/campaigns/${encodeURIComponent(fName)}/funnel`));
    } catch (e) { setErr(String(e)); }
  };

  const saveTemplate = async () => {
    setErr("");
    try {
      await api.post<MsgTemplate>("/v1/outreach/templates", {
        name: tplName, purpose: tplPurpose, body: tplBody,
      });
      setTplName(""); setTplBody("");
      load();
    } catch (e) { setErr(String(e)); }
  };

  const deleteTemplate = async (id: string) => {
    setErr("");
    try {
      await api.del(`/v1/outreach/templates/${id}`);
      if (oTemplateId === id) setOTemplateId("");
      load();
    } catch (e) { setErr(String(e)); }
  };

  const createPromo = async () => {
    setErr("");
    try {
      await api.post<Promo>("/v1/promos", {
        code: pCode,
        credit_minor: Math.round(parseFloat(pCredit) * 100),
        currency: pCurrency,
        max_redemptions: pMax ? parseInt(pMax, 10) : undefined,
        expiry_days: pDays ? parseInt(pDays, 10) : undefined,
        gift: pGift || undefined,
        switch_offer: pSwitch || undefined,
      });
      setPCode(""); setPCredit(""); setPMax(""); setPDays(""); setPGift(false); setPSwitch(false);
      load();
    } catch (e) { setErr(String(e)); }
  };
  useEffect(() => { load(); }, []);

  const getCode = async () => {
    setErr(""); setCode("");
    try {
      const r = await api.get<{ code: string }>(`/v1/clients/${encodeURIComponent(clientId)}/referral-code`);
      setCode(r.code);
    } catch (e) { setErr(String(e)); }
  };

  const getRewards = async () => {
    setErr(""); setRewards(null);
    try {
      setRewards(await api.get<RewardSummary>(`/v1/clients/${encodeURIComponent(clientId)}/rewards`));
    } catch (e) { setErr(String(e)); }
  };

  const checkVerdict = async () => {
    setErr(""); setVerdict(null);
    try {
      setVerdict(await api.get<Verdict>(
        `/v1/outreach/verdict?client_id=${encodeURIComponent(oClient)}&purpose=${encodeURIComponent(oPurpose)}&channel=${oChannel}`));
    } catch (e) { setErr(String(e)); }
  };

  const send = async () => {
    setErr(""); setSentMsg("");
    try {
      const o = await api.post<Send>("/v1/outreach/send", {
        client_id: oClient, purpose: oPurpose, body: oBody || undefined,
        template: oTemplate || undefined, template_id: oTemplateId || undefined,
        scheduled_for: oWhen ? new Date(zonedInputToMs(oWhen)).toISOString() : undefined,
        channel: oChannel,
        subject: oChannel === "email" ? oSubject || undefined : undefined,
        idempotency_key: `console-${Date.now()}`,
      });
      setSentMsg(`${sendStatus(o.status)}${sendDetail(o.status, o.detail) ? ` — ${sendDetail(o.status, o.detail)}` : ""}`);
      load();
    } catch (e) { setErr(String(e)); }
  };

  const kinds = KIND_ORDER.filter((k) => funnel.some((r) => r.kind === k));
  const byKind = (k: string) => funnel.filter((r) => r.kind === k);
  const kindTotal = (k: string) => byKind(k).reduce((n, r) => n + r.count, 0);
  const kindValue = (k: string) => byKind(k).reduce((n, r) => n + r.value_minor, 0);
  const conv = (from: string, to: string) => {
    const f = kindTotal(from), t = kindTotal(to);
    // Not every request starts in a chat (website form, staff), so the later step can outnumber the earlier one:
    // show the counts then, never a share over 100% (manual bug #17).
    if (f === 0) return "—";
    return t > f ? `${t} from ${f}` : `${((t / f) * 100).toFixed(1)}%`;
  };

  const isAmt = (v: string) => /^\d+(\.\d{1,2})?$/.test(v.trim());
  const isWhole = (v: string) => /^\d+$/.test(v.trim());
  const spBad = spAmount.trim() !== "" && !isAmt(spAmount);
  const pCreditBad = pCredit.trim() !== "" && !isAmt(pCredit);
  const pMaxBad = pMax.trim() !== "" && !isWhole(pMax);
  const pDaysBad = pDays.trim() !== "" && !isWhole(pDays);
  const supBad = supEmail.trim() !== "" && !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(supEmail.trim());

  return (
    <div>
      <h1>Growth</h1>
      {err && <p className="error">{err}</p>}

      <Tabs tabs={[
        { id: "overview", label: "Overview", content: (<>
            {cohort && (
              <div className="card">
                <h2>New-client cohort — {cohort.new_clients} / {cohort.goal_clients} in {cohort.goal_days} days</h2>
                <p>
                  Day {cohort.days_elapsed} of {cohort.goal_days} · pacing expects{" "}
                  {cohort.pacing_expected} · projection <strong>{cohort.projection}</strong>{" "}
                  {cohort.on_track
                    ? <span className="badge badge-good">On track</span>
                    : <span className="badge badge-bad">Behind</span>}
                </p>
                <div style={{ background: "#e5e5e5", borderRadius: 6, height: 14, overflow: "hidden" }}>
                  <div style={{
                    background: cohort.on_track ? "#27ae60" : "#c0392b", height: "100%",
                    width: `${Math.min(100, (cohort.new_clients / Math.max(1, cohort.goal_clients)) * 100)}%`,
                  }} />
                </div>
                {Object.keys(cohort.by_channel).length > 0 && (
                  <p className="muted">
                    {Object.entries(cohort.by_channel).map(([ch, n]) => `${ch}: ${n}`).join(" · ")}
                  </p>
                )}
              </div>
            )}

            {invoice && (
              <div className="card">
                <h2>Acquisition fee (this month)</h2>
                <p>
                  Attributed GMV <strong>{(invoice.attributed_gmv_minor / 100).toFixed(2)}</strong>{" "}
                  {invoice.currency} · gross fee <strong>{(invoice.gross_fee_minor / 100).toFixed(2)}</strong>
                  {invoice.clawback_minor > 0 && <> · refunded −{(invoice.clawback_minor / 100).toFixed(2)}</>}
                  {" "}· net due <strong>{(invoice.net_fee_minor / 100).toFixed(2)}</strong>
                </p>
                {invoice.lines.length > 0 && (
                  <PagedTable>
                    <thead><tr><th>Booking</th><th>Channel</th><th>Campaign</th><th>Fee</th></tr></thead>
                    <tbody>
                      {newestFirst(invoice.lines, "created_at").map((l) => (
                        <tr key={l.booking_id}>
                          <td>{l.booking_id.slice(0, 8)}</td>
                          <td>{l.channel || "—"}</td><td>{l.campaign || "—"}</td>
                          <td>{(l.fee_minor / 100).toFixed(2)} {l.currency}</td>
                        </tr>
                      ))}
                    </tbody>
                  </PagedTable>
                )}
              </div>
            )}

            <div className="card">
              <h2>Where clients come from</h2>
              {funnel.length === 0 ? <p>Nothing recorded yet.</p> : (
                <>
                  <p>
                    {kinds.map((k, i) => (
                      <span key={k}>
                        {i > 0 && " → "}
                        <strong>{kindLabel(k)}</strong> {kindTotal(k)}
                        {kindValue(k) > 0 && ` (${(kindValue(k) / 100).toFixed(2)})`}
                      </span>
                    ))}
                  </p>
                  <p>
                    Chats that became trip requests: <strong>{conv("conversation_started", "request_created")}</strong>
                    {" · "}Trip requests that became bookings: <strong>{conv("request_created", "booking")}</strong>
                  </p>
                  <PagedTable>
                    <thead><tr><th>Step</th><th>Channel</th><th>Campaign</th><th>Count</th><th>Value</th></tr></thead>
                    <tbody>
                      {funnel.map((r, i) => (
                        <tr key={i}>
                          <td>{kindLabel(r.kind)}</td><td>{r.channel ? (LINK_CHANNEL[r.channel.toLowerCase()] ?? r.channel) : "—"}</td><td>{r.campaign || "—"}</td>
                          <td>{r.count}</td><td>{r.value_minor > 0 ? (r.value_minor / 100).toFixed(2) : "—"}</td>
                        </tr>
                      ))}
                    </tbody>
                  </PagedTable>
                </>
              )}
            </div>

            <div className="card">
              <h2>Marketing links</h2>
              {links ? (
                <>
                  {links.active_campaign && (
                    <p className="ok">Campaign running: <strong>{links.active_campaign}</strong>. Every booking button and link is marked with it.</p>
                  )}
                  <PagedTable>
                    <thead><tr><th>Channel</th><th>Booking link</th></tr></thead>
                    <tbody>
                      {Object.entries(links.capture_links).map(([ch, url]) => (
                        <tr key={ch}>
                          <td>{LINK_CHANNEL[ch.toLowerCase()] ?? ch}</td>
                          <td><button className="secondary small" onClick={() => void navigator.clipboard?.writeText(url)}>Copy link</button>{" "}
                            <a href={url} target="_blank" rel="noreferrer">Open</a></td>
                        </tr>
                      ))}
                    </tbody>
                  </PagedTable>
                </>
              ) : <p className="muted">The links can't be shown right now.</p>}
            </div>

        </>) },
        { id: "campaigns", label: "Campaigns", content: (<>
            <div className="card">
              <h2>Broadcast campaign</h2>
              <p className="muted">
                Fan one message out to a segment. Every send keeps its consent gate, weekly cap and
                quiet-hours deferral; re-running the same campaign name is idempotent per client.
              </p>
              <form className="form" onSubmit={(e) => { e.preventDefault(); if (bCampaign && (bBody || bTemplateId) && !(bChannel === "email" && !bSubject)) void broadcast(); }}>
                <fieldset className="form-section">
                  <legend>Message</legend>
                  <div className="form-grid">
                    <div className="field">
                      <label htmlFor="gr-b-name">Campaign name <span className="req">*</span></label>
                      <input id="gr-b-name" required placeholder="e.g. spring-launch" value={bCampaign} onChange={(e) => setBCampaign(e.target.value)} />
                      <small className="hint">Re-running the same name never messages a client twice.</small>
                    </div>
                    <div className="field">
                      <label htmlFor="gr-b-channel">Channel</label>
                      <select id="gr-b-channel" value={bChannel} onChange={(e) => setBChannel(e.target.value)}>
                        <option value="whatsapp">WhatsApp</option>
                        <option value="email">email</option>
                      </select>
                    </div>
                    <div className="field">
                      <label htmlFor="gr-b-template">Template</label>
                      <select id="gr-b-template" value={bTemplateId} onChange={(e) => setBTemplateId(e.target.value)}>
                        <option value="">freeform body…</option>
                        {templates.map((t) => (
                          <option key={t.id} value={t.id}>{t.name} ({t.purpose})</option>
                        ))}
                      </select>
                    </div>
                    <div className="field">
                      <label htmlFor="gr-b-ab"><input id="gr-b-ab" type="checkbox" checked={bAB} onChange={(e) => setBAB(e.target.checked)} disabled={!bTemplateId} /> A/B test</label>
                      <small className="hint">Needs a template and its #b twin.</small>
                    </div>
                    {bChannel === "email" && (
                      <div className="field span-2">
                        <label htmlFor="gr-b-subject">Email subject <span className="req">*</span></label>
                        <input id="gr-b-subject" required value={bSubject} onChange={(e) => setBSubject(e.target.value)} />
                      </div>
                    )}
                    {!bTemplateId && (
                      <div className="field span-2">
                        <label htmlFor="gr-b-body">Message body <span className="req">*</span></label>
                        <textarea id="gr-b-body" rows={3} required value={bBody} onChange={(e) => setBBody(e.target.value)} />
                      </div>
                    )}
                  </div>
                  {bChannel === "email" && (
                    <p className="muted">
                      Email sends go to the client's email address with a mandated unsubscribe footer and
                      List-Unsubscribe header. Consented clients follow the normal cap; b2b-sourced leads
                      (Phase 38) may receive at most two introduction emails before the lane closes.
                    </p>
                  )}
                </fieldset>
                <fieldset className="form-section">
                  <legend>Audience</legend>
                  <div className="form-grid">
                    <div className="field">
                      <label htmlFor="gr-b-tier">Loyalty tier</label>
                      <select id="gr-b-tier" value={bTier} onChange={(e) => setBTier(e.target.value)}>
                        <option value="">any tier</option>
                        <option value="vip">vip</option>
                        <option value="gold">gold</option>
                        <option value="silver">silver</option>
                      </select>
                    </div>
                    <div className="field">
                      <label htmlFor="gr-b-basis">Contact basis</label>
                      <select id="gr-b-basis" value={bBasis} onChange={(e) => setBBasis(e.target.value)}>
                        <option value="">any basis</option>
                        <option value="self_reported">self-reported</option>
                        <option value="partner_consent">partner-consented</option>
                        <option value="b2b_legitimate_interest">b2b sourced</option>
                      </select>
                    </div>
                    <div className="field">
                      <label htmlFor="gr-b-min">Minimum bookings</label>
                      <input id="gr-b-min" type="number" min={0} step={1} value={bMinBookings} onChange={(e) => setBMinBookings(e.target.value)} />
                    </div>
                    <div className="field">
                      <label htmlFor="gr-b-dormant">No booking for at least (days)</label>
                      <input id="gr-b-dormant" type="number" min={0} step={1} value={bDormantDays} onChange={(e) => setBDormantDays(e.target.value)} />
                    </div>
                    <div className="field span-2">
                      <label htmlFor="gr-b-consent"><input id="gr-b-consent" type="checkbox" checked={bConsentOnly} onChange={(e) => setBConsentOnly(e.target.checked)} /> Consented clients only</label>
                    </div>
                  </div>
                </fieldset>
                <div className="form-actions">
                  <button type="submit" disabled={!bCampaign || (!bBody && !bTemplateId) || (bChannel === "email" && !bSubject)}>Send broadcast</button>
                  <button type="button" className="secondary" onClick={previewSegment}>Preview audience</button>
                </div>
              </form>
              {segCount !== null && <p className="ok">Audience: <strong>{segCount}</strong> clients match.</p>}
              {bResult && (
                <p className="ok">
                  {bResult.campaign}: {bResult.matched} matched — {bResult.sent} sent, {bResult.scheduled} scheduled,{" "}
                  {bResult.held} held, {bResult.failed} failed
                  {bResult.variant_a !== undefined && ` · A ${bResult.variant_a} / B ${bResult.variant_b}`}
                </p>
              )}
            </div>

            <div className="card">
              <h2>Campaign funnel</h2>
              <form className="form" onSubmit={(e) => { e.preventDefault(); if (fName) void loadFunnel(); }}>
                <div className="form-grid">
                  <div className="field">
                    <label htmlFor="gr-f-name">Campaign name <span className="req">*</span></label>
                    <input id="gr-f-name" required value={fName} onChange={(e) => setFName(e.target.value)} />
                  </div>
                </div>
                <div className="form-actions"><button type="submit" disabled={!fName}>Load funnel</button></div>
              </form>
              {funnel35 && (
                <>
                  <p>
                    <strong>{funnel35.campaign}</strong> — sent {funnel35.sent} · scheduled {funnel35.scheduled} ·
                    held {funnel35.held} · failed {funnel35.failed} · <strong>converted {funnel35.converted}</strong>
                    {funnel35.variants && ` · A ${funnel35.variants.a ?? 0} sent / B ${funnel35.variants.b ?? 0} sent`}
                  </p>
                  {funnel35.spend_minor > 0 && (
                    <p>
                      spend <strong>{(funnel35.spend_minor / 100).toFixed(2)} {funnel35.currency}</strong>
                      {funnel35.mixed_currency
                        ? " · mixed currencies — ratios withheld (sum is not one money)"
                        : ` · attributed ${(funnel35.attributed_value_minor / 100).toFixed(2)} ${funnel35.currency}` +
                          (funnel35.cost_per_conversion_minor
                            ? ` · cost/conversion ${(funnel35.cost_per_conversion_minor / 100).toFixed(2)} ${funnel35.currency}` : "") +
                          (funnel35.roas ? ` · ROAS ${funnel35.roas.toFixed(2)}×` : "")}
                    </p>
                  )}
                </>
              )}
            </div>

            <div className="card">
              <h2>Campaign economics</h2>
              <p className="muted">
                What each campaign cost (spend ledger) against what the attribution spine earned under
                its name. Fund the next event from evidence: budget follows the lowest
                cost-per-conversion, never the loudest clicks.
              </p>
              <form className="form" onSubmit={(e) => { e.preventDefault(); if (spCampaign && spAmount && !spBad) void recordSpend(); }}>
                <div className="form-grid">
                  <div className="field">
                    <label htmlFor="gr-sp-campaign">Campaign <span className="req">*</span></label>
                    <input id="gr-sp-campaign" required value={spCampaign} onChange={(e) => setSpCampaign(e.target.value)} />
                  </div>
                  <div className="field">
                    <label htmlFor="gr-sp-channel">Channel</label>
                    <input id="gr-sp-channel" placeholder="e.g. paid_search" value={spChannel} onChange={(e) => setSpChannel(e.target.value)} />
                  </div>
                  <div className="field">
                    <label htmlFor="gr-sp-amount">Amount <span className="req">*</span></label>
                    <input id="gr-sp-amount" required inputMode="decimal" placeholder="2500.00" value={spAmount} aria-invalid={spBad || undefined} onChange={(e) => setSpAmount(e.target.value)} />
                    {spBad && <small className="field-error">Type an amount, e.g. 2500.00.</small>}
                  </div>
                  <div className="field">
                    <label htmlFor="gr-sp-currency">Currency</label>
                    <select id="gr-sp-currency" value={spCurrency} onChange={(e) => setSpCurrency(e.target.value)}>
                      {currencyChoices(biz).map((c) => <option key={c} value={c}>{c}</option>)}
                    </select>
                  </div>
                  <div className="field span-2">
                    <label htmlFor="gr-sp-note">Note</label>
                    <input id="gr-sp-note" placeholder="e.g. invoice reference" value={spNote} onChange={(e) => setSpNote(e.target.value)} />
                  </div>
                </div>
                <div className="form-actions"><button type="submit" disabled={!spCampaign || !spAmount}>Record spend</button></div>
              </form>
              {spMsg && <p className="ok">{spMsg}</p>}
              {board.length === 0 ? <p>No campaigns yet — run a broadcast or record spend.</p> : (
                <PagedTable>
                  <thead><tr>
                    <th>Campaign</th><th>Sent</th><th>Converted</th><th>Spend</th>
                    <th>Attributed</th><th>Cost/conv</th><th>ROAS</th>
                  </tr></thead>
                  <tbody>
                    {board.map((c) => (
                      <tr key={c.campaign}>
                        <td><strong>{c.campaign}</strong></td>
                        <td>{c.sent}</td>
                        <td>{c.converted}</td>
                        <td>{c.spend_minor ? `${(c.spend_minor / 100).toFixed(2)} ${c.currency || ""}` : "—"}
                          {c.mixed_currency ? " ⚠ mixed" : ""}</td>
                        <td>{c.attributed_value_minor ? `${(c.attributed_value_minor / 100).toFixed(2)} ${c.currency || ""}` : "—"}</td>
                        <td>{c.cost_per_conversion_minor ? `${(c.cost_per_conversion_minor / 100).toFixed(2)} ${c.currency || ""}` : "—"}</td>
                        <td>{c.roas ? `${c.roas.toFixed(2)}×` : "—"}</td>
                      </tr>
                    ))}
                  </tbody>
                </PagedTable>
              )}
            </div>

        </>) },
        { id: "referrals", label: "Referrals and promos", content: (<>
            <div className="card">
              <h2>Referral leaderboard</h2>
              {leaders.length === 0 ? <p>No referral conversions yet — share a client's code to start the loop.</p> : (
                <PagedTable>
                  <thead><tr><th>#</th><th>Client</th><th>Code</th><th>Conversions</th><th>Rewards earned</th></tr></thead>
                  <tbody>
                    {leaders.map((r, i) => (
                      <tr key={r.client_id}>
                        <td>{i + 1}</td>
                        <td>{r.name || r.client_id.slice(0, 8)}</td>
                        <td><strong>{r.code}</strong></td>
                        <td>{r.conversions}</td>
                        <td>{(r.rewards_minor / 100).toFixed(2)} {r.currency || ""}</td>
                      </tr>
                    ))}
                  </tbody>
                </PagedTable>
              )}
            </div>

            <div className="card">
              <h2>Client referral codes</h2>
              <form className="form" onSubmit={(e) => { e.preventDefault(); void getCode(); }}>
                <div className="form-grid">
                  <div className="field">
                    <label htmlFor="gr-ref-client">Client id</label>
                    <input id="gr-ref-client" value={clientId} onChange={(e) => setClientId(e.target.value)} />
                  </div>
                  {code && <div className="field"><span className="muted">Code</span><strong>{code}</strong></div>}
                </div>
                <div className="form-actions">
                  <button type="submit">Get code</button>
                  <button type="button" className="secondary" onClick={getRewards} disabled={!clientId}>Rewards</button>
                </div>
              </form>
              <p className="muted">
                Share as a capture link: <code>/capture?ref={code || "VIP-…"}</code> — the referee's
                first booking fires <code>referral.converted</code> and lands in the funnel above.
                Both sides earn credit per the tenant's reward program (referrer % + referee
                welcome %, optional cap and expiry); credit redeems against the holder's next
                payment link and a refund never burns it.
              </p>
              {rewards && (
                <>
                  <p>
                    Redeemable balance: <strong>{(rewards.balance_minor / 100).toFixed(2)}</strong>
                    {rewards.rewards[0] ? ` ${rewards.rewards[0].currency}` : ""}
                  </p>
                  {rewards.rewards.length === 0 ? <p>No rewards yet.</p> : (
                    <PagedTable>
                      <thead><tr><th>When</th><th>Kind</th><th>Amount</th><th>State</th><th>Expires</th></tr></thead>
                      <tbody>
                        {newestFirst(rewards.rewards, "created_at").map((rw) => (
                          <tr key={rw.id}>
                            <td>{fmtDateTime(rw.created_at)}</td>
                            <td>{rw.kind === "referee_welcome" ? "welcome credit" : "referral reward"}</td>
                            <td>{(rw.amount_minor / 100).toFixed(2)} {rw.currency}</td>
                            <td>{rw.state}</td>
                            <td>{rw.expires_at ? fmtDate(rw.expires_at) : "never"}</td>
                          </tr>
                        ))}
                      </tbody>
                    </PagedTable>
                  )}
                </>
              )}
            </div>

            <div className="card">
              <h2>Promo campaigns</h2>
              <p className="muted">
                Fixed-credit codes clients redeem once each — the credit lands in their reward
                balance and comes off their next payment link automatically.
              </p>
              <form className="form" onSubmit={(e) => { e.preventDefault(); if (pCode && pCredit && !pCreditBad && !pMaxBad && !pDaysBad) void createPromo(); }}>
                <div className="form-grid">
                  <div className="field">
                    <label htmlFor="gr-p-code">Code <span className="req">*</span></label>
                    <input id="gr-p-code" required placeholder="e.g. SUMMER25" value={pCode} onChange={(e) => setPCode(e.target.value)} />
                  </div>
                  <div className="field">
                    <label htmlFor="gr-p-credit">Credit <span className="req">*</span></label>
                    <input id="gr-p-credit" required inputMode="decimal" placeholder="25.00" value={pCredit} aria-invalid={pCreditBad || undefined} onChange={(e) => setPCredit(e.target.value)} />
                    {pCreditBad && <small className="field-error">Type an amount, e.g. 25.00.</small>}
                  </div>
                  <div className="field">
                    <label htmlFor="gr-p-currency">Currency</label>
                    <select id="gr-p-currency" value={pCurrency} onChange={(e) => setPCurrency(e.target.value)}>
                      {currencyChoices(biz).map((c) => <option key={c} value={c}>{c}</option>)}
                    </select>
                  </div>
                  <div className="field">
                    <label htmlFor="gr-p-max">Most redemptions</label>
                    <input id="gr-p-max" inputMode="numeric" value={pMax} aria-invalid={pMaxBad || undefined} onChange={(e) => setPMax(e.target.value)} />
                    {pMaxBad ? <small className="field-error">Use a whole number.</small> : <small className="hint">Empty means no limit.</small>}
                  </div>
                  <div className="field">
                    <label htmlFor="gr-p-days">Valid for (days)</label>
                    <input id="gr-p-days" inputMode="numeric" value={pDays} aria-invalid={pDaysBad || undefined} onChange={(e) => setPDays(e.target.value)} />
                    {pDaysBad ? <small className="field-error">Use a whole number.</small> : <small className="hint">Empty means it never expires.</small>}
                  </div>
                  <div className="field">
                    <label htmlFor="gr-p-gift"><input id="gr-p-gift" type="checkbox" checked={pGift} onChange={(e) => setPGift(e.target.checked)} /> Gift voucher</label>
                    <small className="hint">One-recipient voucher an existing client hands to a non-client.</small>
                  </div>
                  <div className="field">
                    <label htmlFor="gr-p-switch"><input id="gr-p-switch" type="checkbox" checked={pSwitch} onChange={(e) => setPSwitch(e.target.checked)} /> Switch offer</label>
                    <small className="hint">Competitor-switch offer; redemption alerts your operators.</small>
                  </div>
                </div>
                <div className="form-actions"><button type="submit" disabled={!pCode || !pCredit}>Create</button></div>
              </form>
              {promos.length === 0 ? <p>No campaigns yet.</p> : (
                <PagedTable>
                  <thead><tr><th>Code</th><th>Credit</th><th>Cap</th><th>Kind</th><th>Expires</th><th>Status</th></tr></thead>
                  <tbody>
                    {newestFirst(promos, "created_at").map((pr) => (
                      <tr key={pr.id}>
                        <td><strong>{pr.code}</strong></td>
                        <td>{(pr.credit_minor / 100).toFixed(2)} {pr.currency}</td>
                        <td>{pr.max_redemptions || "∞"}</td>
                        <td>{pr.gift ? "gift voucher" : pr.switch_offer ? "switch offer" : "promo"}</td>
                        <td>{pr.expires_at ? fmtDate(pr.expires_at) : "never"}</td>
                        <td>{pr.active ? "active" : "inactive"}</td>
                      </tr>
                    ))}
                  </tbody>
                </PagedTable>
              )}
            </div>

        </>) },
        { id: "outreach", label: "Outreach", content: (<>
            <div className="card">
              <h2>Outreach composer</h2>
              <form className="form" onSubmit={(e) => { e.preventDefault(); if (oClient && (oBody || oTemplate || oTemplateId) && !(oChannel === "email" && !oSubject)) void send(); }}>
                <div className="form-grid">
                  <div className="field">
                    <label htmlFor="gr-o-client">Client id <span className="req">*</span></label>
                    <input id="gr-o-client" required value={oClient} onChange={(e) => setOClient(e.target.value)} />
                  </div>
                  <div className="field">
                    <label htmlFor="gr-o-purpose">Purpose</label>
                    <select id="gr-o-purpose" value={oPurpose} onChange={(e) => setOPurpose(e.target.value)}>
                      <option value="service">service</option>
                      <option value="marketing">marketing</option>
                    </select>
                  </div>
                  <div className="field">
                    <label htmlFor="gr-o-channel">Channel</label>
                    <select id="gr-o-channel" value={oChannel} onChange={(e) => setOChannel(e.target.value)}>
                      <option value="whatsapp">WhatsApp</option>
                      <option value="email">email</option>
                    </select>
                  </div>
                  <div className="field">
                    <label htmlFor="gr-o-when">Send later (optional)</label>
                    <input id="gr-o-when" type="datetime-local" value={oWhen} onChange={(e) => setOWhen(e.target.value)} />
                  </div>
                  {oChannel === "email" && (
                    <div className="field span-2">
                      <label htmlFor="gr-o-subject">Subject <span className="req">*</span></label>
                      <input id="gr-o-subject" required value={oSubject} onChange={(e) => setOSubject(e.target.value)} />
                    </div>
                  )}
                  <div className="field span-2">
                    <label htmlFor="gr-o-body">Body</label>
                    <textarea id="gr-o-body" rows={3} value={oBody} onChange={(e) => setOBody(e.target.value)} disabled={!!oTemplateId} />
                    <small className="hint">Freeform text works inside the 24-hour conversation window.</small>
                  </div>
                  <div className="field">
                    <label htmlFor="gr-o-tpl">Saved template</label>
                    <select id="gr-o-tpl" value={oTemplateId} onChange={(e) => setOTemplateId(e.target.value)}>
                      <option value="">none</option>
                      {templates.map((t) => (
                        <option key={t.id} value={t.id}>{t.name} ({t.purpose})</option>
                      ))}
                    </select>
                  </div>
                  <div className="field">
                    <label htmlFor="gr-o-watpl">Or approved WhatsApp template name</label>
                    <input id="gr-o-watpl" value={oTemplate} onChange={(e) => setOTemplate(e.target.value)} />
                  </div>
                </div>
                {verdict && (
                  <p className={verdict.allowed ? "ok" : "error"} role="status">
                    {verdict.allowed ? "allowed" : `held — ${verdict.reason}`}
                    {oPurpose === "marketing" &&
                      ` · consent ${verdict.marketing_consent ? "yes" : "no"} · ${verdict.marketing_sent_7d}/${verdict.marketing_cap} this week`}
                    {verdict.email_bounce_rate !== undefined &&
                      ` · email bounce ${(verdict.email_bounce_rate * 100).toFixed(1)}% (${verdict.email_sent_7d} sent 7d)`}
                    {verdict.email_suppressed && " · address suppressed"}
                    {verdict.wa_unreachable && " · WA number unreachable"}
                    {verdict.reengagement_touch && " · re-engagement touch (1 per 90d)"}
                  </p>
                )}
                <div className="form-actions">
                  <button type="submit" disabled={!oClient || (!oBody && !oTemplate && !oTemplateId) || (oChannel === "email" && !oSubject)}>Send</button>
                  <button type="button" className="secondary" onClick={checkVerdict}>Check verdict</button>
                </div>
              </form>
              {oTemplateId && (
                <p className="muted">Body renders server-side from the template — {"{{client_name}}"} and {"{{tenant_name}}"} are substituted at send time.</p>
              )}
              {sentMsg && <p className="ok">{sentMsg}</p>}
            </div>

            <div className="card">
              <h2>Message templates</h2>
              <form className="form" onSubmit={(e) => { e.preventDefault(); if (tplName && tplBody) void saveTemplate(); }}>
                <div className="form-grid">
                  <div className="field">
                    <label htmlFor="gr-t-name">Name <span className="req">*</span></label>
                    <input id="gr-t-name" required placeholder="e.g. winback-q4" value={tplName} onChange={(e) => setTplName(e.target.value)} />
                  </div>
                  <div className="field">
                    <label htmlFor="gr-t-purpose">Purpose</label>
                    <select id="gr-t-purpose" value={tplPurpose} onChange={(e) => setTplPurpose(e.target.value)}>
                      <option value="any">any purpose</option>
                      <option value="service">service</option>
                      <option value="marketing">marketing</option>
                    </select>
                  </div>
                  <div className="field span-2">
                    <label htmlFor="gr-t-body">Body <span className="req">*</span></label>
                    <textarea id="gr-t-body" required rows={3} value={tplBody} onChange={(e) => setTplBody(e.target.value)} />
                    <small className="hint">{"{{client_name}}"} and {"{{tenant_name}}"} are filled in when sent.</small>
                  </div>
                </div>
                <div className="form-actions"><button type="submit" disabled={!tplName || !tplBody}>Save template</button></div>
              </form>
              {templates.length === 0 ? <p>No templates yet.</p> : (
                <PagedTable>
                  <thead><tr><th>Name</th><th>Purpose</th><th>Body</th><th>Updated</th><th></th></tr></thead>
                  <tbody>
                    {newestFirst(templates, "updated_at").map((t) => (
                      <tr key={t.id}>
                        <td>{t.name}</td>
                        <td>{t.purpose}</td>
                        <td>{t.body.length > 60 ? t.body.slice(0, 60) + "…" : t.body}</td>
                        <td>{fmtDate(t.updated_at)}</td>
                        <td><button onClick={() => void deleteTemplate(t.id)}>Delete</button></td>
                      </tr>
                    ))}
                  </tbody>
                </PagedTable>
              )}
            </div>

            <div className="card">
              <h2>Recent outreach sends</h2>
              <div style={{ marginBottom: 8, display: "flex", gap: 4 }}>
                <button className={sendsView === "feed" ? "" : "secondary"} onClick={() => setSendsView("feed")}>Feed</button>
                <button className={sendsView === "table" ? "" : "secondary"} onClick={() => setSendsView("table")}>Table</button>
              </div>
              {sends.length === 0 ? <p>No outreach sends yet.</p> : sendsView === "feed" ? (
                <div className="outfeed">
                  <PagedList items={newestFirst(sends, "created_at")} render={(s) => (
                    <div className={`bubble ${s.status}`} key={s.id}>
                      <div className="bubble-head">
                        {s.channel === "email" ? "✉ " : ""}{s.purpose}{s.template ? ` · ${s.template}` : ""} → client {s.client_id.slice(0, 8)}
                      </div>
                      {s.channel === "email" && s.subject && <div className="bubble-foot"><strong>{s.subject}</strong></div>}
                      {s.body && <div className="bubble-body">{s.body}</div>}
                      <div className="bubble-foot">
                        <span className={`chip chip-${s.status}`}>
                          {sendStatus(s.status)}{s.status === "scheduled" && s.scheduled_for
                            ? ` · ${fmtDateTime(s.scheduled_for)}` : ""}
                        </span>
                        {sendDetail(s.status, s.detail) ? ` ${sendDetail(s.status, s.detail)}` : ""} · {fmtDateTime(s.created_at)}
                      </div>
                    </div>
                  )} />
                </div>
              ) : (
                <PagedTable>
                  <thead><tr><th>When</th><th>Client</th><th>Channel</th><th>Purpose</th><th>Status</th><th>Detail</th></tr></thead>
                  <tbody>
                    {newestFirst(sends, "created_at").map((s) => (
                      <tr key={s.id}>
                        <td>{fmtDateTime(s.created_at)}</td>
                        <td>{s.client_id.slice(0, 8)}</td>
                        <td>{({ whatsapp: "WhatsApp", email: "E-mail", sms: "SMS", push: "App" } as Record<string, string>)[s.channel || "whatsapp"] ?? s.channel}</td>
                        <td>{s.purpose}</td>
                        <td>{sendStatus(s.status)}{s.status === "scheduled" && s.scheduled_for
                          ? ` (${fmtDateTime(s.scheduled_for)})` : ""}</td>
                        <td>{sendDetail(s.status, s.detail) || "—"}</td>
                      </tr>
                    ))}
                  </tbody>
                </PagedTable>
              )}
            </div>
            <div className="card">
              <h2>Email suppressions</h2>
              <p className="muted">
                Addresses the ESP reported hard-bounced or complained land here automatically and every
                email lane — marketing and service — holds for them: re-mailing a dead address is the
                single biggest bounce driver. Add an address manually to block it; remove one only when
                it verifiably works again. Clients with {8}+ marketing emails and zero opens sunset out
                of the marketing lane on their own — no list entry needed.
              </p>
              <form className="form" onSubmit={(e) => { e.preventDefault(); if (supEmail && !supBad) void addSuppression(); }}>
                <div className="form-grid">
                  <div className="field">
                    <label htmlFor="gr-sup-email">E-mail address <span className="req">*</span></label>
                    <input id="gr-sup-email" type="email" required placeholder="address@example.com" value={supEmail} aria-invalid={supBad || undefined} onChange={(e) => setSupEmail(e.target.value)} />
                    {supBad && <small className="field-error">That doesn't look like an e-mail address.</small>}
                  </div>
                  <div className="field">
                    <label htmlFor="gr-sup-reason">Reason</label>
                    <select id="gr-sup-reason" value={supReason} onChange={(e) => setSupReason(e.target.value)}>
                      <option value="manual">manual</option>
                      <option value="hard_bounce">hard bounce</option>
                      <option value="complaint">complaint</option>
                    </select>
                  </div>
                </div>
                <div className="form-actions"><button type="submit" disabled={!supEmail}>Suppress</button></div>
              </form>
              {supMsg && <p className="ok">{supMsg}</p>}
              {suppressions.length === 0 ? <p>No suppressed addresses — the list is clean.</p> : (
                <PagedTable>
                  <thead><tr><th>Address</th><th>Reason</th><th>Source</th><th>Since</th><th></th></tr></thead>
                  <tbody>
                    {newestFirst(suppressions, "created_at").map((s) => (
                      <tr key={s.id}>
                        <td><strong>{s.email}</strong></td>
                        <td>{s.reason}</td>
                        <td>{s.source_ref || "—"}</td>
                        <td>{fmtDate(s.created_at)}</td>
                        <td><button onClick={() => removeSuppression(s.email)}>Remove</button></td>
                      </tr>
                    ))}
                  </tbody>
                </PagedTable>
              )}
            </div>

        </>) },
        { id: "packs", label: "Industry packs", content: <IndustryPacks /> },
      ]} />
</div>
  );
}

// ------------------------------------------------------------ Phase 55: industry packs

type Pack = {
  slug: string;
  name: string;
  service_ids: string[];
  pitch?: Record<string, string>;
  promo_id?: string;
  active: boolean;
};

type CatalogSvc = { id: string; name: string; vertical: string; active: boolean };

type LaunchResult = {
  campaign: string;
  notice?: string;
  pack_url: string;
  segment: Record<string, unknown>;
  result: { matched: number; sent: number; scheduled: number; held: number; failed: number };
};

function IndustryPacks() {
  const [tenantSlug, setTenantSlug] = useState("");
  const [siteCfg, setSiteCfg] = useState<Record<string, unknown>>({});
  const [packs, setPacks] = useState<Pack[]>([]);
  const [catalog, setCatalog] = useState<CatalogSvc[]>([]);
  const [name, setName] = useState("");
  const [picked, setPicked] = useState<string[]>([]);
  const [pitch, setPitch] = useState("");
  const [launchBody, setLaunchBody] = useState<Record<string, string>>({});
  const [launchChannel, setLaunchChannel] = useState<Record<string, string>>({});
  const [launchOut, setLaunchOut] = useState<Record<string, LaunchResult>>({});
  const [err, setErr] = useState("");
  const [note, setNote] = useState("");

  const load = useCallback(() => {
    api.get<{ slug: string; site_config?: Record<string, unknown> }>("/v1/tenant")
      .then((t) => {
        setTenantSlug(t.slug);
        setSiteCfg(t.site_config ?? {});
        setPacks(((t.site_config ?? {}).packs as Pack[]) ?? []);
      })
      .catch((e) => setErr(String(e)));
    api.get<CatalogSvc[]>("/v1/catalog").then(setCatalog).catch(() => {});
  }, []);
  useEffect(load, [load]);

  const savePacks = async (next: Pack[]) => {
    setErr("");
    try {
      await api.put("/v1/tenant", { site_config: { ...siteCfg, packs: next } });
      setNote("Packs saved — live on your public site.");
      load();
    } catch (e) { setErr(String(e)); }
  };

  const slugify = (s: string) =>
    s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 60);

  const create = async () => {
    const slug = slugify(name);
    if (!slug || picked.length === 0) { setErr("Name and at least one service required."); return; }
    if (packs.some((p) => p.slug === slug)) { setErr("A pack with that slug already exists."); return; }
    await savePacks([...packs, {
      slug, name: name.trim(), service_ids: picked,
      pitch: pitch.trim() ? { en: pitch.trim() } : undefined, active: true,
    }]);
    setName(""); setPicked([]); setPitch("");
  };

  const toggleActive = (slug: string) =>
    void savePacks(packs.map((p) => (p.slug === slug ? { ...p, active: !p.active } : p)));

  const removePack = (slug: string) => {
    if (!window.confirm(`Delete pack "${slug}"? Campaign history stays in the ledger.`)) return;
    void savePacks(packs.filter((p) => p.slug !== slug));
  };

  const launch = async (slug: string) => {
    setErr("");
    try {
      const body: Record<string, unknown> = { body: launchBody[slug] ?? "" };
      if (launchChannel[slug]) body.channel = launchChannel[slug];
      const r = await api.post<LaunchResult>(`/v1/packs/${encodeURIComponent(slug)}/launch`, body);
      setLaunchOut((m) => ({ ...m, [slug]: r }));
    } catch (e) { setErr(String(e)); }
  };

  return (
    <div className="card">
      <h2>Industry packs</h2>
      <p className="muted">
        Curated, campaignable service bundles — each pack gets a public landing page
        (real catalog services and prices only) and a one-click campaign pre-segmented
        to the pack's vertical. A pack with nothing bookable has no page.
      </p>
      {err && <p className="error">{err}</p>}
      {note && <p className="notice">{note}</p>}

      {/* Packs have no timestamp; new ones are appended, so reversed = newest first. */}
      <PagedList items={[...packs].reverse()} render={(p) => (
        <div key={p.slug} style={{ borderTop: "1px solid #eee", padding: "10px 0" }}>
          <div className="row" style={{ gap: 8, alignItems: "center", flexWrap: "wrap" }}>
            <strong>{p.name}</strong>
            <span className="badge">{p.active ? "active" : "off"}</span>
            <span className="muted">{p.service_ids.length} services</span>
            {tenantSlug && (
              <a href={`/site/${tenantSlug}/packs/${p.slug}`} target="_blank" rel="noreferrer">
                /packs/{p.slug}
              </a>
            )}
            <span style={{ flex: 1 }} />
            <button className="secondary" onClick={() => toggleActive(p.slug)}>
              {p.active ? "Deactivate" : "Activate"}
            </button>
            <button className="secondary" onClick={() => removePack(p.slug)}>Delete</button>
          </div>
          <form className="form" style={{ marginTop: 6 }} onSubmit={(e) => { e.preventDefault(); if ((launchBody[p.slug] ?? "").trim()) void launch(p.slug); }}>
            <div className="form-grid">
              <div className="field span-2">
                <label htmlFor={`gr-pk-body-${p.slug}`}>Campaign message <span className="req">*</span></label>
                <textarea id={`gr-pk-body-${p.slug}`} rows={2} value={launchBody[p.slug] ?? ""}
                  onChange={(e) => setLaunchBody((m) => ({ ...m, [p.slug]: e.target.value }))} />
              </div>
              <div className="field">
                <label htmlFor={`gr-pk-ch-${p.slug}`}>Channel</label>
                <select id={`gr-pk-ch-${p.slug}`} value={launchChannel[p.slug] ?? ""}
                  onChange={(e) => setLaunchChannel((m) => ({ ...m, [p.slug]: e.target.value }))}>
                  <option value="">whatsapp</option>
                  <option value="email">email</option>
                </select>
              </div>
            </div>
            <div className="form-actions">
              <button type="submit" disabled={!(launchBody[p.slug] ?? "").trim()}>Launch campaign</button>
            </div>
          </form>
          {launchOut[p.slug] && (
            <p className="muted" style={{ marginTop: 6 }}>
              campaign <code>{launchOut[p.slug].campaign}</code> — matched {launchOut[p.slug].result.matched},
              sent {launchOut[p.slug].result.sent}, held {launchOut[p.slug].result.held}
              {launchOut[p.slug].notice ? ` · ${launchOut[p.slug].notice}` : ""}
            </p>
          )}
        </div>
      )} />

      <h3 style={{ margin: "14px 0 4px" }}>New pack</h3>
      <form className="form" onSubmit={(e) => { e.preventDefault(); void create(); }}>
        <div className="form-grid">
          <div className="field">
            <label htmlFor="gr-pk-name">Pack name <span className="req">*</span></label>
            <input id="gr-pk-name" required placeholder="e.g. F1 Race Weekend" value={name} onChange={(e) => setName(e.target.value)} />
            {name.trim() && packs.some((p) => p.slug === slugify(name))
              ? <small className="field-error">A pack with that name already exists.</small>
              : name.trim() && <small className="hint">Page address: /packs/{slugify(name)}</small>}
          </div>
          <div className="field">
            <label htmlFor="gr-pk-pitch">Pitch</label>
            <input id="gr-pk-pitch" value={pitch} onChange={(e) => setPitch(e.target.value)} />
            <small className="hint">Plain text, shown on the pack page.</small>
          </div>
        </div>
        <fieldset className="form-section">
          <legend>Services <span className="req">*</span></legend>
          <div style={{ display: "flex", flexWrap: "wrap", gap: 12, margin: "8px 0" }}>
            {catalog.map((s) => (
              <label key={s.id} style={{ display: "flex", alignItems: "center", gap: 6 }}>
                <input type="checkbox"
                  checked={picked.includes(s.id)}
                  onChange={() =>
                    setPicked((cur) => cur.includes(s.id) ? cur.filter((x) => x !== s.id) : [...cur, s.id])
                  } />
                {s.name} <span className="muted">{s.vertical}</span>
              </label>
            ))}
          </div>
          {catalog.length > 0 && picked.length === 0 && <small className="hint">Pick at least one service.</small>}
        </fieldset>
        <div className="form-actions">
          <button type="submit" disabled={!name.trim() || picked.length === 0}>Create pack</button>
        </div>
      </form>
    </div>
  );
}
