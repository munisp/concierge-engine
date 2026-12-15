import { useCallback, useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";

// Chauffeur app v1 (PWA): magic-link trip view. The token IS the credential
// (HMAC-signed, carries tenant+assignment) — no login, no tenant header.

type TripView = {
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
      setTrip(await tokenCall<TripView>("GET", `/v1/trips/${token}`));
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
            <> · {new Date(trip.pickup_at * 1000).toLocaleString()}</>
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
                <div className="muted">Lands {new Date(trip.journey.eta).toLocaleTimeString()}</div>
              )}
              {trip.journey.adjusted_pickup && (
                <div className="muted">
                  Pickup adjusted to {new Date(trip.journey.adjusted_pickup).toLocaleTimeString()}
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
          <strong>{trip.status}</strong>
        </dd>
      </dl>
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
    </section>
  );
}
