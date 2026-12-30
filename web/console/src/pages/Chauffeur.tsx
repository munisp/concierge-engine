import { useCallback, useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { fmtDateTime, fmtTime, setBusinessZone } from "../time";
import { PHOTO_TONES, shrinkPhoto } from "../photoSong";

// Chauffeur app v1 (PWA): magic-link trip view. The token IS the credential
// (HMAC-signed, carries tenant+assignment) — no login, no tenant header.

type TripView = {
  time_zone?: string;
  acknowledged?: boolean;
  assignment_id: string;
  status: string;
  allowed_next: string[];
  pickup_address: string;
  dropoff_address?: string;
  pickup_at: number;
  passengers: number;
  vehicle_class?: string;
  client_name: string;
  notes?: string;
  preferences?: Record<string, string>; // Phase 58 rider comfort block
  prep_tasks?: string[]; // Phase 60 pre-pickup checklist
  journey?: { // Phase 61 flight-to-curb context
    flight_number: string;
    flight_status: string;
    delay_minutes?: number;
    eta?: string;
    adjusted_pickup?: string;
  };
};

const PREF_LABELS: Record<string, string> = {
  "ride.mode": "Mode",
  "ride.music": "Music",
  "ride.music_volume": "Volume",
  "ride.temperature_c": "Temperature",
  "ride.conversation": "Conversation",
  "ride.route": "Route",
  "ride.seat": "Seat",
  "ride.child_seat": "Child seat",
  "ride.luggage": "Luggage",
  "access.mobility": "Mobility",
  "comms.language": "Language",
};

function prefText(key: string, value: string): string {
  return key === "ride.temperature_c" ? `${value}°C` : value.replace(/_/g, " ");
}

const STATUS_LABELS: Record<string, string> = {
  EN_ROUTE_TO_PICKUP: "En route to pickup",
  ARRIVED: "Arrived",
  PASSENGER_ON_BOARD: "Passenger on board",
  IN_TRIP: "Start trip",
  COMPLETED_TRIP: "Complete trip",
  NO_SHOW: "No-show",
  CANCELLED_TRIP: "Cancel trip",
};

async function tokenCall<T>(method: string, path: string, body?: unknown): Promise<T> {
  const resp = await fetch(path, {
    method,
    headers: { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!resp.ok) throw new Error(`${resp.status}: ${(await resp.text()).slice(0, 200)}`);
  return (await resp.json()) as T;
}

// Plain words for the trip's status (the chauffeur never sees the system's codes).
const TRIP_STATUS: Record<string, string> = {
  ASSIGNED: "Assigned to you", ACKNOWLEDGED: "Confirmed by you", EN_ROUTE_TO_PICKUP: "On the way to the pick-up",
  ARRIVED: "At the pick-up", PASSENGER_ON_BOARD: "Guest on board", IN_TRIP: "Driving to the drop-off",
  COMPLETED_TRIP: "Trip finished", CANCELLED_TRIP: "Trip cancelled", NO_SHOW: "Guest did not show",
};

export default function Chauffeur() {
  const [params] = useSearchParams();
  const token = params.get("token") ?? "";
  const [trip, setTrip] = useState<TripView | null>(null);
  const [error, setError] = useState("");
  const [geoMsg, setGeoMsg] = useState("");
  // Live sharing: while on, the car's position goes to the passenger's map
  // every few seconds. It starts by itself when the chauffeur sets off and
  // stops when the trip ends.
  const [live, setLive] = useState(false);
  const [lastSent, setLastSent] = useState<number | null>(null);

  const load = useCallback(async () => {
    try {
      const t = await tokenCall<TripView>("GET", `/v1/trips/${token}`);
      setBusinessZone(t.time_zone);
      setTrip(t);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "failed to load trip");
    }
  }, [token]);

  useEffect(() => {
    if (token) void load();
  }, [token, load]);

  // One status change at a time: on a slow connection a second tap used to send the same change twice, and the
  // refusal (409, the trip had already moved on) surfaced as an uncaught error. Now the buttons wait, and a
  // refusal just reloads the trip and says so.
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  // DDPortugal DSP-07: the chauffeur confirms they have the job.
  async function acknowledge() {
    if (busy) return;
    setBusy(true);
    try {
      await tokenCall("POST", `/v1/trips/${token}/acknowledge`);
      setNotice("Thanks — the office can see you have this job.");
    } catch (e) {
      setNotice(`Couldn't confirm the job: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      await load();
      setBusy(false);
    }
  }
  async function advance(status: string) {
    if (busy) return;
    setBusy(true);
    setNotice("");
    try {
      await tokenCall("POST", `/v1/trips/${token}/status`, { status });
      if (status === "EN_ROUTE_TO_PICKUP") setLive(true);
      if (["COMPLETED_TRIP", "CANCELLED_TRIP", "NO_SHOW"].includes(status)) setLive(false);
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      setNotice(msg.startsWith("409") ? "The trip had already moved on; here is where it is now." : `Couldn't update the trip: ${msg}`);
    } finally {
      await load();
      setBusy(false);
    }
  }

  useEffect(() => {
    if (!live || !token) return;
    if (!navigator.geolocation) {
      setGeoMsg("This phone can't share its location");
      setLive(false);
      return;
    }
    const send = () =>
      navigator.geolocation.getCurrentPosition(
        async (pos) => {
          try {
            await tokenCall("POST", `/v1/trips/${token}/geostamps`, {
              kind: "PING", lat: pos.coords.latitude, lng: pos.coords.longitude, accuracy_m: pos.coords.accuracy,
            });
            setLastSent(Date.now());
            setGeoMsg("");
          } catch {
            setGeoMsg("Couldn't send the location; trying again");
          }
        },
        () => { setGeoMsg("Location permission denied"); setLive(false); },
        { enableHighAccuracy: true, maximumAge: 2000, timeout: 10000 },
      );
    send();
    const t = setInterval(send, 5000);
    return () => clearInterval(t);
  }, [live, token]);

  function shareLocation() {
    if (!navigator.geolocation) {
      setGeoMsg("geolocation unavailable");
      return;
    }
    navigator.geolocation.getCurrentPosition(
      async (pos) => {
        await tokenCall("POST", `/v1/trips/${token}/geostamps`, {
          kind: "PING",
          lat: pos.coords.latitude,
          lng: pos.coords.longitude,
          accuracy_m: pos.coords.accuracy,
        });
        setGeoMsg("location shared");
      },
      () => setGeoMsg("location permission denied"),
      { enableHighAccuracy: true }
    );
  }

  if (!token) return <p className="muted">Missing trip token.</p>;
  if (error) return <p className="error">Trip unavailable: {error}</p>;
  if (!trip) return <p className="muted">Loading trip…</p>;

  return (
    <section className="card" style={{ maxWidth: 480 }}>
      <h2>Trip</h2>
      <dl>
        <dt>Guest</dt>
        <dd>{trip.client_name}</dd>
        <dt>Pickup</dt>
        <dd>
          {trip.pickup_address}
          {trip.pickup_at > 0 && (
            <> · {fmtDateTime(trip.pickup_at)}</>
          )}
        </dd>
        {trip.dropoff_address && (
          <>
            <dt>Dropoff</dt>
            <dd>{trip.dropoff_address}</dd>
          </>
        )}
        <dt>Passengers</dt>
        <dd>
          {trip.passengers}
          {trip.vehicle_class ? ` · ${trip.vehicle_class}` : ""}
        </dd>
        {trip.notes && (
          <>
            <dt>Notes</dt>
            <dd>{trip.notes}</dd>
          </>
        )}
        {trip.preferences && Object.keys(trip.preferences).length > 0 && (
          <>
            <dt>Rider preferences</dt>
            <dd>
              {Object.entries(trip.preferences).map(([k, v]) => (
                <span key={k} className="chip" style={{ marginRight: 6 }}>
                  {(PREF_LABELS[k] ?? k) + ": " + prefText(k, v)}
                </span>
              ))}
            </dd>
          </>
        )}
        {trip.journey && (
          <>
            <dt>Journey</dt>
            <dd>
              <strong>{trip.journey.flight_number}</strong>{" "}
              {trip.journey.flight_status}
              {trip.journey.delay_minutes ? ` (+${trip.journey.delay_minutes} min)` : ""}
              {trip.journey.eta && (
                <div className="muted">Lands {fmtTime(trip.journey.eta)}</div>
              )}
              {trip.journey.adjusted_pickup && (
                <div className="muted">
                  Pickup adjusted to {fmtTime(trip.journey.adjusted_pickup)}
                  {" "}— delay cascaded automatically
                </div>
              )}
            </dd>
          </>
        )}
        {trip.prep_tasks && trip.prep_tasks.length > 0 && (
          <>
            <dt>Prep before pickup</dt>
            <dd>
              <ul style={{ margin: "4px 0", paddingLeft: 18 }}>
                {trip.prep_tasks.map((task) => (
                  <li key={task}>{task}</li>
                ))}
              </ul>
            </dd>
          </>
        )}
        <dt>Status</dt>
        <dd>
          <strong>{TRIP_STATUS[trip.status] ?? trip.status.toLowerCase().replace(/_/g, " ")}</strong>
        </dd>
      </dl>
      {trip.acknowledged === false && (
        <div className="card" style={{ marginBottom: 8 }}>
          <p><strong>New job for you.</strong> Please confirm you have it, so the office knows it is covered.</p>
          <button onClick={() => void acknowledge()} disabled={busy}>I have this job</button>
        </div>
      )}
      <div className="row" style={{ flexWrap: "wrap", gap: 8 }}>
        {trip.allowed_next.map((s) => (
          <button key={s} onClick={() => void advance(s)} disabled={busy}>
            {STATUS_LABELS[s] ?? s}
          </button>
        ))}
      </div>
      {notice && <p className="muted" role="status">{notice}</p>}
      <div className="row" style={{ marginTop: 12, gap: 10, flexWrap: "wrap", alignItems: "center" }}>
        {live ? (
          <button className="secondary" onClick={() => setLive(false)}>Stop sharing location</button>
        ) : (
          <button className="secondary" onClick={() => setLive(true)}>Share my location live</button>
        )}
        <button className="secondary" onClick={shareLocation}>Send once</button>
        {live && <span className="badge badge-good">Live: the guest sees your car{lastSent ? ` · sent ${Math.round((Date.now() - lastSent) / 1000)}s ago` : ""}</span>}
        {geoMsg && <span className="muted">{geoMsg}</span>}
      </div>
      <TripReportCard token={token} />
      <PhotoSongCard token={token} />
    </section>
  );
}

// DDPortugal DSP-08: the chauffeur tells the office about a problem on the trip, and the distance driven.
function TripReportCard({ token }: { token: string }) {
  const [kinds, setKinds] = useState<{ key: string; label: string }[]>([]);
  const [kind, setKind] = useState("");
  const [note, setNote] = useState("");
  const [km, setKm] = useState("");
  const [msg, setMsg] = useState("");
  useEffect(() => { tokenCall<{ key: string; label: string }[]>("GET", `/v1/trips/${token}/report-kinds`).then(setKinds).catch(() => {}); }, [token]);
  async function send(body: { kind: string; value: string; note?: string }, done: string) {
    try { await tokenCall("POST", `/v1/trips/${token}/report`, body); setMsg(done); setNote(""); setKind(""); setKm(""); }
    catch (e) { const m = String(e).match(/"message":"([^"]+)"/); setMsg(m ? m[1].replace(/^validation: /, "") : String(e)); }
  }
  if (kinds.length === 0) return null;
  return (
    <div className="card" style={{ marginTop: 12 }}>
      <strong>Tell the office</strong>
      <div className="row" style={{ gap: 6, flexWrap: "wrap", marginTop: 6 }}>
        <select value={kind} onChange={(e) => setKind(e.target.value)} aria-label="Problem">
          <option value="">A problem on this trip…</option>
          {kinds.map((k) => <option key={k.key} value={k.key}>{k.label}</option>)}
        </select>
        <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="What happened (optional)" maxLength={500} />
        <button className="secondary" disabled={!kind} onClick={() => void send({ kind: "exception", value: kind, note }, "Sent to the office.")}>Send</button>
      </div>
      <div className="row" style={{ gap: 6, marginTop: 6 }}>
        <input inputMode="decimal" value={km} onChange={(e) => setKm(e.target.value)} placeholder="Distance driven (km)" style={{ width: 170 }} />
        <button className="secondary" disabled={!km} onClick={() => void send({ kind: "distance", value: km.replace(",", ".") }, "Distance saved.")}>Save distance</button>
      </div>
      {msg && <p className="muted" role="status">{msg}</p>}
    </div>
  );
}

// 2026-12-16: the chauffeur can take the photo for a "song about me" — only after asking the rider. The rider
// picks the tone; the song plays on the rider's tracking page.
function PhotoSongCard({ token }: { token: string }) {
  const [agreed, setAgreed] = useState(false);
  const [tone, setTone] = useState<"hype" | "roast">("hype");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");
  const fileRef = useRef<HTMLInputElement>(null);

  async function send(file: File | undefined) {
    if (!file) return;
    setBusy(true);
    setErr("");
    setMsg("");
    try {
      const image_base64 = await shrinkPhoto(file);
      await tokenCall("POST", `/v1/trips/${token}/soundscape/photo`, { tone, image_base64, rider_agreed: agreed });
      setMsg("Photo sent. The song will be ready on the guest's tracking page in a minute or two.");
      setAgreed(false);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "could not send the photo");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div style={{ marginTop: 16, borderTop: "1px solid var(--border, #ddd)", paddingTop: 12 }}>
      <h3 style={{ marginTop: 0 }}>📸 A song about the guest</h3>
      <p className="muted" style={{ marginTop: 0 }}>
        Ask first. Take a photo only if the guest says yes, and let them pick the style.
      </p>
      <label style={{ display: "flex", gap: 8, alignItems: "center", marginBottom: 8 }}>
        <input type="checkbox" checked={agreed} onChange={(e) => setAgreed(e.target.checked)} />
        The guest agreed to a photo for their song
      </label>
      <div className="row" role="group" aria-label="Song tone" style={{ gap: 6, flexWrap: "wrap", marginBottom: 8 }}>
        {PHOTO_TONES.map((t) => (
          <button
            key={t.tone}
            className={tone === t.tone ? "small" : "small secondary"}
            aria-pressed={tone === t.tone}
            title={t.hint}
            onClick={() => setTone(t.tone)}
          >
            {tone === t.tone ? `✓ ${t.label}` : t.label}
          </button>
        ))}
      </div>
      <button className="small" disabled={!agreed || busy} onClick={() => fileRef.current?.click()}>
        {busy ? "Sending…" : "Take the photo"}
      </button>
      <input
        ref={fileRef}
        type="file"
        accept="image/*"
        capture="environment"
        hidden
        aria-label="Guest photo"
        onChange={(e) => {
          void send(e.target.files?.[0]);
          e.target.value = "";
        }}
      />
      {msg && <p className="muted" role="status">{msg}</p>}
      {err && <p className="error">{err}</p>}
    </div>
  );
}
