import { useEffect, useRef, useState } from "react";
import { api, apiFetch, dispatchStream, getTenantId } from "../api";
import type { Assignment, CrewMember, FleetResource } from "../types";
import { fmtDateTime, fmtTime, zonedInputToMs } from "../time";
import ChangeBooking from "../components/ChangeBooking";
import BookingAddons from "../components/BookingAddons";
import GuestEmails from "../components/GuestEmails";
import ImageUpload from "../components/ImageUpload";
import { ServiceAlert } from "../components/Wave5Cards";
import BookingMoney from "../components/BookingMoney";
import { businessCurrency, useBusinessCurrency } from "../currency";
import TripTimes from "../components/TripTimes";
import FollowFlight from "../components/FollowFlight";
import ExportCSV from "../components/ExportCSV";
import EmailFollowUps from "../components/EmailFollowUps";
import PagedTable from "../components/PagedTable";
import Tabs from "../components/Tabs";

// Dispatch board v1 (M4): assignment list + live SSE feed
// (assignment / trip_status / geostamp events).
// Phase 32: fleet & crew management moved into the console — the
// onboarding "fleet"/"drivers" steps derive from these resources, so they
// must be completable here, not only via curl.
type Availability = {
  fleet_resource_id: string;
  label: string;
  free: boolean;
  busy: { assignment_id: string; booking_id: string; start_at: string; end_at: string }[];
};

// Dispatch desk: confirmed bookings with who/where/when, from GET /v1/bookings.
type DeskBooking = {
  id: string;
  state: string;
  created_at: string;
  client_name?: string;
  client_phone?: string;
  pickup_address?: string;
  dropoff_address?: string;
  pickup_at?: number;
  vehicle_class?: string;
  total_minor: number;
  currency?: string;
  assignment_id?: string;
  assignment_status?: string;
  request_id?: string;
  item_id?: string;
  // Set once the trip was handed to LiveryOS; status comes from LiveryOS's own events.
  liveryos?: {
    booking_id: string;
    status: string;
    amount_minor: number;
    currency: string;
    vehicle_plate?: string;
    invoice_id?: string;
  };
};

const LIVERYOS_STATUS: Record<string, string> = {
  created: "Sent, waiting for LiveryOS",
  booking_created: "Booked in LiveryOS",
  trip_assigned: "Driver and car assigned",
  settled: "Driven, invoiced and paid",
};

// A price without its own currency is in the business's currency (never a guessed one).
function money(minor: number, currency?: string) {
  const cur = currency || businessCurrency();
  if (!cur) return (minor / 100).toFixed(2);
  try {
    return new Intl.NumberFormat(undefined, { style: "currency", currency: cur }).format(minor / 100);
  } catch { return `${(minor / 100).toFixed(2)} ${cur}`; }
}

// Open requests (GET /v1/requests/open): priced or waiting for a price, not booked yet.
// Website requests land here; before, nothing listed them (audit BUG-01).
type OpenRequest = {
  request_id: string;
  state: string;
  origin: "website" | "partner" | "staff" | "chat";
  created_at: string;
  client_id: string;
  client_name?: string;
  phone?: string;
  email?: string;
  pickup_address?: string;
  dropoff_address?: string;
  pickup_at?: number;
  passengers?: number;
  quote_id?: string;
  total_minor?: number;
  currency?: string;
  // The form's phone or e-mail already belongs to this other client (audit BUG-04).
  shared_contact_name?: string;
};

const ORIGIN_LABEL: Record<string, string> = {
  website: "Website", partner: "Partner", staff: "Staff", chat: "Chat",
};

// DDPortugal CHN-04: the same guest booked twice for about the same time. Staff decide; nothing is blocked.
type DupPair = { client_id: string; request_a: string; request_b: string; state_a: string; state_b: string;
  pickup_at: number; pickup_address: string; source_a: string; source_b: string };

function PossibleDuplicates({ onError }: { onError: (m: string) => void }) {
  const [rows, setRows] = useState<DupPair[]>([]);
  const [dismissed, setDismissed] = useState<string[]>([]);
  const load = () => void api.get<DupPair[]>("/v1/requests/duplicates").then(setRows).catch(() => setRows([]));
  useEffect(load, []);
  async function cancel(id: string) {
    try {
      await api.post(`/v1/requests/${id}/transition`, { to: "CANCELLED" });
      load();
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    }
  }
  const shown = rows.filter((r) => !dismissed.includes(r.request_a + r.request_b));
  if (shown.length === 0) return null;
  const words = (state: string, source: string) => `${state.toLowerCase().replace(/_/g, " ")}, ${source || "direct"}`;
  return (
    <div className="card desk">
      <h2>Possible double bookings ({shown.length})</h2>
      <p className="muted">The same guest has two bookings for about the same time and place. Cancel one if it is a mistake.</p>
      <PagedTable>
        <thead><tr><th>Pick-up</th><th>Where</th><th>First booking</th><th>Second booking</th><th></th></tr></thead>
        <tbody>
          {shown.map((r) => (
            <tr key={r.request_a + r.request_b}>
              <td>{r.pickup_at ? fmtDateTime(r.pickup_at) : "—"}</td>
              <td>{r.pickup_address}</td>
              <td>{r.request_a.slice(0, 8)} ({words(r.state_a, r.source_a)})</td>
              <td>{r.request_b.slice(0, 8)} ({words(r.state_b, r.source_b)})</td>
              <td className="row" style={{ gap: 6 }}>
                <button className="secondary" onClick={() => void cancel(r.request_b)}>Cancel the second</button>
                <button className="secondary" onClick={() => setDismissed([...dismissed, r.request_a + r.request_b])}>Both are real</button>
              </td>
            </tr>
          ))}
        </tbody>
      </PagedTable>
    </div>
  );
}

// DDPortugal DSP-07: jobs the business's own chauffeurs have not confirmed yet, overdue first.
type Awaiting = { assignment_id: string; booking_id: string; crew_member_id: string; assigned_at: string;
  start_at?: string; minutes_waiting: number; overdue: boolean };

function AwaitingChauffeur({ crewName }: { crewName: (id?: string) => string }) {
  const [rows, setRows] = useState<Awaiting[]>([]);
  useEffect(() => {
    const get = () => void api.get<Awaiting[]>("/v1/dispatch/unacknowledged").then(setRows).catch(() => setRows([]));
    get();
    const t = setInterval(get, 60_000);
    return () => clearInterval(t);
  }, []);
  if (rows.length === 0) return null;
  const late = rows.filter((r) => r.overdue).length;
  return (
    <div className="card desk">
      <h2>Waiting for the chauffeur to confirm ({rows.length}{late ? `, ${late} late` : ""})</h2>
      <PagedTable>
        <thead><tr><th>Chauffeur</th><th>Booking</th><th>Starts</th><th>Given</th><th></th></tr></thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.assignment_id}>
              <td>{crewName(r.crew_member_id)}</td>
              <td>{r.booking_id.slice(0, 8)}</td>
              <td>{r.start_at ? fmtDateTime(r.start_at) : "—"}</td>
              <td>{r.minutes_waiting} min ago</td>
              <td>{r.overdue ? <span className="badge" style={{ background: "#c0392b", color: "#fff" }}>Late — call them</span> : null}</td>
            </tr>
          ))}
        </tbody>
      </PagedTable>
    </div>
  );
}

function OpenRequests({ onPaid, onError }: { onPaid: () => void; onError: (m: string) => void }) {
  const [rows, setRows] = useState<OpenRequest[] | null>(null);
  const [links, setLinks] = useState<Record<string, { id: string; url: string; psp: string }>>({});
  const [busy, setBusy] = useState("");
  const [closing, setClosing] = useState("");

  async function load() {
    try {
      setRows(await api.get<OpenRequest[]>("/v1/requests/open"));
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    }
  }
  useEffect(() => {
    void load();
    const t = window.setInterval(load, 30000);
    return () => window.clearInterval(t);
  }, []);

  // Same idempotency key as New booking, so one quote has one payment link wherever it was made.
  async function paymentLink(r: OpenRequest) {
    if (!r.quote_id) return;
    setBusy(r.request_id);
    try {
      const i = await api.post<{ id: string; psp: string; hosted_url: string }>("/v1/payments/links",
        { quote_id: r.quote_id, mode: "FULL", idempotency_key: `pay-${r.quote_id}` });
      setLinks((prev) => ({ ...prev, [r.request_id]: { id: i.id, url: i.hosted_url, psp: i.psp } }));
      try { await navigator.clipboard.writeText(i.hosted_url); } catch { /* clipboard optional */ }
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy("");
    }
  }

  // An unpriced request: price it from the catalog (instant), or it goes to the human-quote queue.
  async function getPrice(r: OpenRequest) {
    setBusy(r.request_id);
    try {
      const resp = await apiFetch(`/v1/requests/${r.request_id}/quote`, { method: "POST" });
      if (resp.status === 202) onError("No instant price for this trip: it is waiting for a person to quote it.");
      else if (!resp.ok) throw new Error(`price: ${resp.status} ${await resp.text()}`);
      await load();
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy("");
    }
  }

  // Close a request nobody will book (spam, duplicate, the guest changed plans).
  async function close(r: OpenRequest) {
    setBusy(r.request_id);
    try {
      await api.post(`/v1/requests/${r.request_id}/transition`, { to: "CANCELLED" });
      setClosing("");
      await load();
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy("");
    }
  }

  async function testPayment(r: OpenRequest) {
    const l = links[r.request_id];
    if (!l) return;
    setBusy(r.request_id);
    try {
      await api.post(`/v1/payments/sandbox/${l.id}/capture`, {});
      await load();
      onPaid();
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy("");
    }
  }

  if (rows === null) return null;
  return (
    <div className="card desk" id="open-requests">
      <h2>Waiting for payment ({rows.length})</h2>
      <p className="muted">
        Requests from the website, chat and staff that are not booked yet. Price any without a price, send the
        guest the payment link, and close the ones nobody will book. Once a guest pays, the trip moves to
        Bookings to dispatch.
      </p>
      {rows.length === 0 && <p className="muted">No open requests.</p>}
      {rows.length > 0 && (
        <div style={{ overflowX: "auto" }}>
          <PagedTable>
            <thead><tr><th>Guest</th><th>Trip</th><th>Pickup time</th><th>Price</th><th>From</th><th>Payment</th></tr></thead>
            <tbody>
              {rows.map((r) => {
                const l = links[r.request_id];
                return (
                  <tr key={r.request_id}>
                    <td>
                      <strong>{r.client_name || "—"}</strong><br />
                      <span className="muted">{[r.phone, r.email].filter(Boolean).join(" · ")}</span>
                      {r.shared_contact_name !== undefined && (
                        <p className="warn" style={{ margin: "4px 0 0" }}>
                          ⚠ Same phone or e-mail as {r.shared_contact_name || "another client"}. Check it's the right guest;
                          merge in Clients if it's the same person.
                        </p>
                      )}
                    </td>
                    <td>{r.pickup_address || "—"}<br /><span className="muted">→ {r.dropoff_address || "—"}</span></td>
                    <td>{r.pickup_at ? fmtDateTime(r.pickup_at) : "—"}</td>
                    <td>{r.quote_id && r.total_minor !== undefined ? money(r.total_minor, r.currency) : <span className="muted">No price yet</span>}</td>
                    <td>{ORIGIN_LABEL[r.origin] ?? r.origin}<br /><span className="muted">{fmtDateTime(r.created_at)}</span></td>
                    <td>
                      {r.quote_id ? (
                        <>
                          <button disabled={busy === r.request_id} onClick={() => void paymentLink(r)}>Payment link</button>
                          {l?.psp === "sandbox" && (
                            <>{" "}<button className="secondary" disabled={busy === r.request_id}
                              onClick={() => void testPayment(r)}>Record test payment</button></>
                          )}
                          {l && (
                            <p className="muted" style={{ wordBreak: "break-all", margin: "6px 0 0" }}>
                              Payment link (copied): {l.url}
                            </p>
                          )}
                        </>
                      ) : (
                        <button disabled={busy === r.request_id} onClick={() => void getPrice(r)}>Get price</button>
                      )}
                      <div style={{ marginTop: 6 }}>
                        {closing === r.request_id ? (
                          <>
                            <span className="muted">Close this request? </span>
                            <button className="secondary small" disabled={busy === r.request_id} onClick={() => void close(r)}>Yes, close it</button>{" "}
                            <button className="secondary small" onClick={() => setClosing("")}>Keep</button>
                          </>
                        ) : (
                          <button className="secondary small" onClick={() => setClosing(r.request_id)}>Close</button>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </PagedTable>
        </div>
      )}
    </div>
  );
}

const BOOKINGS_PAGE = 200;
const BOOKINGS_MAX_PER_CALL = 1000; // the API's own cap on limit

/** The newest `want` bookings, in calls of at most BOOKINGS_MAX_PER_CALL, plus the total. */
async function loadBookings(want: number): Promise<{ rows: DeskBooking[]; total: number }> {
  const rows: DeskBooking[] = [];
  let total = 0;
  for (let offset = 0; offset < want; offset += BOOKINGS_MAX_PER_CALL) {
    const limit = Math.min(BOOKINGS_MAX_PER_CALL, want - offset);
    const resp = await apiFetch(`/v1/bookings?limit=${limit}&offset=${offset}`);
    if (!resp.ok) throw new Error(`bookings: ${resp.status} ${await resp.text()}`);
    const page = (await resp.json()) as DeskBooking[];
    total = Number(resp.headers.get("X-Total-Count") ?? rows.length + page.length);
    rows.push(...page);
    if (page.length < limit) break;
  }
  return { rows, total };
}

export default function Dispatch() {
  useBusinessCurrency(); // re-render once the business currency is known
  const [assignments, setAssignments] = useState<Assignment[]>([]);
  const [bookings, setBookings] = useState<DeskBooking[]>([]);
  // The bookings list is paged newest first (GET /v1/bookings, X-Total-Count): the board
  // shows the newest `shown` and offers older ones on request.
  const [shown, setShown] = useState(BOOKINGS_PAGE);
  const [totalBookings, setTotalBookings] = useState(0);
  const shownRef = useRef(shown); // timers and the live stream call an older refresh(); they read the window here
  shownRef.current = shown;
  const [pickCar, setPickCar] = useState<Record<string, string>>({});
  const [pickCrew, setPickCrew] = useState<Record<string, string>>({});
  const [pickPartner, setPickPartner] = useState<Record<string, string>>({});
  const [partners, setPartners] = useState<{ id: string; name: string; status: string }[]>([]);
  const [chauffeurLinks, setChauffeurLinks] = useState<Record<string, string>>({});
  const [events, setEvents] = useState<string[]>([]);
  const [error, setError] = useState("");
  const [fleet, setFleet] = useState<FleetResource[]>([]);
  const [crew, setCrew] = useState<CrewMember[]>([]);
  const [fKind, setFKind] = useState("sedan");
  const [fLabel, setFLabel] = useState("");
  const [cName, setCName] = useState("");
  const [cCerts, setCCerts] = useState("");
  // Phase 62: declared match capabilities.
  const [cLangs, setCLangs] = useState("");
  const [cStyles, setCStyles] = useState("");
  // Phase 22: scheduling — availability query across the fleet.
  const [availFrom, setAvailFrom] = useState("");
  const [availTo, setAvailTo] = useState("");
  const [avail, setAvail] = useState<Availability[] | null>(null);

  async function checkAvailability() {
    setError("");
    try {
      setAvail(await api.get<Availability[]>(
        `/v1/dispatch/availability?from=${encodeURIComponent(new Date(zonedInputToMs(availFrom)).toISOString())}` +
        `&to=${encodeURIComponent(new Date(zonedInputToMs(availTo)).toISOString())}`));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  async function refresh() {
    try {
      setAssignments(await api.get<Assignment[]>("/v1/dispatch/assignments"));
      const page = await loadBookings(shownRef.current);
      setBookings(page.rows);
      setTotalBookings(page.total);
      setPartners(await api.get<{ id: string; name: string; status: string }[]>("/v1/partners").catch(() => []));
      setFleet(await api.get<FleetResource[]>("/v1/dispatch/fleet"));
      setCrew(await api.get<CrewMember[]>("/v1/dispatch/crew"));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  // DDPortugal guest e-mails: the plate and the chauffeur's phone go to the guest with the chauffeur's details.
  async function setPlate(id: string, cur?: string) {
    const v = window.prompt("Licence plate (sent to the guest with the chauffeur's details):", cur ?? "");
    if (v === null) return;
    try { await api.put(`/v1/dispatch/fleet/${id}/plate`, { plate: v }); await refresh(); } catch (e) { setError(String(e)); }
  }
  async function setPhone(id: string, cur?: string) {
    const v = window.prompt("Chauffeur's phone, with country code (sent to the guest with the chauffeur's details):", cur ?? "+351 ");
    if (v === null) return;
    try { await api.put(`/v1/dispatch/crew/${id}/phone`, { phone: v.trim() === "+351" ? "" : v }); await refresh(); } catch (e) { setError(String(e)); }
  }

  // DDPortugal FLT-01: seats and features (dispatch warns when a booking does not fit the vehicle).
  async function setDetails(f: FleetResource) {
    const seats = window.prompt("Passenger seats in this vehicle (0 = not set):", String(f.capacity ?? 0));
    if (seats === null) return;
    const feats = window.prompt("Features, separated by commas (e.g. child seat, wifi, wheelchair access):", (f.features ?? []).join(", "));
    if (feats === null) return;
    const n = Number(seats.trim() || "0");
    if (!Number.isInteger(n) || n < 0) { setError("Seats must be a whole number."); return; }
    try {
      await api.put(`/v1/dispatch/fleet/${f.id}/details`, { capacity: n, features: feats.split(",").map((x) => x.trim()).filter(Boolean) });
      await refresh();
    } catch (e) { setError(String(e)); }
  }
  // DDPortugal DSP-02 / FLT-02: the chauffeur's e-mail for job e-mails, and the vehicles they may drive.
  const [crewEdit, setCrewEdit] = useState<{ id: string; email: string; vehicles: string[]; photo: string } | null>(null);
  async function saveCrewDetails() {
    if (!crewEdit) return;
    try {
      await api.put(`/v1/dispatch/crew/${crewEdit.id}/details`, { email: crewEdit.email.trim(), vehicle_ids: crewEdit.vehicles });
      await api.put(`/v1/dispatch/crew/${crewEdit.id}/photo`, { photo_url: crewEdit.photo.trim() });
      setCrewEdit(null);
      await refresh();
    } catch (e) { setError(String(e)); }
  }

  async function addFleet() {
    setError("");
    try {
      await api.post("/v1/dispatch/fleet", { kind: fKind.trim(), label: fLabel.trim() });
      setFLabel("");
      await refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  async function addCrew() {
    setError("");
    try {
      await api.post("/v1/dispatch/crew", {
        full_name: cName.trim(),
        certificates: cCerts.split(",").map((s) => s.trim()).filter(Boolean),
        languages: cLangs.split(",").map((s) => s.trim()).filter(Boolean),
        styles: cStyles.split(",").map((s) => s.trim()).filter(Boolean),
      });
      setCName(""); setCCerts(""); setCLangs(""); setCStyles("");
      await refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  // Vetting is its own step: a chauffeur is added unvetted and can't be assigned until staff mark them vetted.
  async function setVetted(c: CrewMember, vetted: boolean) {
    setError("");
    try {
      await api.put(`/v1/dispatch/crew/${c.id}/vetting`, { vetted });
      await refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  // Showing older bookings re-reads the board with the bigger window.
  const firstShown = useRef(true);
  useEffect(() => {
    if (firstShown.current) { firstShown.current = false; return; }
    refresh();
  }, [shown]);

  useEffect(() => {
    refresh();
    if (!getTenantId()) return;
    const es = dispatchStream(getTenantId());
    const onEvent = (e: MessageEvent) => {
      setEvents((prev) => [`${e.type}: ${e.data}`, ...prev].slice(0, 50));
      refresh();
    };
    es.addEventListener("booking", onEvent); // a newly confirmed booking to dispatch
    es.addEventListener("assignment", onEvent);
    es.addEventListener("trip_status", onEvent);
    es.addEventListener("geostamp", onEvent);
    return () => es.close();
  }, []);

  async function advance(a: Assignment, status: string) {
    await api.post(`/v1/dispatch/assignments/${a.id}/status`, { status });
    await refresh();
  }

  // Phase 25: mint the passenger's journey-tracking link (read-only token).
  const [trackLinks, setTrackLinks] = useState<Record<string, string>>({});
  async function clientLink(a: Assignment) {
    try {
      const r = await api.post<{ token: string; url: string }>(
        `/v1/dispatch/assignments/${a.id}/track-link`);
      const full = `${window.location.origin}${r.url}`;
      setTrackLinks((prev) => ({ ...prev, [a.id]: full }));
      try { await navigator.clipboard.writeText(full); } catch { /* clipboard optional */ }
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  // Assign a car and/or chauffeur to a confirmed booking.
  async function assignBooking(b: DeskBooking) {
    setError("");
    try {
      const made = await api.post<{ warnings?: string[] }>("/v1/dispatch/assignments", {
        booking_id: b.id,
        ...(pickCar[b.id] ? { fleet_resource_id: pickCar[b.id] } : {}),
        ...(pickCrew[b.id] ? { crew_member_id: pickCrew[b.id] } : {}),
        ...(pickPartner[b.id] ? { partner_id: pickPartner[b.id] } : {}),
      });
      if (made?.warnings?.length) setError(`Assigned, but please check: ${made.warnings.join("; ")}.`);
      await refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  // Hand the trip to LiveryOS: it books it with its own drivers and cars, and
  // reports back (assigned, invoiced and paid) through its events.
  const [sending, setSending] = useState("");
  async function sendToLiveryOS(b: DeskBooking) {
    if (!b.request_id || !b.item_id) return;
    setError("");
    setSending(b.id);
    try {
      await api.post(`/v1/requests/${b.request_id}/farm-in`, { item_id: b.item_id });
      await refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSending("");
    }
  }

  // The chauffeur's own trip page (signed link, no sign-in needed).
  async function chauffeurLink(a: Assignment) {
    try {
      const r = await api.get<{ token: string; url: string }>(`/v1/dispatch/assignments/${a.id}/chauffeur-link`);
      const full = `${window.location.origin}${r.url}`;
      setChauffeurLinks((prev) => ({ ...prev, [a.id]: full }));
      try { await navigator.clipboard.writeText(full); } catch { /* clipboard optional */ }
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  const carName = (id?: string) => fleet.find((f) => f.id === id)?.label ?? (id ? id.slice(0, 8) : "—");
  const crewName = (id?: string) => crew.find((c) => c.id === id)?.full_name ?? (id ? id.slice(0, 8) : "—");
  const bookingOf = (id: string) => bookings.find((b) => b.id === id);
  const waiting = bookings.filter((b) => !b.assignment_id && !b.liveryos);
  const handedOff = bookings.filter((b) => b.liveryos);
  const openHandOffs = handedOff.some((b) => b.liveryos?.status !== "settled");

  // LiveryOS reports back by webhook, not on this page's live stream: re-read
  // while a hand-off is still open.
  useEffect(() => {
    if (!openHandOffs) return;
    const t = window.setInterval(refresh, 10000);
    return () => window.clearInterval(t);
  }, [openHandOffs]);

  const next: Record<string, string> = {
    ASSIGNED: "EN_ROUTE_TO_PICKUP",
    EN_ROUTE_TO_PICKUP: "ARRIVED",
    ARRIVED: "PASSENGER_ON_BOARD",
    PASSENGER_ON_BOARD: "IN_TRIP",
    IN_TRIP: "COMPLETED_TRIP",
  };

  return (
    <div>
      <h1>Dispatch board</h1>
      <p><ExportCSV list="bookings" label="Export bookings (CSV)" /></p>
      <ServiceAlert />
      {error && <p className="error">{error}</p>}
      <PossibleDuplicates onError={setError} />
      <Tabs tabs={[
        { id: "requests", label: "Waiting for payment", content: (<>
            <OpenRequests onPaid={() => void refresh()} onError={setError} />
        </>) },
        { id: "dispatch", label: `To dispatch (${waiting.length})`, content: (<>
            <div className="card desk">
              <h2>Bookings to dispatch ({waiting.length})</h2>
              {waiting.length === 0 && <p className="muted">Every confirmed booking has a car or chauffeur.</p>}
              {waiting.length > 0 && (
                <PagedTable>
                  <thead><tr><th>Client</th><th>Trip</th><th>Pickup time</th><th>Total</th><th>Assign</th></tr></thead>
                  <tbody>
                    {waiting.map((b) => (
                      <tr key={b.id}>
                        <td><strong>{b.client_name || "—"}</strong><br /><span className="muted">{b.client_phone}</span><br />
                          <GuestEmails bookingID={b.id} onError={setError} /> <BookingMoney bookingID={b.id} onError={setError} />{" "}
                          <ChangeBooking bookingID={b.id} onError={setError} onSaved={() => void refresh()} />{" "}
                          <BookingAddons bookingID={b.id} onError={setError} /></td>
                        <td>{b.pickup_address}<br /><span className="muted">→ {b.dropoff_address}</span></td>
                        <td>{b.pickup_at ? fmtDateTime(b.pickup_at) : "—"}</td>
                        <td>{money(b.total_minor, b.currency)}</td>
                        <td>
                          <div className="row">
                            <select aria-label="Car" value={pickCar[b.id] ?? ""}
                              onChange={(e) => setPickCar((p) => ({ ...p, [b.id]: e.target.value }))}>
                              <option value="">Car…</option>
                              {fleet.filter((f) => f.active).map((f) => <option key={f.id} value={f.id}>{f.label}</option>)}
                            </select>
                            <select aria-label="Chauffeur" value={pickCrew[b.id] ?? ""}
                              onChange={(e) => setPickCrew((p) => ({ ...p, [b.id]: e.target.value }))}>
                              <option value="">Chauffeur…</option>
                              {crew.filter((c) => c.active && c.vetted).map((c) => <option key={c.id} value={c.id}>{c.full_name}</option>)}
                            </select>
                            <select aria-label="Partner" value={pickPartner[b.id] ?? ""}
                              onChange={(e) => setPickPartner((p) => ({ ...p, [b.id]: e.target.value }))}>
                              <option value="">or a partner…</option>
                              {partners.filter((x) => x.status === "VETTED").map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
                            </select>
                            <button onClick={() => assignBooking(b)} disabled={!pickCar[b.id] && !pickCrew[b.id] && !pickPartner[b.id]}>Assign</button>
                          </div>
                          <MatchPanel bookingID={b.id} onDone={refresh} onError={setError} />
                          {b.request_id && b.item_id && (
                            <button className="secondary" onClick={() => sendToLiveryOS(b)} disabled={sending === b.id}>
                              {sending === b.id ? "Sending…" : "Send to LiveryOS"}
                            </button>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </PagedTable>
              )}
              {totalBookings > bookings.length && (
                <p className="muted">
                  Showing the newest {bookings.length} of {totalBookings} bookings.{" "}
                  <button type="button" onClick={() => setShown((n) => n + BOOKINGS_PAGE)}>Show older bookings</button>
                </p>
              )}
            </div>
            <AwaitingChauffeur crewName={crewName} />
            {handedOff.length > 0 && (
              <div className="card liveryos">
                <h2>Handed to LiveryOS ({handedOff.length})</h2>
                <p className="muted">LiveryOS drives these with its own chauffeurs and cars, and reports back as it goes.</p>
                <PagedTable>
                  <thead><tr><th>Client</th><th>Trip</th><th>Client paid</th><th>LiveryOS price</th><th>Status</th><th>LiveryOS</th></tr></thead>
                  <tbody>
                    {handedOff.map((b) => {
                      const l = b.liveryos!;
                      return (
                        <tr key={b.id}>
                          <td><strong>{b.client_name || "—"}</strong><br /><span className="muted">{b.pickup_at ? fmtDateTime(b.pickup_at) : ""}</span></td>
                          <td>{b.pickup_address}<br /><span className="muted">→ {b.dropoff_address}</span></td>
                          <td>{money(b.total_minor, b.currency)}</td>
                          <td>{money(l.amount_minor, l.currency)}
                            {b.currency === l.currency && <><br /><span className="muted">margin {money(b.total_minor - l.amount_minor, l.currency)}</span></>}
                          </td>
                          <td><strong>{LIVERYOS_STATUS[l.status] ?? l.status}</strong>
                            {l.vehicle_plate && <><br /><span className="muted">car {l.vehicle_plate}</span></>}
                          </td>
                          <td><span className="muted">booking {l.booking_id}</span>
                            {l.invoice_id && <><br /><span className="muted">invoice {l.invoice_id}</span></>}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </PagedTable>
              </div>
            )}
        </>) },
        { id: "live", label: `Trips under way (${assignments.length})`, content: (<>
            <div className="row">
              <div style={{ flex: 2 }}>
                {assignments.length === 0 && <p className="muted">No active assignments.</p>}
                {assignments.map((a) => (
                  <div key={a.id} className="card">
                    <span className="badge">{a.status}</span>{" "}
                    <strong>{bookingOf(a.booking_id)?.client_name || `Booking ${a.booking_id.slice(0, 8)}`}</strong>
                    {bookingOf(a.booking_id)?.pickup_address && (
                      <span className="muted"> · {bookingOf(a.booking_id)?.pickup_address} → {bookingOf(a.booking_id)?.dropoff_address}</span>
                    )}
                    <p className="muted">
                      {a.partner_id
                        ? <>Partner {partners.find((x) => x.id === a.partner_id)?.name ?? a.partner_id.slice(0, 8)} · </>
                        : null}
                      Car {carName(a.fleet_resource_id)} · Chauffeur {crewName(a.crew_member_id)}
                      {a.start_at && a.end_at && (
                        <>
                          {" · "}{fmtDateTime(a.start_at)} – {fmtTime(a.end_at)}
                        </>
                      )}
                    </p>
                    {a.match_reasons && a.match_reasons.length > 0 && (
                      <p className="muted">
                        Match {a.match_score}: {a.match_reasons.join(" · ")}
                      </p>
                    )}
                    {next[a.status] && (
                      <button onClick={() => advance(a, next[a.status])}>
                        Advance → {next[a.status].replaceAll("_", " ").toLowerCase()}
                      </button>
                    )}{" "}
                    <button onClick={() => clientLink(a)}>Client link</button>{" "}
                    <button className="secondary" onClick={() => chauffeurLink(a)}>Chauffeur link</button>{" "}
                    <SoundtrackButton bookingID={a.booking_id} onError={setError} />
                    <GuestEmails bookingID={a.booking_id} onError={setError} />
                    <BookingMoney bookingID={a.booking_id} onError={setError} />
                    <ChangeBooking bookingID={a.booking_id} onError={setError} />
                    <BookingAddons bookingID={a.booking_id} onError={setError} />
                    <TripTimes assignmentID={a.id} onError={setError} />
                    <FollowFlight bookingID={a.booking_id} onError={setError} />
                    {!a.crew_member_id && (
                      <MatchPanel bookingID={a.booking_id} onDone={refresh} onError={setError} />
                    )}
                    {chauffeurLinks[a.id] && (
                      <p className="muted" style={{ wordBreak: "break-all" }}>
                        Chauffeur link (copied): {chauffeurLinks[a.id]}
                      </p>
                    )}
                    {trackLinks[a.id] && (
                      <p className="muted" style={{ wordBreak: "break-all" }}>
                        Tracking link (copied): {trackLinks[a.id]}
                      </p>
                    )}
                  </div>
                ))}
              </div>
              <div>
                <h2>Live feed</h2>
                <div className="card">
                  {events.length === 0 && <p className="muted">Waiting for events…</p>}
                  {events.map((e, i) => <div key={i} className="board-event">{e}</div>)}
                </div>
              </div>
            </div>
        </>) },
        { id: "emails", label: "E-mails to follow up", content: (<>
            <EmailFollowUps />
            <p className="muted">Guest e-mails from the last 7 days that did not reach anyone are listed here.</p>
          </>) },
        { id: "fleet", label: "Fleet and crew", content: (<>
            <div className="card">
              <h2>Fleet availability</h2>
              <div className="row">
                <input aria-label="Available from" type="datetime-local" value={availFrom} onChange={(e) => setAvailFrom(e.target.value)} />
                <input aria-label="Available until" type="datetime-local" value={availTo} onChange={(e) => setAvailTo(e.target.value)} />
                <button onClick={checkAvailability} disabled={!availFrom || !availTo}>Check</button>
              </div>
              {avail && (
                avail.length === 0 ? <p className="muted">No active fleet resources.</p> : (
                  <PagedTable>
                    <thead><tr><th>Resource</th><th>Status</th><th>Busy windows (turnaround-padded)</th></tr></thead>
                    <tbody>
                      {avail.map((r) => (
                        <tr key={r.fleet_resource_id}>
                          <td>{r.label || r.fleet_resource_id.slice(0, 8)}</td>
                          <td>{r.free ? "free" : "busy"}</td>
                          <td>{r.busy.map((b) =>
                            `${fmtDateTime(b.start_at)} – ${fmtTime(b.end_at)}`
                          ).join("; ") || "—"}</td>
                        </tr>
                      ))}
                    </tbody>
                  </PagedTable>
                )
              )}
            </div>
            <div className="card">
              <h2>Fleet &amp; crew</h2>
              <div className="row">
                <div style={{ flex: 1 }}>
                  <h3 style={{ margin: "0 0 6px" }}>Fleet ({fleet.length})</h3>
                  {fleet.map((f) => (
                    <p key={f.id} className="muted" style={{ margin: "2px 0" }}>
                      <strong>{f.label}</strong> · {f.kind}{!f.active && " · inactive"}
                      {" · "}{f.plate ? <>plate {f.plate} </> : <>no plate </>}
                      <button className="secondary small" onClick={() => void setPlate(f.id, f.plate)}>Set plate</button>
                      {" · "}{f.capacity ? `${f.capacity} seats` : "seats not set"}
                      {f.features?.length ? ` · ${f.features.join(", ")}` : ""}{" "}
                      <button className="secondary small" onClick={() => void setDetails(f)}>Seats &amp; features</button>
                    </p>
                  ))}
                  <div className="row">
                    <select aria-label="Vehicle type" value={fKind} onChange={(e) => setFKind(e.target.value)}>
                      <option value="sedan">sedan</option>
                      <option value="suv">suv</option>
                      <option value="van">van</option>
                      <option value="minibus">minibus</option>
                      <option value="coach">coach</option>
                    </select>
                    <input placeholder="Label (e.g. Mercedes E · 12-AB-34)" value={fLabel}
                      onChange={(e) => setFLabel(e.target.value)} />
                    <button onClick={addFleet} disabled={!fLabel.trim()}>Add vehicle</button>
                  </div>
                </div>
                <div style={{ flex: 1 }}>
                  <h3 style={{ margin: "0 0 6px" }}>Crew ({crew.length})</h3>
                  {crew.map((c) => (
                    <p key={c.id} className="muted" style={{ margin: "2px 0" }}>
                      <strong>{c.full_name}</strong>
                      {c.certificates?.length > 0 && ` · ${c.certificates.join(", ")}`}
                      {c.languages?.length ? ` · speaks ${c.languages.join(", ")}` : ""}
                      {c.styles?.length ? ` · ${c.styles.join("/")} style` : ""}
                      {!c.active && " · inactive"}
                      {" · "}{c.phone || "no phone"}{" "}
                      <button className="secondary small" onClick={() => void setPhone(c.id, c.phone)}>Set phone</button>
                      {" · "}{c.email || "no e-mail"}
                      {" · "}{c.vehicle_ids?.length ? `drives ${fleet.filter((f) => c.vehicle_ids!.includes(f.id)).map((f) => f.label).join(", ")}` : "drives any vehicle"}{" "}
                      <button className="secondary small" onClick={() => setCrewEdit({ id: c.id, email: c.email ?? "", vehicles: c.vehicle_ids ?? [], photo: c.photo_url ?? "" })}>E-mail, photo &amp; vehicles</button>
                      {" · "}
                      {c.vetted
                        ? <>Vetted <button className="secondary" onClick={() => setVetted(c, false)}>Remove vetting</button></>
                        : <>Not vetted <button onClick={() => setVetted(c, true)}>Mark vetted</button></>}
                    </p>
                  ))}
                  {crewEdit && (
                    <div className="card" role="group" aria-label="Chauffeur e-mail and vehicles">
                      <label>Job e-mails go to{" "}
                        <input type="email" value={crewEdit.email} placeholder="name@example.com"
                          onChange={(e) => setCrewEdit({ ...crewEdit, email: e.target.value })} />
                      </label>
                      <p className="muted" style={{ margin: "6px 0" }}>Photo for the guest's "chauffeur assigned" e-mail (PNG or JPEG, up to 2 MB):</p>
                      <ImageUpload label="Photo" url={crewEdit.photo} onChange={(u) => setCrewEdit({ ...crewEdit, photo: u })} onError={setError} />
                      <p className="muted" style={{ margin: "6px 0" }}>Vehicles this chauffeur may drive (none ticked = any):</p>
                      {fleet.filter((f) => !f.partner_id).map((f) => (
                        <label key={f.id} style={{ display: "block" }}>
                          <input type="checkbox" checked={crewEdit.vehicles.includes(f.id)}
                            onChange={(e) => setCrewEdit({ ...crewEdit, vehicles: e.target.checked ? [...crewEdit.vehicles, f.id] : crewEdit.vehicles.filter((x) => x !== f.id) })} />
                          {" "}{f.label}
                        </label>
                      ))}
                      <div className="row">
                        <button onClick={() => void saveCrewDetails()}>Save</button>
                        <button className="secondary" onClick={() => setCrewEdit(null)}>Cancel</button>
                      </div>
                    </div>
                  )}
                  <div className="row">
                    <input placeholder="Full name" value={cName}
                      onChange={(e) => setCName(e.target.value)} />
                    <input placeholder="Certificates (comma-sep, optional)" value={cCerts}
                      onChange={(e) => setCCerts(e.target.value)} />
                  </div>
                  <div className="row">
                    <input placeholder="Languages (fr, en — optional)" value={cLangs}
                      onChange={(e) => setCLangs(e.target.value)} />
                    <input placeholder="Styles (quiet, light, chatty)" value={cStyles}
                      onChange={(e) => setCStyles(e.target.value)} />
                    <button onClick={addCrew} disabled={!cName.trim()}>Add crew</button>
                  </div>
                </div>
              </div>
            </div>
        </>) },
      ]} />
    </div>
  );
}

// Phase 59: operator soundscape panel — preview the rider's composed track
// or regenerate it after a preference change. Provenance is explicit:
// provider named when AI-composed, curated fallback labeled when degraded.
type SoundscapeView = {
  status: string;
  title?: string;
  genre?: string;
  provider?: string;
  ai_composed: boolean;
  detail?: string;
  fallback_id?: string;
  has_audio: boolean;
};

function SoundtrackButton({ bookingID, onError }: { bookingID: string; onError: (m: string) => void }) {
  const [open, setOpen] = useState(false);
  const [view, setView] = useState<SoundscapeView | null>(null);
  const [audioURL, setAudioURL] = useState("");
  const [busy, setBusy] = useState(false);

  async function load() {
    try {
      const r = await api.get<{ soundscape: SoundscapeView; audio_url: string }>(
        `/v1/bookings/${bookingID}/soundscape`);
      setView(r.soundscape);
      setAudioURL(r.audio_url);
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    }
  }

  async function toggle() {
    if (!open) await load();
    setOpen(!open);
  }

  async function regenerate() {
    setBusy(true);
    try {
      await api.post(`/v1/bookings/${bookingID}/soundscape`, {});
      await load();
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <button onClick={toggle}>Soundtrack</button>
      {open && view && (
        <div className="card" style={{ marginTop: 8 }}>
          {view.status === "RENDERED" ? (
            <>
              <p style={{ margin: "0 0 6px" }}>
                <strong>{view.title || "Signature Ride"}</strong>
                {view.genre ? ` — ${view.genre}` : ""}
                {" · "}
                <span className="badge">AI-composed{view.provider ? ` · ${view.provider}` : ""}</span>
              </p>
              {audioURL && <audio controls preload="none" src={audioURL} style={{ width: "100%" }} />}
            </>
          ) : view.status === "DEGRADED" ? (
            <p className="muted" style={{ margin: 0 }}>
              Degraded — {view.detail || "provider unavailable"}; fallback {view.fallback_id || "curated playlist"}.
            </p>
          ) : (
            <p className="muted" style={{ margin: 0 }}>Status: {view.status}</p>
          )}
          <button onClick={regenerate} disabled={busy} style={{ marginTop: 6 }}>
            {busy ? "Rendering…" : "Regenerate"}
          </button>
        </div>
      )}
    </>
  );
}

// Phase 62: chauffeur matching — ranked, explained candidates from the
// rider's own signals (favorites, language, conversation style, prior
// trips). Every score ships its reasons; no opaque rankings.
type ScoredCrew = {
  crew: { id: string; full_name: string };
  score: number;
  reasons: string[];
};

function MatchPanel({ bookingID, onDone, onError }: {
  bookingID: string;
  onDone: () => Promise<void>;
  onError: (m: string) => void;
}) {
  const [candidates, setCandidates] = useState<ScoredCrew[] | null>(null);
  const [busy, setBusy] = useState(false);

  async function suggest() {
    onError("");
    try {
      const r = await api.get<{ candidates: ScoredCrew[] }>(
        `/v1/bookings/${bookingID}/crew-suggestions`);
      setCandidates(r.candidates ?? []);
    } catch (e) { onError(e instanceof Error ? e.message : String(e)); }
  }

  async function assignTop() {
    setBusy(true); onError("");
    try {
      await api.post(`/v1/bookings/${bookingID}/assign-matched`, {});
      setCandidates(null);
      await onDone();
    } catch (e) { onError(e instanceof Error ? e.message : String(e)); }
    finally { setBusy(false); }
  }

  return (
    <span style={{ marginLeft: 8 }}>
      {!candidates && <button className="secondary" onClick={suggest}>Match chauffeur</button>}
      {candidates && (
        <div style={{ marginTop: 8 }}>
          {candidates.length === 0 && <p className="muted">No available chauffeurs.</p>}
          {candidates.map((c, i) => (
            <p key={c.crew.id} className="muted" style={{ margin: "2px 0" }}>
              {i + 1}. <strong>{c.crew.full_name}</strong> — {c.score} pts
              <br /><span style={{ fontSize: "0.9em" }}>{c.reasons.join(" · ")}</span>
            </p>
          ))}
          {candidates.length > 0 && (
            <button onClick={assignTop} disabled={busy}>
              Assign top match ({candidates[0].crew.full_name})
            </button>
          )}
        </div>
      )}
    </span>
  );
}
