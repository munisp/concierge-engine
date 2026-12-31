import { currencyChoices, phoneExample, useBusinessCurrency, useDefaultCurrency } from "../currency";
import { Fragment, useCallback, useEffect, useState } from "react";
import Stats from "../components/Stats";
import { api, askChangeReason } from "../api";
import { fmtDateTime } from "../time";
import DeskLimits from "../components/DeskLimits";
import ExportCSV from "../components/ExportCSV";
import PagedTable from "../components/PagedTable";
import Tabs from "../components/Tabs";
import { newestFirst } from "../lists";

// Partner network (Phase 2): directory, vetting, fill-rate KPI.

type Partner = {
  id: string;
  name: string;
  verticals: string[];
  markets: string[];
  status: string;
  quality_score: number;
  payout_rail: string;
  payout_ref?: string;
  commission_pct?: number;
  phone?: string;
  email?: string; // Phase 71: billing contact — statement/dunning email lane
  kind?: string; // Phase 63: demand channel kind
  bill_to_desk?: boolean; // Phase 66: monthly folio settlement
};

// Phase 63: demand channels — the closed kind vocabulary.
const PARTNER_KINDS = ["hotel", "travel_agency", "transport_company", "tour_operator", "other"];

type Metrics = {
  total_assignments: number;
  partner_assignments: number;
  fill_rate: number;
  vetted_partners: number;
  avg_quality_score: number;
};

// Phase 48: settlement batches + the partner settlement statement.
type Batch = {
  id: string;
  partner_id: string;
  currency: string;
  amount_minor: number;
  receive_minor?: number;
  fees_minor?: number;
  state: string;
  transfer_id?: string;
};

type StatementLine = {
  currency: string;
  payouts: number;
  pending_minor: number;
  in_flight_minor: number;
  settled_minor: number;
  settled_receive_minor: number;
  compensated_minor: number;
  fees_minor: number;
};

type Statement = {
  partner_id: string;
  currencies: StatementLine[];
  batches: Batch[];
};

const minor = (n: number) => (n / 100).toFixed(2);

const PARTNER_STATUS: Record<string, string> = { VETTED: "Approved", PROSPECT: "Not approved yet", PENDING: "Waiting for approval",
  SUSPENDED: "Suspended", REJECTED: "Turned down", ONBOARDING: "Being set up" };
const VERTICAL: Record<string, string> = { CHAUFFEUR_POINT_TO_POINT: "Transfers", CHAUFFEUR_HOURLY: "By the hour",
  CHAUFFEUR_AIRPORT: "Airport transfers", EXPERIENCES: "Experiences", TOURS: "Tours", HOTEL: "Hotel" };
const verticalLabel = (v: string) => VERTICAL[v] ?? v.replace(/_/g, " ").toLowerCase().replace(/^./, (c) => c.toUpperCase());

export default function Partners() {
  const [partners, setPartners] = useState<Partner[]>([]);
  const [metrics, setMetrics] = useState<Metrics | null>(null);
  const [name, setName] = useState("");
  const [verticals, setVerticals] = useState("CHAUFFEUR_POINT_TO_POINT");
  const [rail, setRail] = useState("MANUAL");
  const [payoutRef, setPayoutRef] = useState("");
  const [phone, setPhone] = useState("");
  const [email, setEmail] = useState(""); // Phase 71: billing contact — statements/dunning email lane
  const [kind, setKind] = useState("tour_operator");
  const [error, setError] = useState("");
  const bizCur = useBusinessCurrency();

  const load = useCallback(async () => {
    try {
      setPartners(await api.get<Partner[]>("/v1/partners"));
      setMetrics(await api.get<Metrics>("/v1/partners/metrics"));
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "load failed");
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function create() {
    try {
      await api.post("/v1/partners", {
        name,
        verticals: verticals.split(",").map((v) => v.trim()).filter(Boolean),
        payout_rail: rail,
        payout_ref: payoutRef,
        phone,
        email,
        kind,
      });
      setName("");
      setPayoutRef("");
      setPhone("");
      setEmail("");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "create failed");
    }
  }

  async function setStatus(id: string, status: string) {
    await api.put(`/v1/partners/${id}/status`, { status });
    await load();
  }

  async function setKindFor(id: string, k: string) {
    await api.put(`/v1/partners/${id}/kind`, { kind: k });
    await load();
  }

  return (
    <section>
      <h1>Partner network</h1>
      <p><ExportCSV list="partners" label="Export partners (CSV)" /></p>
      {metrics && (
        <Stats items={[
          { label: "Fill rate", value: `${(metrics.fill_rate * 100).toFixed(0)}%` },
          { label: "Partner assignments", value: `${metrics.partner_assignments}/${metrics.total_assignments}` },
          { label: "Vetted partners", value: metrics.vetted_partners },
          { label: "Avg quality", value: metrics.avg_quality_score.toFixed(2) },
        ]} />
      )}
      {error && <p className="error">{error}</p>}
      <Tabs tabs={[
        { id: "partners", label: "Partners", content: (<>
            <form className="card form" onSubmit={(e) => { e.preventDefault(); void create(); }}>
              <h3>Register partner</h3>
              <fieldset className="form-section">
                <legend>Who they are</legend>
                <div className="form-grid">
                  <div className="field">
                    <label htmlFor="pt-name">Name<span className="req" aria-hidden="true"> *</span></label>
                    <input id="pt-name" required autoComplete="organization" value={name} onChange={(e) => setName(e.target.value)} />
                  </div>
                  <div className="field">
                    <label htmlFor="pt-kind">Channel</label>
                    <select id="pt-kind" value={kind} onChange={(e) => setKind(e.target.value)}>
                      {PARTNER_KINDS.map((k) => <option key={k} value={k}>{k.replace(/_/g, " ")}</option>)}
                    </select>
                    <small className="hint">The kind of business that sends you bookings.</small>
                  </div>
                  <div className="field span-2">
                    <label htmlFor="pt-verticals">Verticals</label>
                    <input id="pt-verticals" value={verticals} onChange={(e) => setVerticals(e.target.value)} />
                    <small className="hint">Separate several with commas.</small>
                  </div>
                </div>
              </fieldset>
              <fieldset className="form-section">
                <legend>Contact and payouts</legend>
                <div className="form-grid">
                  <div className="field">
                    <label htmlFor="pt-phone">WhatsApp</label>
                    <input id="pt-phone" type="tel" autoComplete="tel" placeholder={phoneExample(bizCur)} value={phone}
                      onChange={(e) => setPhone(e.target.value)} />
                    <small className="hint">International format, e.g. {phoneExample(bizCur)}</small>
                  </div>
                  <div className="field">
                    <label htmlFor="pt-email">Billing e-mail</label>
                    <input id="pt-email" type="email" autoComplete="email" value={email}
                      onChange={(e) => setEmail(e.target.value)} />
                    <small className="hint">Statements and reminders go here.</small>
                  </div>
                  <div className="field">
                    <label htmlFor="pt-rail">Payout</label>
                    <select id="pt-rail" value={rail} onChange={(e) => setRail(e.target.value)}>
                      <option value="MANUAL">Manual payout</option>
                      <option value="MOJALOOP">Instant bank payout</option>
                    </select>
                  </div>
                  <div className="field">
                    <label htmlFor="pt-ref">Payout reference</label>
                    <input id="pt-ref" value={payoutRef} onChange={(e) => setPayoutRef(e.target.value)} />
                    <small className="hint">The partner's payout account or bank details.</small>
                  </div>
                </div>
              </fieldset>
              <div className="form-actions">
                <button type="submit" disabled={!name}>Add partner</button>
              </div>
            </form>
            <PagedTable>
              <thead>
                <tr><th>Name</th><th>Channel</th><th>Verticals</th><th>Status</th><th>Quality</th><th>Rail</th><th>Comm.</th><th /></tr>
              </thead>
              <tbody>
                {newestFirst(partners).map((p) => (
                  <tr key={p.id}>
                    <td>{p.name}</td>
                    <td>
                      <select aria-label={`Channel for ${p.name}`} value={p.kind ?? "tour_operator"} onChange={(e) => void setKindFor(p.id, e.target.value)}>
                        {PARTNER_KINDS.map((k) => <option key={k} value={k}>{k.replace(/_/g, " ")}</option>)}
                      </select>
                    </td>
                    <td>{(p.verticals ?? []).map(verticalLabel).join(", ")}</td>
                    <td><strong>{PARTNER_STATUS[p.status] ?? p.status}</strong></td>
                    <td>{p.quality_score.toFixed(2)}</td>
                    <td>{p.payout_rail === "MOJALOOP" ? "Instant bank payout" : "Manual payout"}</td>
                    <td>{p.commission_pct ? `${p.commission_pct}%` : "—"}</td>
                    <td className="row" style={{ gap: 6 }}>
                      {p.status !== "VETTED" && (
                        <button onClick={() => void setStatus(p.id, "VETTED")}>Approve</button>
                      )}
                      {p.status === "VETTED" && (
                        <button className="secondary" onClick={() => void setStatus(p.id, "SUSPENDED")}>
                          Suspend
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </PagedTable>
        </>) },
        { id: "statements", label: "Statements and payouts", content: (<>
            <FoliosCard partners={partners} onError={setError} />
            <SettlementsCard partners={partners} onError={setError} />
        </>) },
        { id: "rates", label: "Rates and desk limits", content: (<>
            <RateCardsCard partners={partners} onError={setError} />
            <DeskLimits />
        </>) },
        { id: "connections", label: "Connections", content: (<>
            <IntegrationCard partners={partners} onError={setError} />
            <ChannelsCard />
        </>) },
      ]} />
    </section>
  );
}

// Phase 65: partner rate cards — negotiated per-vertical pricing applied
// to the demand a partner sources. Percentages are capped at ±50% (deeper
// is a catalog decision); fixed totals carry a currency and are skipped at
// quoting when it mismatches the tenant's pricing currency. Every applied
// adjustment renders on the quote as a partner-named line.
type RateCard = {
  partner_id: string;
  vertical: string;
  kind: "pct_discount" | "pct_markup" | "fixed_total";
  value: number; // percent (1–50) or minor units (fixed_total)
  currency?: string;
  // DDPortugal PRT-04: optional conditions; the most specific card that fits the pickup wins.
  vehicle_class?: string;
  valid_from?: string;
  valid_to?: string;
  days?: string;
  time_from?: string;
  time_to?: string;
  rule_key: string;
};

const WEEKDAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];

function cardConditions(c: RateCard): string {
  const parts: string[] = [];
  if (c.vehicle_class) parts.push(c.vehicle_class);
  if (c.days) parts.push(c.days.split(",").join(" "));
  if (c.time_from) parts.push(`${c.time_from}–${c.time_to}`);
  if (c.valid_from || c.valid_to) parts.push(`${c.valid_from || "…"} to ${c.valid_to || "…"}`);
  return parts.length ? parts.join(" · ") : "any time (base card)";
}

const RATE_KINDS: { value: RateCard["kind"]; label: string }[] = [
  { value: "pct_discount", label: "Discount %" },
  { value: "pct_markup", label: "Markup %" },
  { value: "fixed_total", label: "Fixed total (minor)" },
];

function RateCardsCard({ partners, onError }: { partners: Partner[]; onError: (e: string) => void }) {
  const [partnerID, setPartnerID] = useState("");
  const [cards, setCards] = useState<RateCard[]>([]);
  const [vertical, setVertical] = useState("");
  const [kind, setKind] = useState<RateCard["kind"]>("pct_discount");
  const [value, setValue] = useState("");
  const [currency, setCurrency] = useState("");
  useDefaultCurrency(currency, setCurrency);
  const [vehicleClass, setVehicleClass] = useState("");
  const [days, setDays] = useState<string[]>([]);
  const [timeFrom, setTimeFrom] = useState("");
  const [timeTo, setTimeTo] = useState("");
  const [validFrom, setValidFrom] = useState("");
  const [validTo, setValidTo] = useState("");
  const today = new Date().toISOString().slice(0, 10);

  const load = useCallback(async (pid: string) => {
    if (!pid) { setCards([]); return; }
    try {
      setCards(await api.get<RateCard[]>(`/v1/partners/${pid}/rate-cards`));
    } catch (e) { onError(String(e)); }
  }, [onError]);

  useEffect(() => { void load(partnerID); }, [partnerID, load]);

  async function add() {
    onError("");
    const reason = askChangeReason("this partner's prices");
    if (reason === null) return;
    try {
      await api.put(`/v1/partners/${partnerID}/rate-cards`, {
        vertical: vertical.trim(), kind, value: Number(value),
        currency: kind === "fixed_total" ? currency : undefined,
        vehicle_class: vehicleClass.trim(), days: days.join(","), time_from: timeFrom, time_to: timeTo,
        valid_from: validFrom, valid_to: validTo,
      }, reason || undefined);
      setVertical(""); setValue(""); setVehicleClass(""); setDays([]); setTimeFrom(""); setTimeTo("");
      setValidFrom(""); setValidTo("");
      await load(partnerID);
    } catch (e) { onError(String(e)); }
  }

  async function remove(c: RateCard) {
    const reason = askChangeReason("this partner's prices");
    if (reason === null) return;
    try {
      await api.del(`/v1/partners/${partnerID}/rate-cards/${encodeURIComponent(c.vertical)}?rule=${encodeURIComponent(c.rule_key)}`, reason || undefined);
      await load(partnerID);
    } catch (e) { onError(String(e)); }
  }

  return (
    <div className="card">
      <h3>Rate cards (negotiated channel pricing)</h3>
      <p className="muted">
        Applies only to demand the partner sources; every adjustment shows on the quote as a
        partner-named line. Percentages capped at ±50%. A card can be limited to a vehicle class, days,
        a pickup time window or dates; the most specific card that fits the pickup applies. Ended cards stay
        listed as history.
      </p>
      <div className="form-grid">
        <div className="field">
          <label htmlFor="rc-partner">Partner</label>
          <select id="rc-partner" value={partnerID} onChange={(e) => setPartnerID(e.target.value)}>
            <option value="">— partner —</option>
            {partners.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </div>
      </div>
      {partnerID && (
        <>
          {cards.length > 0 && (
            <PagedTable><tbody>
              {cards.map((c) => (
                <tr key={c.vertical + "/" + c.rule_key} className={c.valid_to && c.valid_to < today ? "muted" : ""}>
                  <td>{c.vertical}</td>
                  <td>{cardConditions(c)}{c.valid_to && c.valid_to < today ? " (ended)" : ""}</td>
                  <td>
                    {c.kind === "fixed_total"
                      ? `fixed ${minor(c.value)} ${c.currency ?? ""}`
                      : `${c.kind === "pct_discount" ? "−" : "+"}${c.value}%`}
                  </td>
                  <td><button className="secondary" onClick={() => void remove(c)}>Remove</button></td>
                </tr>
              ))}
            </tbody></PagedTable>
          )}
          <form className="form" onSubmit={(e) => { e.preventDefault(); void add(); }}>
            <fieldset className="form-section">
              <legend>New rate card</legend>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="rc-vertical">Vertical<span className="req" aria-hidden="true"> *</span></label>
                  <input id="rc-vertical" required placeholder="CHAUFFEUR_POINT_TO_POINT" value={vertical}
                    onChange={(e) => setVertical(e.target.value)} />
                </div>
                <div className="field">
                  <label htmlFor="rc-kind">Type</label>
                  <select id="rc-kind" value={kind} onChange={(e) => setKind(e.target.value as RateCard["kind"])}>
                    {RATE_KINDS.map((k) => <option key={k.value} value={k.value}>{k.label}</option>)}
                  </select>
                </div>
                <div className="field">
                  <label htmlFor="rc-value">{kind === "fixed_total" ? "Amount (minor units)" : "Percent"}<span className="req" aria-hidden="true"> *</span></label>
                  <input id="rc-value" required type="number" inputMode="numeric" min={kind === "fixed_total" ? 0 : 1} max={kind === "fixed_total" ? undefined : 50}
                    value={value} onChange={(e) => setValue(e.target.value)} />
                  <small className="hint">{kind === "fixed_total" ? "e.g. 9000 = 90.00" : "From 1 to 50."}</small>
                </div>
                {kind === "fixed_total" && (
                  <div className="field">
                    <label htmlFor="rc-ccy">Currency</label>
                    <input id="rc-ccy" maxLength={3} spellCheck={false} value={currency} onChange={(e) => setCurrency(e.target.value)} />
                  </div>
                )}
              </div>
            </fieldset>
            <fieldset className="form-section">
              <legend>When it applies (optional)</legend>
              <div className="form-grid">
                <div className="field">
                  <label htmlFor="rc-class">Vehicle class</label>
                  <input id="rc-class" value={vehicleClass} onChange={(e) => setVehicleClass(e.target.value)} />
                </div>
                <div className="field">
                  <span className="label" id="rc-days">Days</span>
                  <div className="row" style={{ gap: 8, flexWrap: "wrap" }} role="group" aria-labelledby="rc-days">
                    {WEEKDAYS.map((d) => (
                      <label key={d}>
                        <input type="checkbox" checked={days.includes(d)}
                          onChange={(e) => setDays(e.target.checked ? [...days, d] : days.filter((x) => x !== d))} /> {d}
                      </label>
                    ))}
                  </div>
                  <small className="hint">None ticked means every day.</small>
                </div>
                <div className="field">
                  <label htmlFor="rc-tfrom">Pickup from</label>
                  <input id="rc-tfrom" type="time" value={timeFrom} onChange={(e) => setTimeFrom(e.target.value)} />
                </div>
                <div className="field">
                  <label htmlFor="rc-tto">Pickup to</label>
                  <input id="rc-tto" type="time" value={timeTo} onChange={(e) => setTimeTo(e.target.value)} />
                </div>
                <div className="field">
                  <label htmlFor="rc-vfrom">Valid from</label>
                  <input id="rc-vfrom" type="date" value={validFrom} onChange={(e) => setValidFrom(e.target.value)} />
                </div>
                <div className="field">
                  <label htmlFor="rc-vto">Valid to</label>
                  <input id="rc-vto" type="date" min={validFrom || undefined} value={validTo} onChange={(e) => setValidTo(e.target.value)} />
                </div>
              </div>
            </fieldset>
            <div className="form-actions">
              <button type="submit" disabled={!vertical.trim() || !value}>Save card</button>
            </div>
          </form>
        </>
      )}
    </div>
  );
}

// Phase 63: demand-channel margin. Every confirmed booking is attributed
// to the channel that sourced it; the table shows what each channel
// costs in commission — and what direct demand saves. Numbers render only
// when the row is single-currency (the API withholds blended ratios).
type SourceRow = {
  source_kind: string;
  bookings: number;
  gross_minor: number;
  commission_minor: number;
  net_minor: number;
  currency: string;
  mixed_currency?: boolean;
};
type SourceReport = { days: number; rows: SourceRow[]; note: string };

function ChannelsCard() {
  const [rep, setRep] = useState<SourceReport | null>(null);
  const [err, setErr] = useState("");

  useEffect(() => {
    api.get<SourceReport>("/v1/analytics/sources?days=30")
      .then(setRep)
      .catch((e) => setErr(e instanceof Error ? e.message : "load failed"));
  }, []);

  if (err) return <div className="card"><h3>Demand channels</h3><p className="error">{err}</p></div>;
  if (!rep) return null;
  return (
    <div className="card">
      <h3>Demand channels — last {rep.days} days</h3>
      {rep.rows.length === 0 ? (
        <p className="muted">No confirmed bookings in this window yet.</p>
      ) : (
        <>
          <PagedTable>
            <thead>
              <tr><th>Channel</th><th>Bookings</th><th>Gross</th><th>Commission</th><th>Net</th></tr>
            </thead>
            <tbody>
              {rep.rows.map((r) => (
                <tr key={r.source_kind}>
                  <td>
                    <strong>{r.source_kind.replace(/_/g, " ")}</strong>
                    {r.source_kind === "direct" && <span className="muted"> — no channel commission</span>}
                  </td>
                  <td>{r.bookings}</td>
                  {r.mixed_currency ? (
                    <td colSpan={3} className="muted">mixed currencies — totals withheld</td>
                  ) : (
                    <>
                      <td>{r.currency} {minor(r.gross_minor)}</td>
                      <td>{r.currency} {minor(r.commission_minor)}</td>
                      <td><strong>{r.currency} {minor(r.net_minor)}</strong></td>
                    </>
                  )}
                </tr>
              ))}
            </tbody>
          </PagedTable>
          <p className="muted">{rep.note}</p>
        </>
      )}
    </div>
  );
}

// Phase 56: partner integration — commission rate, partner-scoped API keys
// (secret shown once), partner webhook feeds, and the embeddable lead
// capture snippet for the partner's own website.
type Integration = {
  partner: Partner;
  keys: { id: string; name: string; prefix: string; revoked: boolean }[];
  webhooks: { id: string; url: string; events: string[]; active: boolean }[];
  capture_endpoint: string;
  capture_source: string;
};

function IntegrationCard({ partners, onError }: { partners: Partner[]; onError: (m: string) => void }) {
  const [partnerID, setPartnerID] = useState("");
  const [info, setInfo] = useState<Integration | null>(null);
  const [pct, setPct] = useState("");
  const [keyName, setKeyName] = useState("");
  const [hookURL, setHookURL] = useState("");
  const [hookEvents, setHookEvents] = useState("assignment.*,partner.*");
  const [secret, setSecret] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(async (pid: string) => {
    if (!pid) {
      setInfo(null);
      return;
    }
    try {
      const res = await api.get<Integration>(`/v1/partners/${pid}/integration`);
      setInfo(res);
      setPct(res.partner.commission_pct ? String(res.partner.commission_pct) : "");
      setSecret("");
    } catch (e) {
      onError(e instanceof Error ? e.message : "integration load failed");
    }
  }, [onError]);

  useEffect(() => {
    void load(partnerID);
  }, [partnerID, load]);

  async function act(fn: () => Promise<unknown>) {
    try {
      await fn();
      await load(partnerID);
    } catch (e) {
      onError(e instanceof Error ? e.message : "integration action failed");
    }
  }

  const snippet = info
    ? `<script>\n` +
      `fetch("${window.location.origin}${info.capture_endpoint}", {\n` +
      `  method: "POST", headers: { "Content-Type": "application/json" },\n` +
      `  body: JSON.stringify({ kind: "person", name, email, phone }),\n` +
      `});\n` +
      `</script>`
    : "";

  return (
    <div className="card">
      <h3>Partner integration (API &amp; webhooks)</h3>
      <div className="form-grid">
        <div className="field">
          <label htmlFor="int-partner">Partner</label>
          <select id="int-partner" value={partnerID} onChange={(e) => setPartnerID(e.target.value)}>
            <option value="">Select partner…</option>
            {partners.map((p) => (
              <option key={p.id} value={p.id}>{p.name}</option>
            ))}
          </select>
        </div>
      </div>
      {info && (
        <>
          <form className="form form-section" onSubmit={(e) => { e.preventDefault(); if (pct !== "") void act(() =>
              api.put(`/v1/partners/${partnerID}/commission`, { commission_pct: Number(pct) })); }}>
            <h4>Commission</h4>
            <div className="form-grid">
              <div className="field">
                <label htmlFor="int-pct">Commission (%)</label>
                <input id="int-pct" type="number" inputMode="decimal" min="0" max="50" step="0.5"
                  value={pct} onChange={(e) => setPct(e.target.value)} />
                <small className="hint">0–50%; added to the partner's payout for every confirmed booking they send.</small>
              </div>
            </div>
            <div className="form-actions"><button type="submit" disabled={pct === ""}>Save rate</button></div>
          </form>
          <form className="form form-section" onSubmit={(e) => { e.preventDefault(); if (keyName) void act(async () => {
              const res = await api.post<{ secret: string }>(`/v1/partners/${partnerID}/keys`, { name: keyName });
              setSecret(res.secret);
              setKeyName("");
            }); }}>
            <h4>API keys</h4>
            <div className="form-grid">
              <div className="field">
                <label htmlFor="int-keyname">Key name<span className="req" aria-hidden="true"> *</span></label>
                <input id="int-keyname" required placeholder="e.g. partner portal" value={keyName}
                  onChange={(e) => setKeyName(e.target.value)} />
              </div>
            </div>
            <div className="form-actions"><button type="submit" disabled={!keyName}>Create key</button></div>
          </form>
          {secret && (
            <p className="error">
              Copy this key now — it is shown once: <code>{secret}</code>
            </p>
          )}
          {notice && <p><code style={{ wordBreak: "break-all" }}>{notice}</code></p>}
          {info.keys.length > 0 && (
            <PagedTable>
              <thead><tr><th>Name</th><th>Prefix</th><th>State</th></tr></thead>
              <tbody>
                {newestFirst(info.keys).map((k) => (
                  <tr key={k.id}>
                    <td>{k.name}</td><td><code>{k.prefix}…</code></td>
                    <td>{k.revoked ? "REVOKED" : "ACTIVE"}</td>
                  </tr>
                ))}
              </tbody>
            </PagedTable>
          )}
          <form className="form form-section" onSubmit={(e) => { e.preventDefault(); if (hookURL) void act(async () => {
              const res = await api.post<{ secret: string }>(`/v1/partners/${partnerID}/webhooks`, {
                url: hookURL,
                events: hookEvents.split(",").map((v) => v.trim()).filter(Boolean),
              });
              setSecret(res.secret);
              setHookURL("");
            }); }}>
            <h4>Webhook feed</h4>
            <div className="form-grid">
              <div className="field">
                <label htmlFor="int-hookurl">Address<span className="req" aria-hidden="true"> *</span></label>
                <input id="int-hookurl" required type="url" placeholder="https://partner.example.com/hook" value={hookURL}
                  onChange={(e) => setHookURL(e.target.value)} />
              </div>
              <div className="field">
                <label htmlFor="int-hookev">Events</label>
                <input id="int-hookev" placeholder="assignment.*,partner.*" value={hookEvents}
                  onChange={(e) => setHookEvents(e.target.value)} />
                <small className="hint">Separate with commas.</small>
              </div>
            </div>
            <div className="form-actions"><button type="submit" disabled={!hookURL}>Add feed</button></div>
          </form>
          {info.webhooks.length > 0 && (
            <PagedTable>
              <thead><tr><th>URL</th><th>Events</th><th>State</th></tr></thead>
              <tbody>
                {newestFirst(info.webhooks).map((wh) => (
                  <tr key={wh.id}>
                    <td>{wh.url}</td><td>{wh.events.join(", ")}</td>
                    <td>{wh.active ? "ACTIVE" : "PAUSED"}</td>
                  </tr>
                ))}
              </tbody>
            </PagedTable>
          )}
          <h4>Portal &amp; WhatsApp</h4>
          <div className="row" style={{ flexWrap: "wrap", gap: 8 }}>
            <button onClick={() => void act(async () => {
              const res = await api.get<{ url: string }>(`/v1/partners/${partnerID}/portal-link`);
              setNotice(res.url); // always show it; copying is a convenience the browser may refuse
              try { await navigator.clipboard.writeText(res.url); } catch { /* clipboard optional */ }
            })}>
              Copy portal link
            </button>
            <button onClick={() => void act(async () => {
              const res = await api.post<{ whatsapp: string }>(`/v1/partners/${partnerID}/notify`, {});
              setNotice(`WhatsApp: ${res.whatsapp}`);
            })}>
              Send WhatsApp offer
            </button>
            <span className="muted">
              The portal link is the partner&apos;s credential — share over a trusted channel.
              WhatsApp needs the partner&apos;s E.164 number and the channel adapter.
            </span>
          </div>
          <h4>Lead capture snippet</h4>
          <p className="muted">
            Partner posts leads into your pipeline with attribution <code>{info.capture_source}</code>:
          </p>
          <pre style={{ whiteSpace: "pre-wrap", fontSize: 12 }}>{snippet}</pre>
        </>
      )}
    </div>
  );
}

// Settlement batching (Phase 48): net a partner's pending Mojaloop payouts
// into one scheme transfer — one fee instead of N — plus the per-currency
// settlement statement for reconciliation.
function SettlementsCard({ partners, onError }: { partners: Partner[]; onError: (m: string) => void }) {
  const [partnerID, setPartnerID] = useState("");
  const [currency, setCurrency] = useState("");
  const biz = useDefaultCurrency(currency, setCurrency);
  const [statement, setStatement] = useState<Statement | null>(null);
  const [batches, setBatches] = useState<Batch[]>([]);

  const load = useCallback(async (pid: string) => {
    if (!pid) {
      setStatement(null);
      return;
    }
    try {
      setStatement(await api.get<Statement>(`/v1/partners/${pid}/settlement-statement`));
      setBatches(await api.get<Batch[]>("/v1/settlements/batches"));
    } catch (e) {
      onError(e instanceof Error ? e.message : "settlement load failed");
    }
  }, [onError]);

  useEffect(() => {
    void load(partnerID);
  }, [partnerID, load]);

  async function act(fn: () => Promise<unknown>) {
    try {
      await fn();
      await load(partnerID);
    } catch (e) {
      onError(e instanceof Error ? e.message : "settlement action failed");
    }
  }

  const partnerBatches = batches.filter((b) => b.partner_id === partnerID);

  return (
    <div className="card">
      <h3>Partner payouts in batches</h3>
      <div className="form-grid">
        <div className="field">
          <label htmlFor="st-partner">Partner</label>
          <select id="st-partner" value={partnerID} onChange={(e) => setPartnerID(e.target.value)}>
            <option value="">Select partner…</option>
            {partners.filter((p) => p.status === "VETTED" && p.payout_rail === "MOJALOOP").map((p) => (
              <option key={p.id} value={p.id}>{p.name}</option>
            ))}
          </select>
          <small className="hint">Approved partners paid by instant bank payout.</small>
        </div>
        <div className="field">
          <label htmlFor="st-ccy">Currency</label>
          <select id="st-ccy" value={currency} onChange={(e) => setCurrency(e.target.value)}>
            {currencyChoices(biz).map((c) => <option key={c}>{c}</option>)}
          </select>
        </div>
      </div>
      <div className="form-actions">
        <button disabled={!partnerID} onClick={() => void act(() =>
          api.post("/v1/settlements/batches", {
            partner_id: partnerID, currency,
            idempotency_key: `console-${partnerID}-${currency}-${Date.now()}`,
          }))}>
          Assemble batch
        </button>
      </div>
      {statement && statement.currencies.length > 0 && (
        <PagedTable>
          <thead>
            <tr><th>Currency</th><th>Payouts</th><th>Pending</th><th>In flight</th><th>Settled</th><th>Received</th><th>Compensated</th><th>Fees</th></tr>
          </thead>
          <tbody>
            {statement.currencies.map((c) => (
              <tr key={c.currency}>
                <td><strong>{c.currency}</strong></td>
                <td>{c.payouts}</td>
                <td>{minor(c.pending_minor)}</td>
                <td>{minor(c.in_flight_minor)}</td>
                <td>{minor(c.settled_minor)}</td>
                <td>{minor(c.settled_receive_minor)}</td>
                <td>{minor(c.compensated_minor)}</td>
                <td>{minor(c.fees_minor)}</td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      )}
      {partnerBatches.length > 0 && (
        <PagedTable>
          <thead>
            <tr><th>Batch</th><th>State</th><th>Amount</th><th>Receive</th><th>Fees</th><th /></tr>
          </thead>
          <tbody>
            {newestFirst(partnerBatches).map((b) => (
              <tr key={b.id}>
                <td>{b.id.slice(0, 8)}…</td>
                <td><strong>{b.state}</strong></td>
                <td>{minor(b.amount_minor)} {b.currency}</td>
                <td>{b.receive_minor ? minor(b.receive_minor) : "—"}</td>
                <td>{b.fees_minor ? minor(b.fees_minor) : "—"}</td>
                <td className="row" style={{ gap: 6 }}>
                  {b.state === "OPEN" && (
                    <button onClick={() => void act(() => api.post(`/v1/settlements/batches/${b.id}/quote`, {}))}>Quote</button>
                  )}
                  {b.state === "QUOTED" && (
                    <button onClick={() => void act(() => api.post(`/v1/settlements/batches/${b.id}/execute`, {}))}>Execute</button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </PagedTable>
      )}
    </div>
  );
}

// Phase 66: bill-to-desk folios — monthly consolidated settlement for the
// demand a partner sources. The partner opts in; every sourced CONFIRMED
// booking accrues its adjusted gross (post-rate-card) as a folio line.
// Issue freezes the period total; settle posts the ledger split. Accrual
// onto an issued period is blocked with provenance, never silently dropped.
type FolioLine = {
  booking_id: string;
  quote_id: string;
  guest_name?: string;
  amount_minor: number;
  created_at: string;
};
// Phase 67: every payment reminder (or honestly recorded skip) rides on
// the folio — the statement carries its own collection evidence.
type FolioReminder = {
  n: number;
  channel: string;
  status: string; // sent | skipped:… | failed:… (verbatim)
  created_at: string;
};
// Phase 70: every amount received against the statement, verbatim.
type FolioPayment = {
  id: string;
  amount_minor: number;
  method: string;
  reference?: string;
  received_at: string;
  recorded_by: string;
};
// Phase 71: every statement delivery (or honestly recorded skip).
type FolioDelivery = {
  id: string;
  kind: string;
  channel: string; // whatsapp | email | none
  status: string;  // sent | skipped:… | failed:… (verbatim)
  created_at: string;
};
// Phase 73: every credit note (issued) or refund (settled), verbatim.
type FolioCredit = {
  id: string;
  amount_minor: number;
  kind: string; // credit | refund
  reason?: string;
  created_at: string;
  recorded_by: string;
};
type FolioDispute = {
  id: string; amount_minor: number; reason: string; opened_by: string; opened_at: string;
  resolution?: string; resolved_by?: string; resolved_at?: string;
};
type Folio = {
  id: string;
  partner_id: string;
  period: string; // YYYY-MM
  currency: string;
  state: "OPEN" | "ISSUED" | "SETTLED";
  total_minor: number;
  lines?: FolioLine[];
  reminders?: FolioReminder[];
  payments?: FolioPayment[];
  deliveries?: FolioDelivery[];
  credits?: FolioCredit[];
  disputes?: FolioDispute[]; // DDPortugal FIN-06
  disputed?: boolean;
  issued_at?: string;
  settled_at?: string;
};

function FoliosCard({ partners, onError }: { partners: Partner[]; onError: (e: string) => void }) {
  const [partnerID, setPartnerID] = useState("");
  const [folios, setFolios] = useState<Folio[]>([]);
  const [openID, setOpenID] = useState("");
  const partner = partners.find((p) => p.id === partnerID);

  const load = useCallback(async (pid: string) => {
    if (!pid) { setFolios([]); return; }
    try {
      setFolios(await api.get<Folio[]>(`/v1/partners/${pid}/folios`));
    } catch (e) { onError(String(e)); }
  }, [onError]);

  useEffect(() => { void load(partnerID); }, [partnerID, load]);

  async function toggleDesk() {
    if (!partner) return;
    try {
      await api.put(`/v1/partners/${partner.id}/bill-to-desk`, { enabled: !partner.bill_to_desk });
      onError("Toggled — refresh the page to update the partner list.");
    } catch (e) { onError(String(e)); }
  }

  async function issue(f: Folio) {
    try {
      await api.post(`/v1/partners/${partnerID}/folios/${f.period}/${f.currency}/issue`, {});
      await load(partnerID);
    } catch (e) { onError(String(e)); }
  }

  async function settle(f: Folio) {
    try {
      await api.post(`/v1/folios/${f.id}/settle`, {});
      await load(partnerID);
    } catch (e) { onError(String(e)); }
  }

  async function remind(f: Folio) {
    try {
      await api.post(`/v1/folios/${f.id}/remind`, {});
      await load(partnerID);
    } catch (e) { onError(String(e)); }
  }

  // Phase 70: record an amount received. Overpayment is a server-side
  // 409 — the recorded money can never exceed the statement.
  async function recordPayment(f: Folio) {
    const credited = (f.credits ?? []).reduce((s, c) => s + c.amount_minor, 0);
    const outstanding = f.total_minor - credited - (f.payments ?? []).reduce((s, p) => s + p.amount_minor, 0);
    const raw = window.prompt(
      `Amount received against ${f.period} (${minor(outstanding)} ${f.currency} outstanding), in ${f.currency} — e.g. 40.00`);
    if (raw === null) return;
    const amount = Math.round(parseFloat(raw) * 100);
    if (!Number.isFinite(amount) || amount <= 0) { onError("invalid amount"); return; }
    const method = window.prompt("Method (bank_transfer | cash | card | other)", "bank_transfer") ?? "bank_transfer";
    const reference = window.prompt("Reference (optional — bank ref, receipt no.)", "") ?? "";
    try {
      await api.post(`/v1/folios/${f.id}/payments`, {
        amount_minor: amount, method, reference,
      });
      await load(partnerID);
    } catch (e) { onError(String(e)); }
  }

  // Phase 71: deliver the statement document over the partner's best
  // channel; the outcome (sent or honest skip) lands on the folio.
  async function sendStatement(f: Folio) {
    try {
      await api.post(`/v1/folios/${f.id}/send-statement`, {});
      await load(partnerID);
    } catch (e) { onError(String(e)); }
  }

  // Phase 71: copy the public printable statement link.
  async function copyStatementLink(f: Folio) {
    try {
      const res = await api.get<{ url: string }>(`/v1/folios/${f.id}/statement-link`);
      const copied = await navigator.clipboard.writeText(res.url).then(() => true, () => false);
      onError(`Statement link${copied ? " copied" : ""}: ${res.url} — the page prints/saves to PDF from the browser.`);
    } catch (e) { onError(String(e)); }
  }

  // Phase 74: copy the public self-service pay link. The page quotes the
  // outstanding balance and shows "Pay now" only when a live rail can
  // actually take the money — otherwise it says so and gives the
  // bank-transfer reference.
  async function copyPayLink(f: Folio) {
    try {
      const res = await api.get<{ url: string }>(`/v1/folios/${f.id}/pay-link`);
      const copied = await navigator.clipboard.writeText(res.url).then(() => true, () => false);
      onError(`Pay link${copied ? " copied" : ""}: ${res.url} — the partner pays the outstanding balance by card on the live rail.`);
    } catch (e) { onError(String(e)); }
  }

  // Phase 73: record a credit note (issued) or refund (settled).
  // Over-credit and over-refund are server-side 409s — never silently
  // absorbed.
  async function recordCredit(f: Folio) {
    const credited = (f.credits ?? []).reduce((s, c) => s + c.amount_minor, 0);
    const paid = (f.payments ?? []).reduce((s, p) => s + p.amount_minor, 0);
    const correctable = f.state === "SETTLED" ? paid - credited : f.total_minor - credited - paid;
    const label = f.state === "SETTLED" ? "refund" : "credit note";
    const raw = window.prompt(
      `Amount to ${label} against ${f.period} (${minor(correctable)} ${f.currency} correctable), in ${f.currency} — e.g. 20.00`);
    if (raw === null) return;
    const amount = Math.round(parseFloat(raw) * 100);
    if (!Number.isFinite(amount) || amount <= 0) { onError("invalid amount"); return; }
    const reason = window.prompt("Reason (optional — shown on the statement)", "") ?? "";
    try {
      await api.post(`/v1/folios/${f.id}/credits`, { amount_minor: amount, reason });
      await load(partnerID);
    } catch (e) { onError(String(e)); }
  }

  // DDPortugal FIN-06: the partner questions the statement; reminders stop until it is resolved.
  async function openDispute(f: Folio) {
    const reason = window.prompt(`What does the partner dispute on ${f.period}?`, "");
    if (!reason) return;
    const raw = window.prompt(`Amount in question, in ${f.currency} (leave empty for the whole balance)`, "");
    if (raw === null) return;
    const amount = raw.trim() === "" ? 0 : Math.round(parseFloat(raw) * 100);
    if (!Number.isFinite(amount) || amount < 0) { onError("invalid amount"); return; }
    try {
      await api.post(`/v1/folios/${f.id}/dispute`, { amount_minor: amount, reason });
      await load(partnerID);
    } catch (e) { onError(String(e)); }
  }
  async function resolveDispute(f: Folio) {
    const resolution = window.prompt("How was the dispute resolved? (e.g. credit note issued, partner agreed)", "");
    if (!resolution) return;
    try {
      await api.post(`/v1/folios/${f.id}/dispute/resolve`, { resolution });
      await load(partnerID);
    } catch (e) { onError(String(e)); }
  }

  // Phase 67: whole days since issue — the operator's at-a-glance age.
  const ageDays = (f: Folio) =>
    f.issued_at ? Math.max(0, Math.floor((Date.now() - Date.parse(f.issued_at)) / 86400000)) : 0;

  return (
    <div className="card">
      <h3>Monthly partner statements</h3>
      <p className="muted">
        Bookings a partner sends are added to their monthly statement (at the partner's agreed price) instead of
        each guest paying. Issue the statement at the end of the month and mark it paid when the partner pays.
        Bookings made after a month's statement is issued are billed by hand.
      </p>
      <div className="row" style={{ flexWrap: "wrap", gap: 8, alignItems: "flex-end" }}>
        <div className="field">
          <label htmlFor="fo-partner">Partner</label>
          <select id="fo-partner" value={partnerID} onChange={(e) => setPartnerID(e.target.value)}>
            <option value="">— partner —</option>
            {partners.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </div>
        {partner && (
          <button className="secondary" onClick={() => void toggleDesk()}>
            {partner.bill_to_desk ? "Disable desk billing" : "Enable desk billing"}
          </button>
        )}
        {partner && (
          <span className="muted">desk billing: {partner.bill_to_desk ? "ON" : "off"}</span>
        )}
      </div>
      {partnerID && folios.length > 0 && (
        <PagedTable><tbody>
          {newestFirst(folios, "period").map((f) => (
            <Fragment key={f.id}>
              <tr>
                <td><strong>{f.period}</strong></td>
                <td>{f.currency}</td>
                <td>
                  {minor(f.total_minor)}
                  {((f.payments ?? []).length > 0 || (f.credits ?? []).length > 0) && (
                    <div className="muted" style={{ fontSize: 12 }}>
                      paid {minor((f.payments ?? []).reduce((s, p) => s + p.amount_minor, 0))}
                      {(f.credits ?? []).length > 0 && (
                        <> · credited {minor((f.credits ?? []).reduce((s, c) => s + c.amount_minor, 0))}</>
                      )}
                      {f.state === "ISSUED" && (
                        <> · owed {minor(f.total_minor
                          - (f.credits ?? []).reduce((s, c) => s + c.amount_minor, 0)
                          - (f.payments ?? []).reduce((s, p) => s + p.amount_minor, 0))}</>
                      )}
                    </div>
                  )}
                </td>
                <td>
                  <strong>{f.state}</strong>
                  {f.disputed && <span className="error"> · DISPUTED</span>}
                  {f.state === "ISSUED" && (
                    <span className="muted"> — {ageDays(f)}d ago</span>
                  )}
                </td>
                <td className="row" style={{ gap: 6 }}>
                  <button className="secondary" onClick={() => setOpenID(openID === f.id ? "" : f.id)}>
                    {openID === f.id ? "Hide" : "Lines"}
                  </button>
                  {f.state === "OPEN" && <button onClick={() => void issue(f)}>Issue</button>}
                  {f.state === "ISSUED" && (
                    <>
                      <button className="secondary" onClick={() => void recordPayment(f)}>
                        Payment{(f.payments ?? []).length > 0 ? ` (${(f.payments ?? []).length})` : ""}
                      </button>
                      <button className="secondary" onClick={() => void sendStatement(f)}>
                        Statement{(f.deliveries ?? []).length > 0 ? ` (${(f.deliveries ?? []).length})` : ""}
                      </button>
                      <button className="secondary" onClick={() => void copyStatementLink(f)}>Link</button>
                      <button className="secondary" onClick={() => void copyPayLink(f)}>Pay link</button>
                      <button className="secondary" onClick={() => void recordCredit(f)}>
                        Credit{(f.credits ?? []).length > 0 ? ` (${(f.credits ?? []).length})` : ""}
                      </button>
                      <button className="secondary" onClick={() => void remind(f)}>
                        Remind{(f.reminders ?? []).length > 0 ? ` (${(f.reminders ?? []).length})` : ""}
                      </button>
                      {f.disputed
                        ? <button className="secondary" onClick={() => void resolveDispute(f)}>Resolve dispute</button>
                        : <button className="secondary" onClick={() => void openDispute(f)}>Dispute</button>}
                      <button onClick={() => void settle(f)}>Settle</button>
                    </>
                  )}
                  {f.state === "SETTLED" && (
                    <button className="secondary" onClick={() => void recordCredit(f)}>
                      Refund{(f.credits ?? []).length > 0 ? ` (${(f.credits ?? []).length})` : ""}
                    </button>
                  )}
                </td>
              </tr>
              {openID === f.id && (f.lines ?? []).map((l) => (
                <tr key={l.booking_id}>
                  <td colSpan={5} className="muted">
                    {l.guest_name || l.booking_id.slice(0, 8)} — {minor(l.amount_minor)} {f.currency}
                  </td>
                </tr>
              ))}
              {openID === f.id && (f.payments ?? []).map((p) => (
                <tr key={`pay-${p.id}`}>
                  <td colSpan={5} className="muted">
                    payment {minor(p.amount_minor)} {f.currency} via {p.method}
                    {p.reference ? ` — ref ${p.reference}` : ""} — {fmtDateTime(p.received_at)}
                  </td>
                </tr>
              ))}
              {openID === f.id && (f.deliveries ?? []).map((d) => (
                <tr key={`del-${d.id}`}>
                  <td colSpan={5} className="muted">
                    statement via {d.channel} — {d.status} — {fmtDateTime(d.created_at)}
                  </td>
                </tr>
              ))}
              {openID === f.id && (f.credits ?? []).map((c) => (
                <tr key={`cr-${c.id}`}>
                  <td colSpan={5} className="muted">
                    {c.kind} −{minor(c.amount_minor)} {f.currency}
                    {c.reason ? ` — ${c.reason}` : ""} — {fmtDateTime(c.created_at)}
                  </td>
                </tr>
              ))}
              {openID === f.id && (f.disputes ?? []).map((d) => (
                <tr key={`dis-${d.id}`}>
                  <td colSpan={5} className={d.resolved_at ? "muted" : "error"}>
                    dispute{d.amount_minor ? ` ${minor(d.amount_minor)} ${f.currency}` : " (whole balance)"} — {d.reason} — {d.opened_by}, {fmtDateTime(d.opened_at)}
                    {d.resolved_at ? ` — resolved: ${d.resolution} (${d.resolved_by}, ${fmtDateTime(d.resolved_at)})` : " — open"}
                  </td>
                </tr>
              ))}
              {openID === f.id && (f.reminders ?? []).map((r) => (
                <tr key={`rem-${r.n}`}>
                  <td colSpan={5} className="muted">
                    reminder {r.n} via {r.channel} — {r.status} — {fmtDateTime(r.created_at)}
                  </td>
                </tr>
              ))}
            </Fragment>
          ))}
        </tbody></PagedTable>
      )}
      {partnerID && folios.length === 0 && (
        <p className="muted">No statements yet. They appear once a booking from this partner is confirmed.</p>
      )}
    </div>
  );
}
