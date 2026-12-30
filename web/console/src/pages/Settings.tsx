import { useEffect, useState } from "react";
import { api, askChangeReason, getTenantId } from "../api";
import type { Tenant } from "../types";
import { fmtDateTime, setBusinessZone } from "../time";
import ExportCSV from "../components/ExportCSV";
import ImageUpload from "../components/ImageUpload";
import { CaptureKPICard, ConnectedServicesCard, PrivacyNoticeCard } from "../components/Wave5Cards";
import PagedTable from "../components/PagedTable";
import Tabs from "../components/Tabs";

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

function SaveButton({ onSave }: { onSave: () => Promise<string> }) {
  const [msg, setMsg] = useState("");
  return (
    <>
      <button onClick={() => { onSave().then(setMsg).catch((e) => setMsg(String(e))); }}>
        Save
      </button>
      {msg && <span className="muted" style={{ marginLeft: 8 }}>{msg}</span>}
    </>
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
      setMsg(`Backfill: ${r.migrated} media migrated to object storage, ${r.skipped} already there.`);
    } catch (e) {
      setMsg(String(e));
    }
  }
  return (
    <div className="card">
      <h2>Storage engine</h2>
      {eng ? (
        <p className="muted">
          Media storage: <strong>{eng.detail}</strong>
          {eng.legacy
            ? " — legacy inline store. Set CE_BLOB_ADAPTER_URL to move media to Apache OpenDAL object storage (fs/s3/gcs/azblob)."
            : eng.reachable === false
              ? " — adapter configured but unreachable."
              : " — Apache OpenDAL object storage active."}
        </p>
      ) : (
        <p className="muted">Loading…</p>
      )}
      {eng && !eng.legacy && <button onClick={() => void backfill()}>Backfill legacy media to object storage</button>}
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
      <label>Time zone{" "}
        <select aria-label="Time zone" value={zone} onChange={(e) => setZone(e.target.value)}>
          {zones.map((z) => <option key={z} value={z}>{z.replace(/_/g, " ")}</option>)}
        </select>
      </label>
      <h3>Identity checks</h3>
      <p className="muted">A booking at or above a limit needs the client's identity check first. Amounts in {cur || "the business currency"}; 0 uses the platform default.</p>
      <div className="row">
        <label>Standard check from<input aria-label="Standard check from" type="number" min={0} value={std} onChange={(e) => setStd(e.target.value)} /></label>
        <label>Enhanced check from<input aria-label="Enhanced check from" type="number" min={0} value={enh} onChange={(e) => setEnh(e.target.value)} /></label>
        <label><input type="checkbox" checked={kycOff} onChange={(e) => setKycOff(e.target.checked)} /> No identity checks</label>
      </div>
      <p />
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
      <label><input type="checkbox" checked={s.enabled} onChange={(e) => set({ enabled: e.target.checked })} /> Send guest e-mails</label>
      <div className="row" style={{ gap: 16, flexWrap: "wrap" }}>
        <label><input type="checkbox" checked={!s.confirmation_off} onChange={(e) => set({ confirmation_off: !e.target.checked })} /> Booking confirmation</label>
        <label><input type="checkbox" checked={!s.chauffeur_off} onChange={(e) => set({ chauffeur_off: !e.target.checked })} /> Chauffeur details</label>
        <label><input type="checkbox" checked={!s.on_the_way_off} onChange={(e) => set({ on_the_way_off: !e.target.checked })} /> Chauffeur on the way (with live map)</label>
        <label><input type="checkbox" checked={!s.arrived_off} onChange={(e) => set({ arrived_off: !e.target.checked })} /> Chauffeur arrived</label>
        <label><input type="checkbox" checked={!s.changed_off} onChange={(e) => set({ changed_off: !e.target.checked })} /> Booking updated</label>
        <label><input type="checkbox" checked={!s.cancellation_off} onChange={(e) => set({ cancellation_off: !e.target.checked })} /> Cancellation</label>
      </div>
      <h3>Tracking link by text message</h3>
      <p className="muted">With the confirmation, chauffeur details and chauffeur-on-the-way e-mails, also send the guest a short
        message with the same tracking link, to the guest's phone number on the booking.</p>
      <div className="row" style={{ gap: 16, flexWrap: "wrap" }}>
        <label><input type="checkbox" checked={!!s.track_whatsapp} onChange={(e) => set({ track_whatsapp: e.target.checked })} /> By WhatsApp</label>
        <label><input type="checkbox" checked={!!s.track_sms} onChange={(e) => set({ track_sms: e.target.checked })} /> By SMS</label>
      </div>
      <div className="row" style={{ flexWrap: "wrap" }}>
        <label>Chauffeur details sent (hours before pickup)<input type="number" min={1} max={168} aria-label="Chauffeur e-mail hours"
          value={s.chauffeur_hours_before || 24} onChange={(e) => set({ chauffeur_hours_before: Number(e.target.value) })} /></label>
        <label>Copy every e-mail to<input type="email" placeholder="info@yourcompany.com" value={s.copy_to ?? ""} onChange={(e) => set({ copy_to: e.target.value.trim() })} /></label>
        <label>Guests reply to<input type="email" placeholder="info@yourcompany.com" value={s.reply_to ?? ""} onChange={(e) => set({ reply_to: e.target.value.trim() })} /></label>
        <label>Phone for urgent matters<input placeholder="+351 9…" value={s.contact_phone ?? ""} onChange={(e) => set({ contact_phone: e.target.value })} /></label>
        <label>Language when the guest's is unknown
          <select value={s.default_lang || "en"} onChange={(e) => set({ default_lang: e.target.value })}>
            <option value="en">English</option><option value="pt">Português</option>
          </select></label>
      </div>
      <h3>Your logo (top of every e-mail)</h3>
      <p className="muted">PNG or JPEG, up to 2 MB. A logo that reads well on a dark background looks best. Save to use it.</p>
      <ImageUpload label="Logo" url={s.logo_url} onChange={(u) => { setUpErr(""); set({ logo_url: u }); }} onError={setUpErr} />
      {upErr && <p className="error" role="alert">{upErr}</p>}
      <h3>Terms &amp; conditions (confirmation and cancellation e-mails)</h3>
      <p className="muted">Leave a blank line between paragraphs.</p>
      <div className="row" style={{ alignItems: "stretch" }}>
        <label style={{ flex: 1 }}>English<textarea rows={8} value={s.terms?.en ?? ""} onChange={(e) => text("terms", "en", e.target.value)} /></label>
        <label style={{ flex: 1 }}>Português<textarea rows={8} value={s.terms?.pt ?? ""} onChange={(e) => text("terms", "pt", e.target.value)} /></label>
      </div>
      <h3>Ground rules (chauffeur e-mail)</h3>
      <div className="row" style={{ alignItems: "stretch" }}>
        <label style={{ flex: 1 }}>English<textarea rows={5} value={s.ground_rules?.en ?? ""} onChange={(e) => text("ground_rules", "en", e.target.value)} /></label>
        <label style={{ flex: 1 }}>Português<textarea rows={5} value={s.ground_rules?.pt ?? ""} onChange={(e) => text("ground_rules", "pt", e.target.value)} /></label>
      </div>
      <h3>Your own message (optional, shown under the greeting)</h3>
      {([["confirmation", "Booking confirmation"], ["chauffeur", "Chauffeur details"], ["cancellation", "Cancellation"]] as const).map(([k, label]) => (
        <div key={k} className="row" style={{ alignItems: "stretch" }}>
          <label style={{ flex: 1 }}>{label} — English<textarea rows={2} value={s.messages?.[`${k}.en`] ?? ""}
            onChange={(e) => set({ messages: { ...(s.messages ?? {}), [`${k}.en`]: e.target.value } })} /></label>
          <label style={{ flex: 1 }}>{label} — Português<textarea rows={2} value={s.messages?.[`${k}.pt`] ?? ""}
            onChange={(e) => set({ messages: { ...(s.messages ?? {}), [`${k}.pt`]: e.target.value } })} /></label>
        </div>
      ))}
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
            {rows.map((r, i) => (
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
      <label style={{ display: "block" }}><input type="radio" name="commission-base" checked={base === "gross"} onChange={() => setBase("gross")} /> On the total with VAT (gross)</label>
      <label style={{ display: "block" }}><input type="radio" name="commission-base" checked={base === "net"} onChange={() => setBase("net")} /> On the total without VAT (net)</label>
      <p />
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
      <label><input type="checkbox" checked={on} onChange={(e) => setOn(e.target.checked)} /> Charge cancellation fees</label>
      {on && (
        <div className="row">
          <label>Free until (hours before pickup)<input aria-label="Free hours" type="number" min={0} max={720} value={freeHours} onChange={(e) => setFreeHours(e.target.value)} /></label>
          <label>Late fee %<input aria-label="Late fee percent" type="number" min={0} max={100} value={latePct} onChange={(e) => setLatePct(e.target.value)} /></label>
          <label>No-show fee %<input aria-label="No-show fee percent" type="number" min={0} max={100} value={noShowPct} onChange={(e) => setNoShowPct(e.target.value)} /></label>
        </div>
      )}
      {on && (
        <div>
          <h3>Fee steps (optional)</h3>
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
          <button className="secondary small" onClick={() => setTiers([...tiers, { within_hours: "24", fee_pct: "100" }])}>Add a step</button>
        </div>
      )}
      <p />
      <label><input type="checkbox" checked={needReason} onChange={(e) => setNeedReason(e.target.checked)} /> Staff must give a reason for every price change and refund</label>
      <p />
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
            {charges.map((c) => (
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
              <label>Engine</label>
              <select aria-label="Engine" value={taxEngine} onChange={(e) => setTaxEngine(e.target.value)}>
                <option value="">none (B2B/exempt)</option>
                <option value="flat">flat rate (VAT/GST)</option>
                <option value="stripe-tax">Stripe Tax (live)</option>
              </select>
              <label>Registration country (ISO alpha-2)</label>
              <input aria-label="Registration country (ISO alpha-2)" value={taxCountry} maxLength={2} placeholder="NL"
                onChange={(e) => setTaxCountry(e.target.value.toUpperCase())} />
              <label>Rate (basis points — 2100 = 21%)</label>
              <input aria-label="Rate (basis points — 2100 = 21%)" type="number" value={vatBP} onChange={(e) => setVatBP(Number(e.target.value))} />
              <label>
                <input type="checkbox" checked={taxInclusive}
                  onChange={(e) => setTaxInclusive(e.target.checked)} /> Prices include tax (EU B2C)
              </label>
              <p />
              <SaveButton onSave={() => save({
                tax_config: { engine: taxEngine, country: taxCountry, vat_rate_bp: vatBP,
                  prices_include_tax: taxInclusive },
              })} />
            </div>

            <div className="card">
              <h2>Payment rails</h2>
              <label>
                <input type="checkbox" checked={disableStripe}
                  onChange={(e) => setDisableStripe(e.target.checked)} /> Disable Stripe
              </label>
              <label>
                <input type="checkbox" checked={disablePaystack}
                  onChange={(e) => setDisablePaystack(e.target.checked)} /> Disable Paystack
              </label>
              <p />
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
              <label>Marketing sends per client per 7 days (0 = platform default of 3)</label>
              <input aria-label="Marketing sends per client per 7 days (0 = platform default of 3)" type="number" value={mktCap} onChange={(e) => setMktCap(Number(e.target.value))} />
              <label>Quote SLA (seconds)</label>
              <input aria-label="Quote SLA (seconds)" type="number" value={quoteSLA} onChange={(e) => setQuoteSLA(Number(e.target.value))} />
              <p />
              <SaveButton onSave={() => save({ outreach_config: { marketing_cap_7d: mktCap } })} />
              <p />
              <SaveButton onSave={() => save({ sla_config: { quote_sla_seconds: quoteSLA } })} />
            </div>
        </>) },
        { id: "operations", label: "Operations", content: (<>
            <div className="card">
              <h2>Operator roster</h2>
              <p className="muted">
                WhatsApp numbers that receive SLA-failure alerts. Empty = platform-global
                operator number. Comma-separated.
              </p>
              <input style={{ width: "100%" }} value={alertPhones}
                onChange={(e) => setAlertPhones(e.target.value)}
                placeholder="+9715…, +234…" />
              <p />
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
              <label>Turnaround buffer (minutes)</label>
              <input aria-label="Turnaround buffer (minutes)" type="number" value={turnaround}
                onChange={(e) => setTurnaround(Number(e.target.value))} />
              <label>Default service duration (minutes)</label>
              <input aria-label="Default service duration (minutes)" type="number" value={duration}
                onChange={(e) => setDuration(Number(e.target.value))} />
              <label>Guest tracking link stays open after the trip (hours)</label>
              <input type="number" min={1} max={2160} value={trackHours} aria-label="Tracking link hours"
                onChange={(e) => setTrackHours(Number(e.target.value))} />
              <label>Own chauffeurs should confirm a job within (minutes)</label>
              <input type="number" min={1} max={1440} value={ackMins} aria-label="Confirm within minutes"
                onChange={(e) => setAckMins(Number(e.target.value))} />
              <label>Warn about a possible double booking when one guest's pick-ups are within (minutes)</label>
              <input type="number" min={1} max={10080} value={dupMins} aria-label="Double booking window minutes"
                onChange={(e) => setDupMins(Number(e.target.value))} />
              <label><input type="checkbox" checked={dupOff} onChange={(e) => setDupOff(e.target.checked)} /> No double-booking warnings</label>
              <p />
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
              <label>Post-trip follow-up delay (hours)</label>
              <input aria-label="Post-trip follow-up delay (hours)" type="number" value={lcPostTrip}
                onChange={(e) => setLcPostTrip(Number(e.target.value))} />
              <label>Win-back after days without a booking</label>
              <input aria-label="Win-back after days without a booking" type="number" value={lcWinBack}
                onChange={(e) => setLcWinBack(Number(e.target.value))} />
              <label>Nudge dormant leads after days without a first booking</label>
              <input aria-label="Nudge dormant leads after days without a first booking" type="number" value={lcLeadNudge}
                onChange={(e) => setLcLeadNudge(Number(e.target.value))} />
              <p />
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
              <label>Acquisition fee (% of captured amount)</label>
              <input aria-label="Acquisition fee (% of captured amount)" type="number" step="0.1" value={acqFeePct}
                onChange={(e) => setAcqFeePct(Number(e.target.value))} />
              <label>Attributed channels (comma-separated)</label>
              <input aria-label="Attributed channels (comma-separated)" value={acqChannels} onChange={(e) => setAcqChannels(e.target.value)} />
              <label>Cohort goal (new clients)</label>
              <input aria-label="Cohort goal (new clients)" type="number" value={acqGoal} onChange={(e) => setAcqGoal(Number(e.target.value))} />
              <label>Cohort window (days)</label>
              <input aria-label="Cohort window (days)" type="number" value={acqDays} onChange={(e) => setAcqDays(Number(e.target.value))} />
              <label>Charge only for clients who first came on or after</label>
              <input aria-label="Charge only for clients who first came on or after" type="date" value={acqLiveFrom} onChange={(e) => setAcqLiveFrom(e.target.value)} />
              <p className="muted">Clients you already had, and clients you imported, are never charged. Bookings from partners are charged only for partners the platform introduced:</p>
              {acqPartners.length === 0 && <p className="muted">No partners yet.</p>}
              {acqPartners.map((pt) => (
                <label key={pt.id} className="desk-check">
                  <input type="checkbox" checked={acqIntroduced.includes(pt.id)}
                    onChange={(e) => setAcqIntroduced(e.target.checked ? [...acqIntroduced, pt.id] : acqIntroduced.filter((x) => x !== pt.id))} /> {pt.name}
                </label>
              ))}
              <p />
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
              <label>Referrer reward (% of referee's first booking)</label>
              <input aria-label="Referrer reward (% of referee's first booking)" type="number" step="0.5" value={referrerPct}
                onChange={(e) => setReferrerPct(Number(e.target.value))} />
              <label>Referee welcome credit (%)</label>
              <input aria-label="Referee welcome credit (%)" type="number" step="0.5" value={refereePct}
                onChange={(e) => setRefereePct(Number(e.target.value))} />
              <label>Max reward per accrual (minor units, 0 = uncapped)</label>
              <input aria-label="Max reward per accrual (minor units, 0 = uncapped)" type="number" value={maxReward}
                onChange={(e) => setMaxReward(Number(e.target.value))} />
              <label>Credit expiry (days, 0 = never)</label>
              <input aria-label="Credit expiry (days, 0 = never)" type="number" value={expiryDays}
                onChange={(e) => setExpiryDays(Number(e.target.value))} />
              <label>Referral boost until (RFC3339, empty = no boost window)</label>
              <input aria-label="Referral boost until (RFC3339, empty = no boost window)" placeholder="2026-12-31T23:59:59Z" value={boostUntil}
                onChange={(e) => setBoostUntil(e.target.value)} />
              <label>Boost multiplier (e.g. 2 = double rewards during the window)</label>
              <input aria-label="Boost multiplier (e.g. 2 = double rewards during the window)" type="number" step="0.5" value={boostMult}
                onChange={(e) => setBoostMult(Number(e.target.value))} />
              <p />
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
              <label>Custom domains (one per line)</label>
              <textarea aria-label="Custom domains (one per line)" rows={2} style={{ width: "100%" }} value={siteDomains}
                onChange={(e) => setSiteDomains(e.target.value)}
                placeholder={"concierge.yourbrand.com"} />
              <label>Google Search Console verification token</label>
              <input aria-label="Google Search Console verification token" style={{ width: "100%" }} value={siteVerify}
                onChange={(e) => setSiteVerify(e.target.value)}
                placeholder="from Search Console → Settings → Ownership verification (HTML tag)" />
              <label>Site locale (BCP-47, e.g. en-GB)</label>
              <input aria-label="Site locale (BCP-47, e.g. en-GB)" value={siteLocale} onChange={(e) => setSiteLocale(e.target.value)} placeholder="en" />
              <label>Content locales (comma-separated — first is the default, served at the
                canonical URL; each additional locale gets its own URL tree with hreflang,
                e.g. pt-PT, en)</label>
              <input style={{ width: "100%" }} value={siteLocales}
                onChange={(e) => setSiteLocales(e.target.value)} placeholder="pt-PT, en" />
              <p className="muted">
                Per-service and per-area translations are set on the catalog/geo resources
                via the API (name_i18n / desc_i18n). Locales without full prose translations
                render localized navigation with English guide text.
              </p>
              <label>Social profile URLs (one per line — shown as sameAs to search engines)</label>
              <textarea aria-label="Social profile URLs (one per line — shown as sameAs to search engines)" rows={3} style={{ width: "100%" }} value={siteSocial}
                onChange={(e) => setSiteSocial(e.target.value)}
                placeholder={"https://instagram.com/yourbrand\nhttps://x.com/yourbrand"} />
              <p />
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
                Storage limitation (GDPR Art. 5(1)(e)) runs hourly. Geo stamps are
                permanently purged after their window — location breadcrumbs are the
                most sensitive data we hold. Message bodies in CLOSED conversations
                are scrubbed to a provenance marker (the row and timestamps survive,
                so threads and counts stay honest). Attribution events are purged
                after their window. Financial records, the consent evidence ledger
                and the audit log are exempt — accounting retention outranks
                minimization for those. Per category: 0 = platform default,
                a negative number = never purge that category.
              </p>
              <label>
                <input type="checkbox" checked={retDisabled}
                  onChange={(e) => setRetDisabled(e.target.checked)} /> Disable retention sweeps for this tenant
              </label>
              <label>Keep geo stamps (days, default 90)</label>
              <input aria-label="Keep geo stamps (days, default 90)" type="number" value={retGeoDays}
                onChange={(e) => setRetGeoDays(Number(e.target.value))} />
              <label>Keep message bodies in closed conversations (days, default 730)</label>
              <input aria-label="Keep message bodies in closed conversations (days, default 730)" type="number" value={retMsgDays}
                onChange={(e) => setRetMsgDays(Number(e.target.value))} />
              <label>Keep attribution events (days, default 730)</label>
              <input aria-label="Keep attribution events (days, default 730)" type="number" value={retAttrDays}
                onChange={(e) => setRetAttrDays(Number(e.target.value))} />
              <p />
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
