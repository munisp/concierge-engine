import { useEffect, useState } from "react";
import { api, askChangeReason, getTenantId } from "../api";
import type { Tenant } from "../types";
import { fmtDateTime, setBusinessZone } from "../time";
import ExportCSV from "../components/ExportCSV";
import ImageUpload from "../components/ImageUpload";
import { CaptureKPICard, ConnectedServicesCard, PrivacyNoticeCard } from "../components/Wave5Cards";
import PagedTable from "../components/PagedTable";
import Tabs from "../components/Tabs";
import { newestFirst } from "../lists";
import { phoneExample, useBusinessCurrency } from "../currency";
import { zoneLabel } from "../labels";

// Tenant settings (Phase 24): every config object that was API-only now has
// an editor. Each card PUTs ONLY its own object — the API applies patches
// selectively, so saving the operator roster can never wipe the tax engine.

function useTenant() {
  const [tenant, setTenant] = useState<Tenant | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!getTenantId()) return;
    api.get<Tenant>("/v1/tenant").then(setTenant).catch((e) => setError(String(e)));
  }, []);
  return { tenant, setTenant, error };
}

async function save(patch: Record<string, unknown>): Promise<string> {
  await api.put("/v1/tenant", patch);
  return "saved";
}

function SaveButton({ onSave, label }: { onSave: () => Promise<string>; label?: string }) {
  const [msg, setMsg] = useState("");
  return (
    <div className="form-actions">
      <button type="button" onClick={() => { onSave().then(setMsg).catch((e) => setMsg(String(e))); }}>
        {label ?? "Save"}
      </button>
      {msg && <span className={msg === "saved" || msg === "not saved" ? "muted" : "field-error"} role="status">{msg === "saved" ? "Saved." : msg}</span>}
    </div>
  );
}

type FollowUpResult = {
  post_trip_sent: number;
  win_back_sent: number;
  win_back_held: number;
  lead_nudge_sent: number;
  lead_nudge_held: number;
  clients_scanned: number;
};

function RunFollowUps() {
  const [msg, setMsg] = useState("");
  async function run() {
    try {
      const r = await api.post<FollowUpResult>("/v1/followups/run");
      setMsg(`${r.post_trip_sent} post-trip sent, ${r.win_back_sent} win-back sent, ` +
        `${r.win_back_held} held, ${r.lead_nudge_sent} lead nudges sent, ` +
        `${r.lead_nudge_held} held (no consent), ${r.clients_scanned} clients scanned`);
    } catch (e) {
      setMsg(String(e));
    }
  }
  return (
    <>
      <button onClick={() => void run()}>Run sweep now</button>
      {msg && <p className="muted">{msg}</p>}
    </>
  );
}

type RetentionResult = {
  geo_stamps_purged: number;
  message_bodies_scrubbed: number;
  attribution_purged: number;
  disabled: boolean;
};

function RunRetention() {
  const [msg, setMsg] = useState("");
  async function run() {
    try {
      const r = await api.post<RetentionResult>("/v1/retention/run");
      setMsg(r.disabled
        ? "Retention is disabled for this tenant — nothing swept."
        : `${r.geo_stamps_purged} geo stamps purged, ${r.message_bodies_scrubbed} message bodies scrubbed, ` +
          `${r.attribution_purged} attribution events purged`);
    } catch (e) {
      setMsg(String(e));
    }
  }
  return (
    <>
      <button onClick={() => void run()}>Run retention sweep now</button>
      {msg && <p className="muted">{msg}</p>}
    </>
  );
}

type StorageEngine = {
  engine: string;
  detail: string;
  legacy: boolean;
  reachable?: boolean;
};

// Phase 49: Apache OpenDAL storage engine provenance + legacy→object
// media backfill.
function StorageCard() {
  const [eng, setEng] = useState<StorageEngine | null>(null);
  const [msg, setMsg] = useState("");
  useEffect(() => {
    api.get<StorageEngine>("/v1/storage/engine").then(setEng).catch((e) => setMsg(String(e)));
  }, []);
  async function backfill() {
    try {
      const r = await api.post<{ migrated: number; skipped: number }>("/v1/media/backfill");
      setMsg(`${r.migrated} photos and files moved to the file store, ${r.skipped} were already there.`);
    } catch (e) {
      setMsg(String(e));
    }
  }
  return (
    <div className="card">
      <h2>Photo and file storage</h2>
      {eng ? (
        <p className="muted">
          {eng.legacy
            ? "Photos and files are kept inside the database."
            : eng.reachable === false
              ? "The file store can't be reached right now. Photos and files will show again once it is back."
              : "Photos and files are kept in the file store."}
        </p>
      ) : (
        <p className="muted">Loading…</p>
      )}
      {eng && !eng.legacy && <button onClick={() => void backfill()}>Move older photos and files to the file store</button>}
      {msg && <p className="muted">{msg}</p>}
    </div>
  );
}

// Time zone + identity-check limits (2026-12-16). Times across the console, the desks and the guest pages
// are shown in this zone; the limits are booking totals in the business's own currency.
const ZONES = [
  "Europe/Lisbon", "Europe/London", "Europe/Madrid", "Europe/Paris", "Africa/Lagos", "Africa/Accra",
  "Africa/Nairobi", "Africa/Johannesburg", "Asia/Dubai", "America/New_York", "UTC",
];

function BusinessBasics({ tenant }: { tenant: Tenant }) {
  const cur = tenant.pricing_rules?.currency ?? "";
  const [zone, setZone] = useState(tenant.time_zone ?? "");
  const kyc = tenant.kyc_config ?? {};
  // Shown in whole currency units; 0 = platform default (EUR 10,000 / EUR 100,000).
  const [std, setStd] = useState(((kyc.standard_above_minor ?? 0) / 100).toString());
  const [enh, setEnh] = useState(((kyc.enhanced_above_minor ?? 0) / 100).toString());
  const [kycOff, setKycOff] = useState(kyc.disabled ?? false);
  const zones = ZONES.includes(zone) || !zone ? ZONES : [zone, ...ZONES];
  return (
    <div className="card">
      <h2>Time zone and identity checks</h2>
      <p className="muted">
        Every time in the console, on the hotel and agency desks and on the guest's tracking page is shown in
        this zone, and pick-up times typed in are read in it, wherever the person looking is.
      </p>
      <div className="form-grid">
        <div className="field">
          <label htmlFor="bb-zone">Time zone</label>
          <select id="bb-zone" value={zone} onChange={(e) => setZone(e.target.value)}>
            {zones.map((z) => <option key={z} value={z}>{zoneLabel(z)}</option>)}
          </select>
        </div>
      </div>
      <fieldset className="form-section">
        <legend>Identity checks</legend>
        <p className="muted">A booking at or above a limit needs the client's identity check first.</p>
        <div className="form-grid">
          <div className="field">
            <label htmlFor="bb-std">Standard check from ({cur || "business currency"})</label>
            <input id="bb-std" type="number" min={0} step="1" inputMode="decimal" value={std} onChange={(e) => setStd(e.target.value)} />
            <small className="hint">0 uses the platform default.</small>
          </div>
          <div className="field">
            <label htmlFor="bb-enh">Enhanced check from ({cur || "business currency"})</label>
            <input id="bb-enh" type="number" min={0} step="1" inputMode="decimal" value={enh} onChange={(e) => setEnh(e.target.value)} />
            <small className="hint">0 uses the platform default.</small>
          </div>
          <div className="field span-2">
            <label className="row" style={{ alignItems: "center", gap: 6 }}><input type="checkbox" checked={kycOff} onChange={(e) => setKycOff(e.target.checked)} /> No identity checks</label>
          </div>
        </div>
      </fieldset>
      <SaveButton onSave={async () => {
        const msg = await save({
          time_zone: zone,
          kyc_config: {
            ...kyc, disabled: kycOff,
            standard_above_minor: Math.round(Number(std || 0) * 100),
            enhanced_above_minor: Math.round(Number(enh || 0) * 100),
          },
        });
        setBusinessZone(zone);
        return msg;
      }} />
    </div>
  );
}

// Guest e-mails (DDPortugal, 2026-12-21): booking confirmation, chauffeur details before pickup, cancellation.
type NoticeSettings = {
  enabled: boolean; confirmation_off?: boolean; chauffeur_off?: boolean; cancellation_off?: boolean;
  on_the_way_off?: boolean; arrived_off?: boolean; changed_off?: boolean;
  chauffeur_hours_before?: number; copy_to?: string; reply_to?: string; contact_phone?: string; default_lang?: string;
  terms?: Record<string, string>; ground_rules?: Record<string, string>;
  logo_url?: string; messages?: Record<string, string>;
  track_whatsapp?: boolean; track_sms?: boolean;
};

function GuestEmailSettings() {
  const [s, setS] = useState<NoticeSettings | null>(null);
  useEffect(() => { void api.get<NoticeSettings>("/v1/notice-settings").then(setS).catch(() => setS({ enabled: false })); }, []);
  const [upErr, setUpErr] = useState("");
  if (!s) return null;
  const set = (patch: Partial<NoticeSettings>) => setS({ ...s, ...patch });
  const text = (field: "terms" | "ground_rules", lang: string, v: string) => set({ [field]: { ...(s[field] ?? {}), [lang]: v } });
  return (
    <div className="card">
      <h2>Guest e-mails</h2>
      <p className="muted">Sent automatically to the guest, the booking's billing contact and the partner who booked, with a copy
        to your inbox: a confirmation when a booking is confirmed, the chauffeur's details (name, phone, car, plate) before pickup
        — and again if the chauffeur changes — when the chauffeur sets off (with the live map link) and arrives, when a booking's
        details are changed, and a confirmation when a booking is cancelled, with any fee. In Portuguese for
        guests whose language is Portuguese. Staff can preview and resend them from the dispatch board.</p>
      <label className="row" style={{ alignItems: "center", gap: 6 }}><input type="checkbox" checked={s.enabled} onChange={(e) => set({ enabled: e.target.checked })} /> <strong>Send guest e-mails</strong></label>
      <fieldset className="form-section">
      <legend>Which e-mails</legend>
      <div className="row" style={{ gap: 16, flexWrap: "wrap" }}>
        <label><input type="checkbox" checked={!s.confirmation_off} onChange={(e) => set({ confirmation_off: !e.target.checked })} /> Booking confirmation</label>
        <label><input type="checkbox" checked={!s.chauffeur_off} onChange={(e) => set({ chauffeur_off: !e.target.checked })} /> Chauffeur details</label>
        <label><input type="checkbox" checked={!s.on_the_way_off} onChange={(e) => set({ on_the_way_off: !e.target.checked })} /> Chauffeur on the way (with live map)</label>
        <label><input type="checkbox" checked={!s.arrived_off} onChange={(e) => set({ arrived_off: !e.target.checked })} /> Chauffeur arrived</label>
        <label><input type="checkbox" checked={!s.changed_off} onChange={(e) => set({ changed_off: !e.target.checked })} /> Booking updated</label>
        <label><input type="checkbox" checked={!s.cancellation_off} onChange={(e) => set({ cancellation_off: !e.target.checked })} /> Cancellation</label>
      </div>
      </fieldset>
      <fieldset className="form-section">
      <legend>Tracking link by text message</legend>
      <p className="muted">With the confirmation, chauffeur details and chauffeur-on-the-way e-mails, also send the guest a short
        message with the same tracking link, to the guest's phone number on the booking.</p>
      <div className="row" style={{ gap: 16, flexWrap: "wrap" }}>
        <label><input type="checkbox" checked={!!s.track_whatsapp} onChange={(e) => set({ track_whatsapp: e.target.checked })} /> By WhatsApp</label>
        <label><input type="checkbox" checked={!!s.track_sms} onChange={(e) => set({ track_sms: e.target.checked })} /> By SMS</label>
      </div>
      </fieldset>
      <fieldset className="form-section">
        <legend>Sending</legend>
        <div className="form-grid">
          <div className="field">
            <label htmlFor="ge-hours">Chauffeur details sent (hours before pickup)</label>
            <input id="ge-hours" type="number" inputMode="numeric" min={1} max={168}
              value={s.chauffeur_hours_before || 24} onChange={(e) => set({ chauffeur_hours_before: Number(e.target.value) })} />
            <small className="hint">From 1 to 168 hours.</small>
          </div>
          <div className="field">
            <label htmlFor="ge-lang">Language when the guest's is unknown</label>
            <select id="ge-lang" value={s.default_lang || "en"} onChange={(e) => set({ default_lang: e.target.value })}>
              <option value="en">English</option><option value="pt">Português</option>
            </select>
          </div>
          <div className="field">
            <label htmlFor="ge-copy">Copy every e-mail to</label>
            <input id="ge-copy" type="email" autoComplete="email" placeholder="info@yourcompany.com" value={s.copy_to ?? ""} onChange={(e) => set({ copy_to: e.target.value.trim() })} />
          </div>
          <div className="field">
            <label htmlFor="ge-reply">Guests reply to</label>
            <input id="ge-reply" type="email" autoComplete="email" placeholder="info@yourcompany.com" value={s.reply_to ?? ""} onChange={(e) => set({ reply_to: e.target.value.trim() })} />
          </div>
          <div className="field">
            <label htmlFor="ge-phone">Phone for urgent matters</label>
            <input id="ge-phone" type="tel" autoComplete="tel" placeholder="+351 9…" value={s.contact_phone ?? ""} onChange={(e) => set({ contact_phone: e.target.value })} />
          </div>
        </div>
      </fieldset>
      <fieldset className="form-section">
        <legend>Your logo (top of every e-mail)</legend>
        <ImageUpload label="Logo" url={s.logo_url} onChange={(u) => { setUpErr(""); set({ logo_url: u }); }} onError={setUpErr} />
        <small className="hint">PNG or JPEG, up to 2 MB. A logo that reads well on a dark background looks best. Save to use it.</small>
        {upErr && <small className="field-error" role="alert">{upErr}</small>}
      </fieldset>
      <fieldset className="form-section">
        <legend>Terms &amp; conditions (confirmation and cancellation e-mails)</legend>
        <div className="form-grid">
          <div className="field">
            <label htmlFor="ge-terms-en">English</label>
            <textarea id="ge-terms-en" rows={8} value={s.terms?.en ?? ""} onChange={(e) => text("terms", "en", e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="ge-terms-pt">Português</label>
            <textarea id="ge-terms-pt" rows={8} value={s.terms?.pt ?? ""} onChange={(e) => text("terms", "pt", e.target.value)} />
          </div>
        </div>
        <small className="hint">Leave a blank line between paragraphs.</small>
      </fieldset>
      <fieldset className="form-section">
        <legend>Ground rules (chauffeur e-mail)</legend>
        <div className="form-grid">
          <div className="field">
            <label htmlFor="ge-rules-en">English</label>
            <textarea id="ge-rules-en" rows={5} value={s.ground_rules?.en ?? ""} onChange={(e) => text("ground_rules", "en", e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="ge-rules-pt">Português</label>
            <textarea id="ge-rules-pt" rows={5} value={s.ground_rules?.pt ?? ""} onChange={(e) => text("ground_rules", "pt", e.target.value)} />
          </div>
        </div>
      </fieldset>
      <fieldset className="form-section">
        <legend>Your own message (optional, shown under the greeting)</legend>
        <div className="form-grid">
          {([["confirmation", "Booking confirmation"], ["chauffeur", "Chauffeur details"], ["cancellation", "Cancellation"]] as const).flatMap(([k, label]) => [
            <div className="field" key={`${k}.en`}>
              <label htmlFor={`ge-msg-${k}-en`}>{label} — English</label>
              <textarea id={`ge-msg-${k}-en`} rows={2} value={s.messages?.[`${k}.en`] ?? ""}
                onChange={(e) => set({ messages: { ...(s.messages ?? {}), [`${k}.en`]: e.target.value } })} />
            </div>,
            <div className="field" key={`${k}.pt`}>
              <label htmlFor={`ge-msg-${k}-pt`}>{label} — Português</label>
              <textarea id={`ge-msg-${k}-pt`} rows={2} value={s.messages?.[`${k}.pt`] ?? ""}
                onChange={(e) => set({ messages: { ...(s.messages ?? {}), [`${k}.pt`]: e.target.value } })} />
            </div>,
          ])}
        </div>
      </fieldset>
      <p className="muted">Confirmation and updated-booking e-mails carry the reservation as a PDF and a calendar entry for the pick-up;
        the cancellation carries a calendar update that removes it.</p>
      <SaveButton onSave={async () => {
        const messages = Object.fromEntries(Object.entries(s.messages ?? {}).filter(([, v]) => v.trim() !== ""));
        setS(await api.put<NoticeSettings>("/v1/notice-settings", { ...s, messages })); return "saved";
      }} />
    </div>
  );
}

// Price-change log (DDPortugal FIN-09): who changed which price, from what to what, and why.
type PriceChange = { actor: string; action: string; resource: string; resource_id: string; at: string;
  detail?: { reason?: string; before?: unknown; after?: unknown } };
const CHANGE_WORDS: Record<string, string> = { "price.catalog_price": "Service price", "price.rate_card": "Partner rate card",
  "price.rate_card_removed": "Partner rate card removed", "price.pricing_rules": "Pricing rules", "price.refund": "Refund" };

function PriceChangeLog() {
  const [rows, setRows] = useState<PriceChange[]>([]);
  useEffect(() => { void api.get<PriceChange[]>("/v1/price-changes").then(setRows).catch(() => setRows([])); }, []);
  const short = (v: unknown) => (v === undefined || v === null ? "—" : JSON.stringify(v).slice(0, 120));
  return (
    <div className="card">
      <h2>Price-change log</h2>
      {rows.length === 0 ? <p className="muted">No price changes yet.</p> : (
        <PagedTable>
          <thead><tr><th>When</th><th>Who</th><th>What</th><th>Before</th><th>After</th><th>Reason</th></tr></thead>
          <tbody>
            {newestFirst(rows, "at").map((r, i) => (
              <tr key={i}>
                <td>{fmtDateTime(r.at)}</td>
                <td>{r.actor}</td>
                <td>{CHANGE_WORDS[r.action] ?? r.action}</td>
                <td><code>{short(r.detail?.before)}</code></td>
                <td><code>{short(r.detail?.after)}</code></td>
                <td>{r.detail?.reason || <span className="muted">none given</span>}</td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      )}
    </div>
  );
}

// Cancellation and no-show fees (DDPortugal BKG-08, 2026-12-21). Nothing is charged until a policy is set.
type Charge = { booking_id: string; kind: string; fee_minor: number; booking_minor: number; currency: string;
  hours_to_pickup: number; billed_to: string; created_at: string };
const KIND_WORDS: Record<string, string> = { late_cancellation: "Late cancellation", free_cancellation: "Free cancellation", no_show: "No-show" };
const BILLED_WORDS: Record<string, string> = { partner_statement: "On the partner's statement", card: "Keep from card payment; refund the rest", none: "Nothing to charge" };

// DDPortugal §6: whether partner commission is a share of the booking total with VAT or without it.
function CommissionBaseCard({ tenant }: { tenant: Tenant }) {
  const [base, setBase] = useState(tenant.pricing_rules?.commission_base === "net" ? "net" : "gross");
  return (
    <div className="card">
      <h2>Partner commission</h2>
      <p className="muted">Commission for hotels, agencies and transport partners is their rate times the booking total.
        Choose whether that total includes VAT. It applies to bookings confirmed after you save.</p>
      <fieldset className="form-section">
        <legend>Commission is worked out</legend>
        <label style={{ display: "block" }}><input type="radio" name="commission-base" checked={base === "gross"} onChange={() => setBase("gross")} /> On the total with VAT (gross)</label>
        <label style={{ display: "block" }}><input type="radio" name="commission-base" checked={base === "net"} onChange={() => setBase("net")} /> On the total without VAT (net)</label>
      </fieldset>
      <SaveButton onSave={async () => {
        const reason = askChangeReason("the commission base");
        if (reason === null) return "not saved";
        await api.put("/v1/tenant", { pricing_rules: { ...tenant.pricing_rules, commission_base: base } }, reason || undefined);
        return "saved";
      }} />
    </div>
  );
}

function CancellationCard({ tenant }: { tenant: Tenant }) {
  const p = tenant.pricing_rules?.cancellation;
  const [on, setOn] = useState(!!p);
  const [freeHours, setFreeHours] = useState(String(p?.free_hours ?? 24));
  const [latePct, setLatePct] = useState(String(p?.late_fee_pct ?? 50));
  const [noShowPct, setNoShowPct] = useState(String(p?.no_show_fee_pct ?? 100));
  // Fee steps (DDPortugal: free before 48 h, 50% from 48 h to 24 h, 100% under 24 h). When set they replace the single late fee.
  const [tiers, setTiers] = useState<{ within_hours: string; fee_pct: string }[]>(
    (p?.tiers ?? []).map((t) => ({ within_hours: String(t.within_hours), fee_pct: String(t.fee_pct) })));
  const [charges, setCharges] = useState<Charge[]>([]);
  const [needReason, setNeedReason] = useState(tenant.pricing_rules?.require_change_reason ?? false);
  useEffect(() => { void api.get<Charge[]>("/v1/cancellations").then(setCharges).catch(() => setCharges([])); }, []);
  const money = (m: number, c: string) => `${c} ${(m / 100).toFixed(2)}`;
  return (
    <div className="card">
      <h2>Cancellation and no-show fees</h2>
      <p className="muted">
        A confirmed booking cancelled before the free window ends costs nothing. Cancelled later, it costs the late
        fee; a passenger who does not show costs the no-show fee. Fees are a share of the booking total. Hotel and
        agency bookings on the partner's statement are changed to the fee; for card payments the fee is shown so
        you can refund the rest.
      </p>
      <label className="row" style={{ alignItems: "center", gap: 6 }}><input type="checkbox" checked={on} onChange={(e) => setOn(e.target.checked)} /> Charge cancellation fees</label>
      {on && (
        <div className="form-grid">
          <div className="field">
            <label htmlFor="cx-free">Free until (hours before pickup)</label>
            <input id="cx-free" type="number" inputMode="numeric" min={0} max={720} value={freeHours} onChange={(e) => setFreeHours(e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="cx-late">Late fee (%)</label>
            <input id="cx-late" type="number" inputMode="numeric" min={0} max={100} value={latePct} onChange={(e) => setLatePct(e.target.value)} />
            <small className="hint">Share of the booking total.</small>
          </div>
          <div className="field">
            <label htmlFor="cx-noshow">No-show fee (%)</label>
            <input id="cx-noshow" type="number" inputMode="numeric" min={0} max={100} value={noShowPct} onChange={(e) => setNoShowPct(e.target.value)} />
          </div>
        </div>
      )}
      {on && (
        <fieldset className="form-section">
          <legend>Fee steps (optional)</legend>
          <p className="muted">For several steps, e.g. 50% under 48 hours and 100% under 24 hours. When there are steps, they are used
            instead of the single late fee above; earlier than every step is free.</p>
          {tiers.map((t, i) => (
            <div className="row" key={i} style={{ alignItems: "center", gap: 6 }}>
              <span>Cancelled less than</span>
              <input aria-label="Hours before pickup" type="number" min={1} max={2160} style={{ width: 90 }} value={t.within_hours}
                onChange={(e) => setTiers(tiers.map((x, j) => (j === i ? { ...x, within_hours: e.target.value } : x)))} />
              <span>hours before pickup costs</span>
              <input aria-label="Fee percent" type="number" min={0} max={100} style={{ width: 80 }} value={t.fee_pct}
                onChange={(e) => setTiers(tiers.map((x, j) => (j === i ? { ...x, fee_pct: e.target.value } : x)))} />
              <span>%</span>
              <button className="secondary small" onClick={() => setTiers(tiers.filter((_, j) => j !== i))}>Remove</button>
            </div>
          ))}
          <button type="button" className="secondary small" onClick={() => setTiers([...tiers, { within_hours: "24", fee_pct: "100" }])}>Add a step</button>
        </fieldset>
      )}
      <label className="row" style={{ alignItems: "center", gap: 6 }}><input type="checkbox" checked={needReason} onChange={(e) => setNeedReason(e.target.checked)} /> Staff must give a reason for every price change and refund</label>
      <SaveButton onSave={async () => {
        const reason = askChangeReason("the pricing rules");
        if (reason === null) return "not saved";
        await api.put("/v1/tenant", {
          pricing_rules: { ...tenant.pricing_rules, require_change_reason: needReason, cancellation: on ? {
            free_hours: Number(freeHours || 0), late_fee_pct: Number(latePct || 0), no_show_fee_pct: Number(noShowPct || 0),
            tiers: tiers.filter((t) => t.within_hours).map((t) => ({ within_hours: Number(t.within_hours), fee_pct: Number(t.fee_pct || 0) })),
          } : undefined },
        }, reason || undefined);
        return "saved";
      }} />
      <h3>Recent charges <ExportCSV list="cancellations" label="CSV" /></h3>
      {charges.length === 0 ? <p className="muted">None yet.</p> : (
        <PagedTable>
          <thead><tr><th>When</th><th>Booking</th><th>Type</th><th>Hours to pickup</th><th>Booking total</th><th>Fee</th><th>Billed</th></tr></thead>
          <tbody>
            {newestFirst(charges, "created_at").map((c) => (
              <tr key={c.booking_id}>
                <td>{fmtDateTime(c.created_at)}</td>
                <td>{c.booking_id.slice(0, 8)}</td>
                <td>{KIND_WORDS[c.kind] ?? c.kind}</td>
                <td>{c.hours_to_pickup}</td>
                <td>{money(c.booking_minor, c.currency)}</td>
                <td>{money(c.fee_minor, c.currency)}</td>
                <td>{BILLED_WORDS[c.billed_to] ?? c.billed_to}</td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      )}
    </div>
  );
}

export default function Settings() {
  const { tenant, error } = useTenant();
  const [alertPhones, setAlertPhones] = useState("");
  const bizCur = useBusinessCurrency();
  const [turnaround, setTurnaround] = useState(30);
  const [duration, setDuration] = useState(120);
  const [trackHours, setTrackHours] = useState(48);
  const [ackMins, setAckMins] = useState(30);
  const [dupMins, setDupMins] = useState(120);
  const [dupOff, setDupOff] = useState(false);
  const [taxEngine, setTaxEngine] = useState("");
  const [taxCountry, setTaxCountry] = useState("");
  const [vatBP, setVatBP] = useState(0);
  const [taxInclusive, setTaxInclusive] = useState(false);
  const [disableStripe, setDisableStripe] = useState(false);
  const [disablePaystack, setDisablePaystack] = useState(false);
  const [rewardsDisabled, setRewardsDisabled] = useState(false);
  const [referrerPct, setReferrerPct] = useState(5);
  const [refereePct, setRefereePct] = useState(0);
  const [maxReward, setMaxReward] = useState(0);
  const [expiryDays, setExpiryDays] = useState(0);
  const [mktCap, setMktCap] = useState(0);
  const [quoteSLA, setQuoteSLA] = useState(3600);
  const [lcDisabled, setLcDisabled] = useState(false);
  const [lcPostTrip, setLcPostTrip] = useState(24);
  const [lcWinBack, setLcWinBack] = useState(90);
  const [lcLeadNudge, setLcLeadNudge] = useState(7);
  // Phase 46: data retention & minimization
  const [retDisabled, setRetDisabled] = useState(false);
  const [retGeoDays, setRetGeoDays] = useState(90);
  const [retMsgDays, setRetMsgDays] = useState(730);
  const [retAttrDays, setRetAttrDays] = useState(730);
  // Phase 27: referral boost window
  const [boostUntil, setBoostUntil] = useState("");
  const [boostMult, setBoostMult] = useState(1);
  // Phase 26: acquisition monetization
  const [acqDisabled, setAcqDisabled] = useState(false);
  const [acqFeePct, setAcqFeePct] = useState(10);
  const [acqChannels, setAcqChannels] = useState("seo, referral, outreach, ads, partner");
  const [acqGoal, setAcqGoal] = useState(100);
  const [acqDays, setAcqDays] = useState(90);
  const [acqLiveFrom, setAcqLiveFrom] = useState("");
  const [acqIntroduced, setAcqIntroduced] = useState<string[]>([]);
  const [acqPartners, setAcqPartners] = useState<{ id: string; name: string }[]>([]);
  // Phase 28: public site & SEO
  const [siteDomains, setSiteDomains] = useState("");
  const [siteVerify, setSiteVerify] = useState("");
  const [siteLocale, setSiteLocale] = useState("");
  const [siteLocales, setSiteLocales] = useState("");
  const [siteSocial, setSiteSocial] = useState("");
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    if (!tenant || loaded) return;
    setAlertPhones((tenant.operator_config?.alert_phones ?? []).join(", "));
    setTurnaround(tenant.dispatch_config?.turnaround_minutes ?? 30);
    setTrackHours(tenant.dispatch_config?.tracking_link_hours || 48);
    setAckMins(tenant.dispatch_config?.ack_within_minutes || 30);
    setDupMins(tenant.dispatch_config?.duplicate_window_minutes || 120);
    setDupOff(tenant.dispatch_config?.duplicate_check_off ?? false);
    setDuration(tenant.dispatch_config?.default_duration_minutes ?? 120);
    setTaxEngine(tenant.tax_config?.engine ?? "");
    setTaxCountry(tenant.tax_config?.country ?? "");
    setVatBP(tenant.tax_config?.vat_rate_bp ?? 0);
    setTaxInclusive(tenant.tax_config?.prices_include_tax ?? false);
    setDisableStripe(tenant.payment_config?.disable_stripe ?? false);
    setDisablePaystack(tenant.payment_config?.disable_paystack ?? false);
    setRewardsDisabled(tenant.reward_program?.disabled ?? false);
    setReferrerPct((tenant.reward_program?.referrer_pct ?? 0.05) * 100);
    setRefereePct((tenant.reward_program?.referee_pct ?? 0) * 100);
    setMaxReward(tenant.reward_program?.max_reward_minor ?? 0);
    setExpiryDays(tenant.reward_program?.expiry_days ?? 0);
    setMktCap(tenant.outreach_config?.marketing_cap_7d ?? 0);
    setQuoteSLA(tenant.sla_config?.quote_sla_seconds ?? 3600);
    setLcDisabled(tenant.lifecycle_config?.disabled ?? false);
    setLcPostTrip(tenant.lifecycle_config?.post_trip_hours ?? 24);
    setLcWinBack(tenant.lifecycle_config?.win_back_days ?? 90);
    setLcLeadNudge(tenant.lifecycle_config?.lead_nudge_days ?? 7);
    setRetDisabled(tenant.retention_config?.disabled ?? false);
    setRetGeoDays(tenant.retention_config?.geo_stamps_days ?? 90);
    setRetMsgDays(tenant.retention_config?.message_bodies_days ?? 730);
    setRetAttrDays(tenant.retention_config?.attribution_days ?? 730);
    setBoostUntil(tenant.reward_program?.boost_until ?? "");
    setBoostMult(tenant.reward_program?.boost_multiplier ?? 1);
    setAcqDisabled(tenant.acquisition_config?.disabled ?? false);
    setAcqFeePct((tenant.acquisition_config?.fee_pct ?? 0.10) * 100);
    setAcqChannels((tenant.acquisition_config?.channels ??
      ["seo", "referral", "outreach", "ads", "partner"]).join(", "));
    setAcqGoal(tenant.acquisition_config?.goal_clients ?? 100);
    setAcqDays(tenant.acquisition_config?.goal_days ?? 90);
    setAcqLiveFrom((tenant.acquisition_config?.live_from ?? "").slice(0, 10));
    setAcqIntroduced(tenant.acquisition_config?.introduced_partner_ids ?? []);
    api.get<{ id: string; name: string }[]>("/v1/partners").then((l) => setAcqPartners(Array.isArray(l) ? l : [])).catch(() => setAcqPartners([]));
    setSiteDomains((tenant.site_config?.custom_domains ?? []).join("\n"));
    setSiteVerify(tenant.site_config?.google_verification ?? "");
    setSiteLocale(tenant.site_config?.locale ?? "");
    setSiteLocales((tenant.site_config?.locales ?? []).join(", "));
    setSiteSocial((tenant.site_config?.social_links ?? []).join("\n"));
    setLoaded(true);
  }, [tenant, loaded]);

  if (!getTenantId()) return <p className="muted">Set a tenant on the Admin page first.</p>;
  if (error) return <p className="muted">{error}</p>;
  if (!tenant) return <p className="muted">loading…</p>;

  return (
    <div>
      <h1>Settings — {tenant.name}</h1>

      <Tabs tabs={[
        { id: "business", label: "Business", content: (<>
            <BusinessBasics tenant={tenant} />
            <div className="card">
              <h2>Tax</h2>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="set-1">How tax is worked out</label>
                  <select id="set-1" value={taxEngine} onChange={(e) => setTaxEngine(e.target.value)}>
                  <option value="">No tax (business clients or exempt)</option>
                  <option value="flat">One VAT rate</option>
                  <option value="stripe-tax">Worked out automatically by the payment provider</option>
                </select>
                </div>
                <div className="field">
                  <label htmlFor="set-2">Country the business is registered in (2 letters)</label>
                  <input id="set-2" value={taxCountry} maxLength={2} placeholder="PT"
                  onChange={(e) => setTaxCountry(e.target.value.toUpperCase())} />
                </div>
                <div className="field">
                  <label htmlFor="set-3">Tax rate (%)</label>
                  <input id="set-3" type="number" min={0} max={100} step={0.01} value={vatBP / 100}
                    onChange={(e) => setVatBP(Math.round(Number(e.target.value) * 100))} />
                </div>
              </div>
              <label>
                <input type="checkbox" checked={taxInclusive}
                  onChange={(e) => setTaxInclusive(e.target.checked)} /> Prices shown to guests include tax
              </label>
              <SaveButton onSave={() => save({
                tax_config: { engine: taxEngine, country: taxCountry, vat_rate_bp: vatBP,
                  prices_include_tax: taxInclusive },
              })} />
            </div>

            <div className="card">
              <h2>Card payments</h2>
              <label>
                <input type="checkbox" checked={disableStripe}
                  onChange={(e) => setDisableStripe(e.target.checked)} /> Turn off international card payments
              </label>
              <label>
                <input type="checkbox" checked={disablePaystack}
                  onChange={(e) => setDisablePaystack(e.target.checked)} /> Turn off Nigerian card payments
              </label>
              <SaveButton onSave={() => save({
                payment_config: { disable_stripe: disableStripe, disable_paystack: disablePaystack },
              })} />
            </div>

        </>) },
        { id: "prices", label: "Prices and commission", content: (<>
            <CommissionBaseCard tenant={tenant} />
            <CancellationCard tenant={tenant} />
            <PriceChangeLog />
        </>) },
        { id: "emails", label: "Guest e-mails", content: (<>
            <GuestEmailSettings />
            <div className="card">
              <h2>Outreach &amp; SLA</h2>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="set-4">Marketing sends per client per 7 days (0 = platform default of 3)</label>
                  <input id="set-4" type="number" value={mktCap} onChange={(e) => setMktCap(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-5">Quote SLA (seconds)</label>
                  <input id="set-5" type="number" value={quoteSLA} onChange={(e) => setQuoteSLA(Number(e.target.value))} />
                </div>
              </div>
              <SaveButton label="Save send limit" onSave={() => save({ outreach_config: { marketing_cap_7d: mktCap } })} />
              <SaveButton label="Save quote SLA" onSave={() => save({ sla_config: { quote_sla_seconds: quoteSLA } })} />
            </div>
        </>) },
        { id: "operations", label: "Operations", content: (<>
            <div className="card">
              <h2>Operator roster</h2>
              <p className="muted">
                WhatsApp numbers that receive SLA-failure alerts. Empty = platform-global
                operator number. Comma-separated.
              </p>
              <div className="field">
                <label htmlFor="set-alert-phones">Alert numbers</label>
                <input id="set-alert-phones" type="text" inputMode="tel" value={alertPhones}
                  onChange={(e) => setAlertPhones(e.target.value)}
                  placeholder={`${phoneExample(bizCur)}, ${phoneExample(bizCur)}`} />
                <small className="hint">Separate numbers with commas.</small>
              </div>
              <SaveButton onSave={() => save({
                operator_config: {
                  alert_phones: alertPhones.split(",").map((p) => p.trim()).filter(Boolean),
                },
              })} />
            </div>

            <div className="card">
              <h2>Dispatch scheduling</h2>
              <p className="muted">
                Turnaround buffer pads each trip's end (cleaning/repositioning); default
                duration sizes windows when the booking carries no hours.
              </p>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="set-6">Turnaround buffer (minutes)</label>
                  <input id="set-6" type="number" value={turnaround}
                  onChange={(e) => setTurnaround(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-7">Default service duration (minutes)</label>
                  <input id="set-7" type="number" value={duration}
                  onChange={(e) => setDuration(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-8">Guest tracking link stays open after the trip (hours)</label>
                  <input id="set-8" type="number" min={1} max={2160} value={trackHours}
                  onChange={(e) => setTrackHours(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-9">Own chauffeurs should confirm a job within (minutes)</label>
                  <input id="set-9" type="number" min={1} max={1440} value={ackMins}
                  onChange={(e) => setAckMins(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-10">Warn about a possible double booking when one guest's pick-ups are within (minutes)</label>
                  <input id="set-10" type="number" min={1} max={10080} value={dupMins}
                  onChange={(e) => setDupMins(Number(e.target.value))} />
                </div>
              </div>
              <label><input type="checkbox" checked={dupOff} onChange={(e) => setDupOff(e.target.checked)} /> No double-booking warnings</label>
              <SaveButton onSave={() => save({
                dispatch_config: { turnaround_minutes: turnaround, default_duration_minutes: duration, tracking_link_hours: trackHours, ack_within_minutes: ackMins,
                  duplicate_window_minutes: dupMins, duplicate_check_off: dupOff },
              })} />
            </div>

            <ConnectedServicesCard />
        </>) },
        { id: "growth", label: "Growth", content: (<>
            <CaptureKPICard />
            <div className="card">
              <h2>Client lifecycle (always-on engagement)</h2>
              <p className="muted">
                The lifecycle sweeper runs hourly. Post-trip follow-ups go out as
                service messages (no marketing consent needed); win-backs are
                marketing — clients who never opted in are held, never contacted.
              </p>
              <label>
                <input type="checkbox" checked={lcDisabled}
                  onChange={(e) => setLcDisabled(e.target.checked)} /> Disable lifecycle follow-ups
              </label>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="set-11">Post-trip follow-up delay (hours)</label>
                  <input id="set-11" type="number" value={lcPostTrip}
                  onChange={(e) => setLcPostTrip(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-12">Win-back after days without a booking</label>
                  <input id="set-12" type="number" value={lcWinBack}
                  onChange={(e) => setLcWinBack(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-13">Nudge dormant leads after days without a first booking</label>
                  <input id="set-13" type="number" value={lcLeadNudge}
                  onChange={(e) => setLcLeadNudge(Number(e.target.value))} />
                </div>
              </div>
              <SaveButton onSave={() => save({
                lifecycle_config: { disabled: lcDisabled, post_trip_hours: lcPostTrip, win_back_days: lcWinBack, lead_nudge_days: lcLeadNudge },
              })} />{" "}
              <RunFollowUps />
            </div>

            <div className="card">
              <h2>Acquisition (pay-for-performance)</h2>
              <p className="muted">
                When the platform sources a client's first booking through one of the
                channels below (first-touch attribution), the fee applies to the
                captured amount. Refunds claw it back. The cohort goal paces the
                tenant on the Growth board and via weekly operator alerts.
              </p>
              <label>
                <input type="checkbox" checked={acqDisabled}
                  onChange={(e) => setAcqDisabled(e.target.checked)} /> Disable acquisition fee &amp; pacing
              </label>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="set-14">Acquisition fee (% of captured amount)</label>
                  <input id="set-14" type="number" step="0.1" value={acqFeePct}
                  onChange={(e) => setAcqFeePct(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-15">Attributed channels (comma-separated)</label>
                  <input id="set-15" value={acqChannels} onChange={(e) => setAcqChannels(e.target.value)} />
                </div>
                <div className="field">
                  <label htmlFor="set-16">Cohort goal (new clients)</label>
                  <input id="set-16" type="number" value={acqGoal} onChange={(e) => setAcqGoal(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-17">Cohort window (days)</label>
                  <input id="set-17" type="number" value={acqDays} onChange={(e) => setAcqDays(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-18">Charge only for clients who first came on or after</label>
                  <input id="set-18" type="date" value={acqLiveFrom} onChange={(e) => setAcqLiveFrom(e.target.value)} />
                </div>
              </div>
              <p className="muted">Clients you already had, and clients you imported, are never charged. Bookings from partners are charged only for partners the platform introduced:</p>
              {acqPartners.length === 0 && <p className="muted">No partners yet.</p>}
              {acqPartners.map((pt) => (
                <label key={pt.id} className="desk-check">
                  <input type="checkbox" checked={acqIntroduced.includes(pt.id)}
                    onChange={(e) => setAcqIntroduced(e.target.checked ? [...acqIntroduced, pt.id] : acqIntroduced.filter((x) => x !== pt.id))} /> {pt.name}
                </label>
              ))}
              <SaveButton onSave={() => save({
                acquisition_config: {
                  disabled: acqDisabled, fee_pct: acqFeePct / 100,
                  channels: acqChannels.split(",").map((c) => c.trim()).filter(Boolean),
                  goal_clients: acqGoal, goal_days: acqDays,
                  cohort_started_at: tenant?.acquisition_config?.cohort_started_at,
                  live_from: acqLiveFrom || undefined, introduced_partner_ids: acqIntroduced,
                },
              })} />
            </div>

            <div className="card">
              <h2>Reward program</h2>
              <label>
                <input type="checkbox" checked={rewardsDisabled}
                  onChange={(e) => setRewardsDisabled(e.target.checked)} /> Program disabled (kill-switch)
              </label>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="set-19">Referrer reward (% of referee's first booking)</label>
                  <input id="set-19" type="number" step="0.5" value={referrerPct}
                  onChange={(e) => setReferrerPct(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-20">Referee welcome credit (%)</label>
                  <input id="set-20" type="number" step="0.5" value={refereePct}
                  onChange={(e) => setRefereePct(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-21">Most reward per booking (in cents, 0 = no limit)</label>
                  <input id="set-21" type="number" value={maxReward}
                  onChange={(e) => setMaxReward(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-22">Credit expiry (days, 0 = never)</label>
                  <input id="set-22" type="number" value={expiryDays}
                  onChange={(e) => setExpiryDays(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-23">Referral boost until (RFC3339, empty = no boost window)</label>
                  <input id="set-23" placeholder="2026-12-31T23:59:59Z" value={boostUntil}
                  onChange={(e) => setBoostUntil(e.target.value)} />
                </div>
                <div className="field">
                  <label htmlFor="set-24">Boost multiplier (e.g. 2 = double rewards during the window)</label>
                  <input id="set-24" type="number" step="0.5" value={boostMult}
                  onChange={(e) => setBoostMult(Number(e.target.value))} />
                </div>
              </div>
              <SaveButton onSave={() => save({
                reward_program: { disabled: rewardsDisabled, referrer_pct: referrerPct / 100,
                  referee_pct: refereePct / 100, max_reward_minor: maxReward, expiry_days: expiryDays,
                  boost_until: boostUntil || undefined, boost_multiplier: boostMult },
              })} />
            </div>

            <div className="card">
              <h2>Public site &amp; SEO</h2>
              <p className="muted">
                Your public booking site is live at /site/&#123;slug&#125; out of the box.
                Add a custom domain (CNAME the domain to the platform host, then list it
                here) and every page, sitemap and social card is served on your own
                domain — search authority compounds on your brand, not ours.
              </p>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="set-25">Custom domains (one per line)</label>
                  <textarea id="set-25" rows={2} style={{ width: "100%" }} value={siteDomains}
                  onChange={(e) => setSiteDomains(e.target.value)}
                  placeholder={"concierge.yourbrand.com"} />
                </div>
                <div className="field">
                  <label htmlFor="set-26">Google Search Console verification token</label>
                  <input id="set-26" style={{ width: "100%" }} value={siteVerify}
                  onChange={(e) => setSiteVerify(e.target.value)}
                  placeholder="from Search Console → Settings → Ownership verification (HTML tag)" />
                </div>
                <div className="field">
                  <label htmlFor="set-27">Site locale (BCP-47, e.g. en-GB)</label>
                  <input id="set-27" value={siteLocale} onChange={(e) => setSiteLocale(e.target.value)} placeholder="en" />
                </div>
                <div className="field">
                  <label htmlFor="set-28">Content locales (comma-separated — first is the default, served at the
                  canonical URL; each additional locale gets its own URL tree with hreflang,
                  e.g. pt-PT, en)</label>
                  <input id="set-28" style={{ width: "100%" }} value={siteLocales}
                  onChange={(e) => setSiteLocales(e.target.value)} placeholder="pt-PT, en" />
                </div>
              </div>
              <p className="muted">
                Per-service and per-area translations are set on the catalog/geo resources
                via the API (name_i18n / desc_i18n). Locales without full prose translations
                render localized navigation with English guide text.
              </p>
              <div className="field">
                <label htmlFor="set-29">Social profile URLs (one per line — shown as sameAs to search engines)</label>
                <textarea id="set-29" rows={3} style={{ width: "100%" }} value={siteSocial}
                onChange={(e) => setSiteSocial(e.target.value)}
                placeholder={"https://instagram.com/yourbrand\nhttps://x.com/yourbrand"} />
              </div>
              <SaveButton onSave={() => save({
                site_config: {
                  custom_domains: siteDomains.split("\n").map((d) => d.trim()).filter(Boolean),
                  google_verification: siteVerify.trim(),
                  locale: siteLocale.trim(),
                  locales: siteLocales.split(",").map((l) => l.trim()).filter(Boolean),
                  brand_i18n: tenant?.site_config?.brand_i18n, // preserved — edited via API
                  social_links: siteSocial.split("\n").map((s) => s.trim()).filter(Boolean),
                },
              })} />
            </div>

        </>) },
        { id: "privacy", label: "Privacy and data", content: (<>
            <div className="card">
              <h2>Data retention &amp; minimization</h2>
              <p className="muted">
                Personal data you no longer need is deleted automatically, every hour. Trip location points
                are deleted for good after their time limit: they are the most sensitive data we hold. The text of
                messages in closed conversations is removed, leaving a note that a message was there (so threads and
                counts stay correct). Marketing tracking records are deleted after their time limit. Money records,
                consent records and the activity log are kept, because accounting rules require it. For each kind:
                0 = the standard period, a negative number = never delete.
              </p>
              <label>
                <input type="checkbox" checked={retDisabled}
                  onChange={(e) => setRetDisabled(e.target.checked)} /> Turn off automatic deletion for this business
              </label>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="set-30">Keep trip location points (days, standard 90)</label>
                  <input id="set-30" type="number" value={retGeoDays}
                  onChange={(e) => setRetGeoDays(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-31">Keep message text in closed conversations (days, standard 730)</label>
                  <input id="set-31" type="number" value={retMsgDays}
                  onChange={(e) => setRetMsgDays(Number(e.target.value))} />
                </div>
                <div className="field">
                  <label htmlFor="set-32">Keep marketing tracking records (days, standard 730)</label>
                  <input id="set-32" type="number" value={retAttrDays}
                  onChange={(e) => setRetAttrDays(Number(e.target.value))} />
                </div>
              </div>
              <SaveButton onSave={() => save({
                retention_config: { disabled: retDisabled, geo_stamps_days: retGeoDays,
                  message_bodies_days: retMsgDays, attribution_days: retAttrDays },
              })} />{" "}
              <RunRetention />
            </div>
            <PrivacyNoticeCard />

            <StorageCard />

            <div className="card">
              <h2>Download all your business data</h2>
              <p className="muted">One zip file with a spreadsheet (CSV) for each list — clients, bookings, trips, fleet, chauffeurs,
                partners, statements, payouts, reviews and more — and your settings. Secrets such as API keys are left out.
                Only the business owner can download it.</p>
              <ExportCSV list="all" label="Download everything (zip)" />
            </div>

        </>) },
      ]} />
    </div>
  );
}
