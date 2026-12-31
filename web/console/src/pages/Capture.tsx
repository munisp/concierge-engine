import { useEffect, useRef, useState } from "react";
import { api, apiFetch, setTenantId } from "../api";
import type { CatalogService, Quote, ServiceRequest } from "../types";
import { money } from "../types";
import { businessZone, fmtDateTime, msToZonedInput, zoneLabel, zonedInputToMs } from "../time";

// Booking capture surface (M1/M3): instant-quote widget flow —
// capture details -> service request -> instant quote -> payment link.
//
// Phase 14: acquisition params — ?ref=VIP-XXXX / ?channel= / ?campaign=
// (utm_source/utm_campaign accepted as aliases). Tracked as a page_view
// attribution event once the client resolves, so first-touch inheritance
// attributes the request and booking to the source.
function acquisitionParams(): { channel: string; campaign: string } {
  const q = new URLSearchParams(window.location.search);
  const ref = q.get("ref") ?? "";
  const channel = q.get("channel") ?? q.get("utm_source") ?? (ref ? "referral" : "");
  const campaign = ref ? `ref:${ref}` : (q.get("campaign") ?? q.get("utm_campaign") ?? "");
  return { channel, campaign };
}

export default function Capture() {
  // Phase 26: public arrival from the SEO site — ?tenant=<uuid> pins the
  // tenant for this browser (the api helper reads it on every call).
  useEffect(() => {
    const tid = new URLSearchParams(window.location.search).get("tenant");
    if (tid) setTenantId(tid);
  }, []);

  // Phase 79 (booking-flow polish): prefill from query params — site
  // pages and campaigns can deep-link a half-filled booking form:
  // ?pickup=&dropoff=&pickup_at= (ISO) land straight in the fields.
  const q0 = new URLSearchParams(window.location.search);
  const [name, setName] = useState(q0.get("name") ?? "");
  const [phone, setPhone] = useState(q0.get("phone") ?? "");
  // The guest's own e-mail: booking confirmations, chauffeur details and changes go here (and to any billing e-mail).
  const [guestEmail, setGuestEmail] = useState(q0.get("email") ?? "");
  const guestEmailBad = guestEmail.trim() !== "" && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(guestEmail.trim());
  const [pickup, setPickup] = useState(q0.get("pickup") ?? "");
  const [dropoff, setDropoff] = useState(q0.get("dropoff") ?? "");
  // An ISO time with a zone or offset is shown in the business's zone; a bare "YYYY-MM-DDTHH:mm" is
  // already a wall-clock time there.
  const [pickupAt, setPickupAt] = useState(() => {
    const v = q0.get("pickup_at") ?? "";
    return /(Z|[+-]\d\d:?\d\d)$/.test(v) ? msToZonedInput(v) : v.slice(0, 16);
  });
  const [passengers, setPassengers] = useState(1);
  const [vehicleClass, setVehicleClass] = useState("business");
  // Release 1.5: booking details the guest e-mails show.
  const [det, setDet] = useState({ flight_number: "", client_reference: "", child_seat: "", billing_name: "", billing_email: "", payment_method: "" });
  const [stops, setStops] = useState<{ address: string; wait_minutes: number }[]>([]);
  const setD = (k: keyof typeof det) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setDet({ ...det, [k]: e.target.value });
  // Phase 79: real catalog service picker. A site CTA stamps
  // utm_campaign=svc-<id> — preselect that service so the quote the
  // client sees is the service they clicked, never a generic default.
  const [services, setServices] = useState<CatalogService[]>([]);
  const [serviceId, setServiceId] = useState("");
  // Phase 79: stable idempotency keys per booking attempt — a retried
  // submit after a network wobble must hit the SAME key server-side,
  // not mint a duplicate request. Regenerated only after a quote lands.
  const idemRef = useRef<string>(crypto.randomUUID());
  useEffect(() => {
    api.get<CatalogService[]>("/v1/catalog")
      .then((list) => {
        const live = list.filter((s) => s.active);
        setServices(live);
        const camp = q0.get("utm_campaign") ?? q0.get("campaign") ?? "";
        const pre = camp.startsWith("svc-") ? live.find((s) => s.id === camp.slice(4)) : undefined;
        if (pre) setServiceId(pre.id);
      })
      .catch(() => {}); // catalog unavailable = manual vertical fallback
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const selectedService = services.find((s) => s.id === serviceId);
  const [quote, setQuote] = useState<Quote | null>(null);
  const [paymentUrl, setPaymentUrl] = useState("");
  // Sandbox links (no PSP configured) point at a placeholder page; the test
  // payment button pays them here, exactly as a PSP capture would.
  const [intentId, setIntentId] = useState("");
  const [intentPsp, setIntentPsp] = useState("");
  const [paidBooking, setPaidBooking] = useState("");
  const [error, setError] = useState("");
  const [dupWarn, setDupWarn] = useState("");
  const [busy, setBusy] = useState(false);
  // Phase 20: promo redemption + reward credit visibility.
  const [clientId, setClientId] = useState("");
  const [promo, setPromo] = useState("");
  const [promoMsg, setPromoMsg] = useState("");
  const [rewardApplied, setRewardApplied] = useState(0);
  // Phase 22: web correspondence — a concierge line on the capture page,
  // threaded into the same conversation spine as WhatsApp.
  const [chatBody, setChatBody] = useState("");
  const [chatSent, setChatSent] = useState<string[]>([]);
  const [chatConv, setChatConv] = useState("");
  const [chatErr, setChatErr] = useState("");

  // Phase 79: pickup must be in the future (15 min grace for clock skew).
  const pickupPast = pickupAt !== "" && zonedInputToMs(pickupAt) < Date.now() - 15 * 60 * 1000;
  const canSubmit = !busy && !!name && !!phone && !!pickup && !!dropoff && !!pickupAt && !pickupPast && !guestEmailBad;

  async function submit() {
    setBusy(true);
    setError("");
    try {
      // Phase 16: registration context — browser locale/timezone localize
      // the Stripe checkout page and outreach scheduling for EU/US clients.
      const resolved = await api.post<{ client: { id: string } }>("/v1/clients/resolve", {
        phone, name, email: guestEmail.trim(),
        locale: navigator.language,
        timezone: businessZone(),
      });
      setClientId(resolved.client.id);
      const acq = acquisitionParams();
      if (acq.channel || acq.campaign) {
        // Advisory: attribution never blocks capture.
        api.post("/v1/attribution", {
          kind: "page_view", channel: acq.channel, campaign: acq.campaign,
          client_id: resolved.client.id,
        }).catch(() => {});
      }
      const sr = await api.post<ServiceRequest>("/v1/requests", {
        client_id: resolved.client.id,
        idempotency_key: `web-${idemRef.current}`,
        items: [{
          vertical: selectedService?.vertical ?? "CHAUFFEUR_POINT_TO_POINT",
          // The clicked catalog service rides as an attribute (the item
          // schema is strict) — pricing/quote copy can trace it.
          ...(selectedService || guestEmail.trim() ? { attributes: {
            ...(selectedService ? { catalog_service_id: selectedService.id } : {}),
            ...(guestEmail.trim() ? { guest_email: guestEmail.trim() } : {}),
          } } : {}),
          pickup_address: pickup,
          dropoff_address: dropoff,
          pickup_at: Math.floor(zonedInputToMs(pickupAt) / 1000),
          passengers,
          vehicle_class: vehicleClass,
          ...Object.fromEntries(Object.entries(det).filter(([, v]) => v.trim() !== "")),
          ...(stops.some((x) => x.address.trim()) ? { stops: stops.filter((x) => x.address.trim()) } : {}),
        }],
      });
      setDupWarn(sr.possible_duplicate_of?.length
        ? `This guest already has ${sr.possible_duplicate_of.length === 1 ? "a booking" : `${sr.possible_duplicate_of.length} bookings`} for about the same time and place. Check it is not a double booking (see the dispatch board).`
        : "");
      const resp = await apiFetch(`/v1/requests/${sr.id}/quote`, { method: "POST" });
      if (resp.status === 202) {
        setError("This itinerary needs a human quote — a concierge will reply within the hour.");
        return;
      }
      const q = (await resp.json()) as Quote;
      setQuote(q);
      idemRef.current = crypto.randomUUID(); // next booking gets a fresh key
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  async function sendChat() {
    if (!clientId || !chatBody.trim()) return;
    setChatErr("");
    try {
      // Get-or-create server-side: one WEB thread per client — the same
      // conversation spine the operator console and case intake read.
      let convId = chatConv;
      if (!convId) {
        const conv = await api.post<{ id: string }>("/v1/conversations", {
          client_id: clientId, channel: "WEB",
        });
        convId = conv.id;
        setChatConv(convId);
      }
      await api.post(`/v1/conversations/${convId}/messages`, {
        author: "CLIENT", body: chatBody.trim(),
      });
      // Advisory: intake triage (same policy as WhatsApp) — never blocks.
      api.post("/v1/cases/intake", {
        client_id: clientId, conversation_id: convId,
        text: chatBody.trim(), idempotency_key: `web-${Date.now()}`,
      }).catch(() => {});
      setChatSent((prev) => [...prev, chatBody.trim()]);
      setChatBody("");
    } catch (e) {
      setChatErr(e instanceof Error ? e.message : "send failed");
    }
  }

  async function applyPromo() {
    if (!promo || !clientId) return;
    setPromoMsg("");
    try {
      const r = await api.post<{ amount_minor: number; currency: string }>("/v1/promos/redeem", {
        code: promo, client_id: clientId,
      });
      setPromoMsg(`${money(r.amount_minor, r.currency)} credit applied — it comes off your payment.`);
    } catch (e) {
      setPromoMsg(e instanceof Error ? e.message : String(e));
    }
  }

  async function pay() {
    if (!quote) return;
    const intent = await api.post<{ id: string; psp: string; hosted_url: string; reward_applied_minor?: number }>(
      "/v1/payments/links",
      { quote_id: quote.id, mode: "FULL", idempotency_key: `pay-${quote.id}` });
    setRewardApplied(intent.reward_applied_minor ?? 0);
    setPaymentUrl(intent.hosted_url);
    setIntentId(intent.id);
    setIntentPsp(intent.psp);
  }

  // A real provider (the Integration Hub's checkout, Stripe, Paystack) takes the money on its own page and tells
  // core-api by webhook, so this page asks every 3 s until the payment is in, then says so (as the test button does).
  useEffect(() => {
    if (!intentId || !paymentUrl || paidBooking) return;
    let stop = false;
    const tick = async () => {
      try {
        const it = await api.get<{ state?: string; booking_id?: string }>(`/v1/payments/intents/${intentId}`);
        if (!stop && it.state === "CAPTURED") setPaidBooking(it.booking_id || "confirmed");
      } catch { /* try again on the next tick */ }
    };
    const t = window.setInterval(tick, 3000);
    return () => { stop = true; window.clearInterval(t); };
  }, [intentId, paymentUrl, paidBooking]);

  async function payTest() {
    setError("");
    try {
      const r = await api.post<{ booking_id?: string }>(`/v1/payments/sandbox/${intentId}/capture`, {});
      setPaidBooking(r.booking_id ?? "pending");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  return (
    <div>
      <h1>Arrange your journey</h1>
      <p className="muted">One price, one payment, one timeline.</p>
      <form className="card form" onSubmit={(e) => { e.preventDefault(); if (canSubmit) submit(); }} noValidate>
        <fieldset className="form-section">
          <legend>Guest</legend>
          <div className="form-grid">
            <div className="field">
              <label htmlFor="cap-name">Name <span className="req">*</span></label>
              <input id="cap-name" required autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} />
            </div>
            <div className="field">
              <label htmlFor="cap-phone">Phone (WhatsApp) <span className="req">*</span></label>
              <input id="cap-phone" type="tel" required autoComplete="tel" value={phone} onChange={(e) => setPhone(e.target.value)} placeholder="+351 912 345 678" />
            </div>
            <div className="field span-2">
              <label htmlFor="cap-email">Guest e-mail</label>
              <input id="cap-email" type="email" autoComplete="email" value={guestEmail} onChange={(e) => setGuestEmail(e.target.value)} placeholder="for the booking e-mails" aria-invalid={guestEmailBad} aria-describedby={guestEmailBad ? "cap-email-err" : "cap-email-hint"} />
              {guestEmailBad
                ? <small id="cap-email-err" className="field-error">This does not look like an e-mail address.</small>
                : <small id="cap-email-hint" className="hint">Confirmations, chauffeur details and changes are sent here.</small>}
            </div>
          </div>
        </fieldset>
        <fieldset className="form-section">
          <legend>Journey</legend>
          <div className="form-grid">
            <div className="field">
              <label htmlFor="cap-pickup">Pickup <span className="req">*</span></label>
              <input id="cap-pickup" required value={pickup} onChange={(e) => setPickup(e.target.value)} />
            </div>
            <div className="field">
              <label htmlFor="cap-dropoff">Destination <span className="req">*</span></label>
              <input id="cap-dropoff" required value={dropoff} onChange={(e) => setDropoff(e.target.value)} />
            </div>
            <div className="field">
              <label htmlFor="cap-at">Pickup time ({zoneLabel()} time) <span className="req">*</span></label>
              <input id="cap-at" type="datetime-local" required value={pickupAt}
                min={msToZonedInput(Date.now())} aria-invalid={pickupPast}
                onChange={(e) => setPickupAt(e.target.value)} />
              {pickupPast && <small className="field-error">Pickup time is in the past — pick a future time.</small>}
            </div>
            <div className="field">
              <label htmlFor="cap-pax">Passengers</label>
              <input id="cap-pax" type="number" min={1} max={16} value={passengers} onChange={(e) => setPassengers(Number(e.target.value))} />
            </div>
            <div className="field">
              <label htmlFor="cap-class">Vehicle class</label>
              <select id="cap-class" aria-label="Vehicle class" value={vehicleClass} onChange={(e) => setVehicleClass(e.target.value)}>
                <option value="business">Business</option>
                <option value="first">First</option>
                <option value="suv">SUV</option>
              </select>
            </div>
            {services.length > 0 && (
              <div className="field">
                <label htmlFor="cap-service">Service</label>
                <select id="cap-service" aria-label="Service" value={serviceId} onChange={(e) => setServiceId(e.target.value)}>
                  <option value="">Point-to-point transfer (default)</option>
                  {services.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name}{s.base_minor > 0 ? ` — from ${money(s.base_minor, s.currency)}` : ""}
                    </option>
                  ))}
                </select>
              </div>
            )}
          </div>
        </fieldset>
        <details className="form-section">
          <summary>More details (flight, reference, who pays, stops)</summary>
          <div className="form-grid">
            <div className="field"><label htmlFor="cap-flight">Flight number</label><input id="cap-flight" value={det.flight_number} onChange={setD("flight_number")} placeholder="e.g. TP1234" /></div>
            <div className="field"><label htmlFor="cap-ref">Client reference</label><input id="cap-ref" value={det.client_reference} onChange={setD("client_reference")} placeholder="optional" /></div>
            <div className="field span-2"><label htmlFor="cap-seat">Child seat</label><input id="cap-seat" value={det.child_seat} onChange={setD("child_seat")} placeholder="e.g. 1 booster seat" /></div>
            <div className="field"><label htmlFor="cap-bname">Billing contact</label><input id="cap-bname" value={det.billing_name} onChange={setD("billing_name")} placeholder="if not the guest" /></div>
            <div className="field"><label htmlFor="cap-bemail">Billing e-mail</label><input id="cap-bemail" type="email" value={det.billing_email} onChange={setD("billing_email")} /></div>
            <div className="field"><label htmlFor="cap-pm">Payment method</label>
              <select id="cap-pm" value={det.payment_method} onChange={setD("payment_method")}>
                <option value="">Not set</option>
                <option value="card">Card</option>
                <option value="bank transfer">Bank transfer</option>
                <option value="cash">Cash</option>
                <option value="partner account">Partner account</option>
              </select>
            </div>
          </div>
          {stops.map((st, i) => (
            <div className="form-grid" key={i}>
              <div className="field"><label htmlFor={`cap-stop-${i}`}>Stop {i + 1}</label><input id={`cap-stop-${i}`} value={st.address} onChange={(e) => setStops(stops.map((x, j) => j === i ? { ...x, address: e.target.value } : x))} /></div>
              <div className="field"><label htmlFor={`cap-wait-${i}`}>Wait (min)</label><input id={`cap-wait-${i}`} type="number" min={0} max={1440} value={st.wait_minutes} onChange={(e) => setStops(stops.map((x, j) => j === i ? { ...x, wait_minutes: Number(e.target.value) } : x))} /></div>
              <div className="form-actions span-2"><button type="button" className="secondary small" onClick={() => setStops(stops.filter((_, j) => j !== i))}>Remove stop {i + 1}</button></div>
            </div>
          ))}
          {stops.length < 10 && <div className="form-actions"><button type="button" className="secondary" onClick={() => setStops([...stops, { address: "", wait_minutes: 0 }])}>Add a stop</button></div>}
        </details>
        <div className="form-actions">
          <button type="submit" disabled={!canSubmit}>
            {busy ? "Getting your quote…" : "Get instant quote"}
          </button>
        </div>
        {error && <p className="error" role="alert">{error}</p>}
        {dupWarn && <p className="error" role="status">{dupWarn}</p>}
      </form>

      {quote && (
        <div className="card">
          <h2>Your quote</h2>
          {quote.lines.map((l, i) => (
            <p key={i}>{l.description} — <strong>{money(l.amount_minor, quote.currency)}</strong></p>
          ))}
          <h3>Total: {money(quote.total_minor, quote.currency)}</h3>
          {quote.tax_minor ? (
            <p className="muted">
              Includes {money(quote.tax_minor, quote.currency)} tax
              {quote.tax_engine === "stripe-tax" ? " (calculated by Stripe Tax)" : ""}
            </p>
          ) : null}
          <p className="muted">Valid until {fmtDateTime(quote.expires_at)}</p>
          {!paymentUrl && (
            <form className="form-inline row" onSubmit={(e) => { e.preventDefault(); applyPromo(); }}>
              <input aria-label="Promo code" placeholder="Promo code" value={promo} onChange={(e) => setPromo(e.target.value)} />
              <button type="submit" className="secondary" disabled={!promo}>Apply</button>
            </form>
          )}
          {promoMsg && <p className="muted">{promoMsg}</p>}
          {!paymentUrl
            ? <button onClick={pay}>Confirm & pay</button>
            : (
              <>
                {rewardApplied > 0 && (
                  <p className="ok">
                    {money(rewardApplied, quote.currency)} reward credit applied — you pay{" "}
                    {money(quote.total_minor - rewardApplied, quote.currency)}.
                  </p>
                )}
                <p>Complete payment securely: <a href={paymentUrl}>{paymentUrl}</a></p>
                {intentPsp === "sandbox" && !paidBooking && (
                  <p>
                    <button onClick={payTest}>Pay now (test payment)</button>{" "}
                    <span className="muted">No payment provider is connected, so this records a test payment.</span>
                  </p>
                )}
                {paidBooking && (
                  <p className="ok">
                    Paid. Booking {paidBooking === "confirmed" || paidBooking === "pending" ? "" : paidBooking.slice(0, 8) + " "}is confirmed and waiting on the{" "}
                    <a href="/dispatch">dispatch board</a>.
                  </p>
                )}
              </>
            )}
        </div>
      )}
      {clientId && (
        <div className="card">
          <h3>Message your concierge</h3>
          <p className="muted">
            One thread across web and WhatsApp — replies arrive on your WhatsApp number.
          </p>
          {chatSent.map((m, i) => (
            <p key={i} className="muted">You: {m}</p>
          ))}
          <form className="form-inline row" onSubmit={(e) => { e.preventDefault(); sendChat(); }}>
            <input aria-label="Message" placeholder="Anything else we should know?" value={chatBody}
              onChange={(e) => setChatBody(e.target.value)} />
            <button type="submit" disabled={!chatBody.trim()}>Send</button>
          </form>
          {chatErr && <p className="error">{chatErr}</p>}
        </div>
      )}
    </div>
  );
}
