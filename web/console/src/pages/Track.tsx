import { useCallback, useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import LiveMap, { type LatLng } from "../components/LiveMap";
import { fmtDateTime, fmtTime, setBusinessZone } from "../time";
import { PHOTO_TONES, shrinkPhoto } from "../photoSong";

// Client journey tracking (Phase 25): the passenger's live view of their own
// trip. The token IS the credential (HMAC-signed, carries tenant+assignment)
// — no login, no tenant header. Read-only: a track token can never advance
// status or stamp positions (the server rejects it at parse time).

type TrackPosition = { lat: number; lng: number; kind: string; at: string };

type TrackView = {
  time_zone?: string;
  expired?: boolean;
  expires_at?: string;
  assignment_id: string;
  status: string;
  pickup_address: string;
  dropoff_address?: string;
  pickup_at: number;
  vehicle_class?: string;
  vehicle_label?: string;
  driver_name?: string;
  window_start?: string;
  window_end?: string;
  position?: TrackPosition;
  // Phase 35 (A11): review deep link + already-reviewed flag.
  review_url?: string;
  review_submitted?: boolean;
  // Phase 62: the rider's mark on this chauffeur (favorite / blocked).
  crew_member_id?: string;
  chauffeur_link?: string;
  // Live map: where the car is going, how far it still is (straight line),
  // and the drive time only when a routing engine measured it.
  pickup_point?: LatLng;
  distance_km?: number;
  eta_minutes?: number;
};

const STEPS = [
  "ASSIGNED",
  "EN_ROUTE_TO_PICKUP",
  "ARRIVED",
  "PASSENGER_ON_BOARD",
  "IN_TRIP",
  "COMPLETED_TRIP",
];

const STEP_LABELS: Record<string, string> = {
  ASSIGNED: "Chauffeur assigned",
  EN_ROUTE_TO_PICKUP: "On the way to you",
  ARRIVED: "Arrived at pickup",
  PASSENGER_ON_BOARD: "You're on board",
  IN_TRIP: "Journey in progress",
  COMPLETED_TRIP: "Journey complete",
  CANCELLED_TRIP: "Cancelled",
  NO_SHOW: "No-show",
};

async function tokenCall<T>(method: string, path: string, body?: unknown): Promise<T> {
  const resp = await fetch(path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!resp.ok) throw new Error(`${resp.status}: ${(await resp.text()).slice(0, 200)}`);
  return (await resp.json()) as T;
}

// ReviewForm (Phase 27): after a completed trip the passenger rates it here.
// The track token authenticates the review — no login. Publishing is
// opt-in: without the consent checkbox the review is private feedback only.
function ReviewForm({ token, submitted }: { token: string; submitted?: boolean }) {
  const [rating, setRating] = useState(0);
  const [text, setText] = useState("");
  const [consent, setConsent] = useState(false);
  const [msg, setMsg] = useState("");
  const submit = async () => {
    try {
      await tokenCall("POST", `/v1/track/${token}/review`, {
        rating, text, publish_consent: consent,
      });
      setMsg("Thank you — your feedback is on file.");
    } catch (e) {
      setMsg(e instanceof Error ? e.message : "failed to submit");
    }
  };
  if (msg) return <p className="muted">{msg}</p>;
  if (submitted) return <p className="muted">Thank you — your review is already on file for this trip.</p>;
  return (
    <div className="card" id="review">
      <h2>How was your journey?</h2>
      <div className="row" style={{ gap: 6 }}>
        {[1, 2, 3, 4, 5].map((n) => (
          <button key={n} onClick={() => setRating(n)}
            style={{ fontSize: 20, opacity: rating >= n ? 1 : 0.3 }}>
            ★
          </button>
        ))}
      </div>
      <textarea rows={2} style={{ width: "100%", marginTop: 8 }}
        placeholder="One sentence we can learn from (optional)"
        value={text} onChange={(e) => setText(e.target.value)} />
      <label style={{ display: "block", margin: "8px 0" }}>
        <input type="checkbox" checked={consent} onChange={(e) => setConsent(e.target.checked)} />
        {" "}You may show my rating on the company's public page
      </label>
      <button disabled={rating === 0} onClick={() => void submit()}>Submit review</button>
    </div>
  );
}

function age(at: string): string {
  const secs = Math.max(0, Math.floor((Date.now() - new Date(at).getTime()) / 1000));
  if (secs < 60) return `${secs}s ago`;
  return `${Math.floor(secs / 60)}m ago`;
}

export default function Track() {
  const [params] = useSearchParams();
  const token = params.get("token") ?? "";
  const [view, setView] = useState<TrackView | null>(null);
  const [error, setError] = useState("");
  // The car's path while this page is open: each new position the poll
  // brings is added (the last 60 kept).
  const [trail, setTrail] = useState<LatLng[]>([]);

  const load = useCallback(async () => {
    try {
      const v = await tokenCall<TrackView>("GET", `/v1/track/${token}`);
      setBusinessZone(v.time_zone);
      setView(v);
      if (v.position) {
        const p = { lat: v.position.lat, lng: v.position.lng };
        setTrail((t) => {
          const last = t[t.length - 1];
          return last && last.lat === p.lat && last.lng === p.lng ? t : [...t, p].slice(-60);
        });
      }
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "failed to load journey");
    }
  }, [token]);

  // Poll every 5s — the server view is cheap (one assignment + latest stamp).
  useEffect(() => {
    if (!token) return;
    void load();
    const t = setInterval(() => void load(), 5000);
    return () => clearInterval(t);
  }, [token, load]);

  if (!token) return <div><h1>Track your journey</h1><p className="error">No tracking token in this link.</p></div>;

  const cancelled = view?.status === "CANCELLED_TRIP" || view?.status === "NO_SHOW";
  const stepIdx = view ? STEPS.indexOf(view.status) : -1;

  return (
    <div>
      <h1>Track your journey</h1>
      {error && <p className="error">{error}</p>}
      {!view && !error && <p className="muted">Loading…</p>}
      {view?.expired && (
        <div className="card"><h2>This tracking link has expired</h2>
          <p className="muted">The trip is over, so its details are no longer shown here. Contact the business if you need anything about it.</p></div>
      )}
      {view && !view.expired && !view.assignment_id && (
        <div className="card">
          <h2>{cancelled ? "Your booking was cancelled" : "Your booking is confirmed"}</h2>
          <p>
            <strong>Pickup:</strong> {view.pickup_address || "—"}
            {view.pickup_at > 0 && <> at {fmtDateTime(view.pickup_at)}</>}
          </p>
          {view.dropoff_address && <p><strong>Drop-off:</strong> {view.dropoff_address}</p>}
          {view.vehicle_class && <p><strong>Vehicle:</strong> {view.vehicle_class}</p>}
          {!cancelled && (
            <p className="muted">Your chauffeur's name, car and a live map appear here once your chauffeur is assigned.</p>
          )}
        </div>
      )}
      {view && !view.expired && view.assignment_id && (
        <>
          <div className="card">
            <h2>{cancelled ? STEP_LABELS[view.status] : (STEP_LABELS[view.status] ?? view.status)}</h2>
            {!cancelled && (
              <div className="row" style={{ flexWrap: "wrap", gap: 6 }}>
                {STEPS.map((s, i) => (
                  <span key={s} className="badge" aria-current={i === stepIdx ? "step" : undefined} style={{
                    // Readable at every step (WCAG AA): the current step is white on the accent colour, steps to
                    // come are grey text on a clear background with a dashed edge instead of faded-out text.
                    background: i === stepIdx ? "var(--accent, #4c8dff)" : i > stepIdx ? "transparent" : undefined,
                    color: i === stepIdx ? "#fff" : i > stepIdx ? "var(--ink-2)" : undefined,
                    borderStyle: i > stepIdx ? "dashed" : undefined,
                  }}>
                    {STEP_LABELS[s]}
                  </span>
                ))}
              </div>
            )}
            <p>
              <strong>Pickup:</strong> {view.pickup_address || "—"}
              {view.pickup_at > 0 && <> at {fmtDateTime(view.pickup_at)}</>}
            </p>
            {view.dropoff_address && <p><strong>Drop-off:</strong> {view.dropoff_address}</p>}
            {(view.vehicle_label || view.vehicle_class) && (
              <p><strong>Vehicle:</strong> {view.vehicle_label ?? view.vehicle_class}</p>
            )}
            {view.driver_name && <p><strong>Your chauffeur:</strong> {view.driver_name}</p>}
            {view.window_start && view.window_end && (
              <p className="muted">
                Service window: {fmtDateTime(view.window_start)} –{" "}
                {fmtTime(view.window_end)}
              </p>
            )}
          </div>

          <div className="card">
            <h2>{view.status === "ASSIGNED" || view.status === "EN_ROUTE_TO_PICKUP" ? "Your car is on its way" : "Live map"}</h2>
            {view.position && (view.distance_km !== undefined || view.eta_minutes !== undefined) && (
              <p className="track-eta">
                {view.eta_minutes !== undefined
                  ? <><strong>{Math.max(1, Math.round(view.eta_minutes))} min</strong> away</>
                  : <><strong>{view.distance_km!.toLocaleString(undefined, { maximumFractionDigits: 1 })} km</strong> from you</>}
              </p>
            )}
            {(view.position || view.pickup_point) && (
              <LiveMap
                car={view.position ? { lat: view.position.lat, lng: view.position.lng } : undefined}
                trail={trail}
                pickup={view.pickup_point}
              />
            )}
            {view.position ? (
              <p className="muted">
                Updated {age(view.position.at)}. This map follows the car by itself.
              </p>
            ) : (
              <p className="muted">
                Position pending — your chauffeur hasn't shared a location yet.
                This page updates automatically once they do.
              </p>
            )}
          </div>

          {view.status === "COMPLETED_TRIP" && <ReviewForm token={token} submitted={view.review_submitted} />}
          {view.crew_member_id && view.driver_name && (
            <ChauffeurMark token={token} driverName={view.driver_name} current={view.chauffeur_link} />
          )}
          <JourneyTimeline token={token} />
          <SoundscapeCard token={token} />
          <RidePreferences token={token} />
        </>
      )}
    </div>
  );
}

// Phase 58: self-serve rider preferences on the tracking link. The client
// edits their own comfort profile (music, temperature, conversation…);
// curated values only — the server validates the vocabulary.
type RideProfile = {
  mode?: string;
  music?: string;
  music_volume?: string;
  temperature_c?: string;
  conversation?: string;
  route?: string;
  seat?: string;
  child_seat?: string;
  luggage?: string;
  mobility?: string;
  language?: string;
};

// Phase 60: one-tap ride modes — the server expands the preset bundle
// through the validated preference path; these labels are cosmetic only.
const RIDE_MODES = ["focus", "relax", "family", "celebrate"] as const;
const RIDE_MODE_LABELS: Record<string, string> = {
  focus: "🎯 Focus",
  relax: "🌿 Relax",
  family: "👨‍👩‍👧 Family",
  celebrate: "🎉 Celebrate",
};

const RIDE_PREF_FIELDS: { key: keyof RideProfile; label: string; options: string[] }[] = [
  { key: "conversation", label: "Conversation", options: ["quiet", "light", "chatty"] },
  { key: "route", label: "Route", options: ["fastest", "scenic", "no_tolls"] },
  { key: "seat", label: "Seat", options: ["front_passenger", "rear_left", "rear_right"] },
  { key: "child_seat", label: "Child seat", options: ["none", "infant", "toddler", "booster"] },
  { key: "luggage", label: "Luggage", options: ["light", "standard", "heavy"] },
  { key: "music_volume", label: "Music volume", options: ["low", "medium", "high"] },
];

const PREF_KEY_MAP: Record<string, string> = {
  conversation: "ride.conversation",
  route: "ride.route",
  seat: "ride.seat",
  child_seat: "ride.child_seat",
  luggage: "ride.luggage",
  music_volume: "ride.music_volume",
  music: "ride.music",
  temperature_c: "ride.temperature_c",
};

function RidePreferences({ token }: { token: string }) {
  const [profile, setProfile] = useState<RideProfile>({});
  const [saved, setSaved] = useState("");
  const [err, setErr] = useState("");

  const load = useCallback(async () => {
    try {
      setProfile(await tokenCall<RideProfile>("GET", `/v1/track/${token}/preferences`));
    } catch {
      // preferences are optional — the journey view is the point
    }
  }, [token]);

  useEffect(() => {
    void load();
  }, [load]);

  async function setPref(field: keyof RideProfile, value: string) {
    try {
      await tokenCall("PUT", `/v1/track/${token}/preferences/${PREF_KEY_MAP[field]}`, { value });
      setProfile({ ...profile, [field]: value });
      setSaved("Saved");
      setErr("");
      setTimeout(() => setSaved(""), 2000);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "save failed");
    }
  }

  async function applyMode(mode: string) {
    try {
      await tokenCall("POST", `/v1/track/${token}/ride-mode`, { mode });
      setSaved(`${RIDE_MODE_LABELS[mode] ?? mode} mode applied`);
      setErr("");
      await load();
      setTimeout(() => setSaved(""), 2500);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "save failed");
    }
  }

  return (
    <div className="card" style={{ maxWidth: 480 }}>
      <h3>Your ride preferences</h3>
      <p className="muted">Set once — your chauffeur sees them on every trip.</p>
      <div className="row" style={{ flexWrap: "wrap", gap: 6, marginBottom: 8 }}>
        {RIDE_MODES.map((m) => (
          <button
            key={m}
            className={profile.mode === m ? "badge" : ""}
            onClick={() => void applyMode(m)}
          >
            {RIDE_MODE_LABELS[m]}
          </button>
        ))}
      </div>
      {RIDE_PREF_FIELDS.map((f) => (
        <div key={f.key} className="row" style={{ justifyContent: "space-between" }}>
          <span>{f.label}</span>
          <select
            value={profile[f.key] ?? ""}
            onChange={(e) => void setPref(f.key, e.target.value)}
          >
            <option value="">—</option>
            {f.options.map((o) => (
              <option key={o} value={o}>{o.replace(/_/g, " ")}</option>
            ))}
          </select>
        </div>
      ))}
      <div className="row" style={{ justifyContent: "space-between" }}>
        <span>Music</span>
        <input
          placeholder="afrobeats, jazz, off…"
          defaultValue={profile.music ?? ""}
          onBlur={(e) => e.target.value && void setPref("music", e.target.value)}
        />
      </div>
      <div className="row" style={{ justifyContent: "space-between" }}>
        <span>Temperature (°C)</span>
        <input
          type="number" min={16} max={26} style={{ width: 80 }}
          defaultValue={profile.temperature_c ?? ""}
          onBlur={(e) => e.target.value && void setPref("temperature_c", e.target.value)}
        />
      </div>
      {saved && <p>{saved}</p>}
      {err && <p className="error">{err}</p>}
    </div>
  );
}

// Phase 59: the rider's signature soundscape. Provenance is explicit —
// AI-composed tracks name the provider; a degraded render shows the
// curated fallback it actually is, never dressed up as composed.
type SoundscapeView = {
  status: string;
  title?: string;
  genre?: string;
  mood?: string;
  duration_seconds?: number;
  provider?: string;
  ai_composed: boolean;
  detail?: string;
  fallback_id?: string;
  has_audio: boolean;
  sung?: boolean;
  lyrics?: string;
  version?: string;
  has_photo?: boolean;
  photo_by?: string;
  tone?: string;
};

// 2026-12-16: the rider chooses an instrumental soundtrack (default) or "a song about my ride" — sung, with their
// first name and trip in the lyrics (written by the music service). Switching composes a new track; the card polls
// until it is ready and shows the lyrics under the player.
const SONG_STYLES: { style: string; label: string }[] = [
  { style: "soundtrack", label: "Soundtrack" },
  { style: "song_about_me", label: "A song about my ride" },
  { style: "photo", label: "📸 A song about me" },
];

function SoundscapeCard({ token }: { token: string }) {
  const [view, setView] = useState<SoundscapeView | null>(null);
  const [audioURL, setAudioURL] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [photoOpen, setPhotoOpen] = useState(false);
  const [tone, setTone] = useState<"hype" | "roast">("hype");
  const fileRef = useRef<HTMLInputElement>(null);

  const load = useCallback(async () => {
    try {
      const r = await tokenCall<{ soundscape: SoundscapeView; audio_url: string }>(
        "GET", `/v1/track/${token}/soundscape`);
      setView(r.soundscape);
      setAudioURL(r.audio_url);
      return r.soundscape;
    } catch {
      // soundscape is a gift, not a guarantee — the journey view is the point
      return null;
    }
  }, [token]);

  useEffect(() => {
    void load();
  }, [load]);

  // While a track is being composed, check every 5 s (renders take 30-120 s).
  useEffect(() => {
    if (view?.status !== "RENDERING") return;
    const id = setInterval(() => void load(), 5000);
    return () => clearInterval(id);
  }, [view?.status, load]);

  async function choose(style: string) {
    setBusy(true);
    setErr("");
    try {
      const r = await tokenCall<{ soundscape: SoundscapeView; audio_url: string }>(
        "POST", `/v1/track/${token}/soundscape`, { style });
      setView(r.soundscape);
      setAudioURL("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "could not change the music");
    } finally {
      setBusy(false);
    }
  }

  // Photo song: the rider's selfie + the tone they picked. The photo stays with the song as its cover and is
  // deleted with it after the ride.
  async function sendPhoto(file: File | undefined) {
    if (!file) return;
    setBusy(true);
    setErr("");
    try {
      const image_base64 = await shrinkPhoto(file);
      const r = await tokenCall<{ soundscape: SoundscapeView; audio_url: string }>(
        "POST", `/v1/track/${token}/soundscape/photo`, { tone, image_base64 });
      setView(r.soundscape);
      setAudioURL("");
      setPhotoOpen(false);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "could not send the photo");
    } finally {
      setBusy(false);
    }
  }

  if (!view || view.status === "NONE") return null;
  const current = view.has_photo ? "photo" : view.sung ? "song_about_me" : "soundtrack";
  const composing = view.status === "RENDERING";
  return (
    <div className="card" style={{ maxWidth: 480 }}>
      <h3>Your ride soundtrack</h3>
      <div className="row" role="group" aria-label="Ride music" style={{ gap: 6, marginBottom: 8, flexWrap: "wrap" }}>
        {SONG_STYLES.map((o) => {
          // While the photo panel is open, the photo option is the one shown as chosen.
          const on = !composing && (photoOpen ? o.style === "photo" : current === o.style);
          return (
            <button
              key={o.style}
              className={on ? "small" : "small secondary"}
              aria-pressed={on}
              disabled={busy || composing}
              onClick={() => {
                if (o.style === "photo") setPhotoOpen((p) => !p);
                else {
                  setPhotoOpen(false);
                  if (current !== o.style || view.status !== "RENDERED") void choose(o.style);
                }
              }}
            >
              {on ? `✓ ${o.label}` : o.label}
            </button>
          );
        })}
      </div>
      {photoOpen && !composing && (
        <div className="card" style={{ background: "var(--surface-2, #f6f6f4)", marginBottom: 8 }}>
          <p style={{ marginTop: 0 }}>
            Take a selfie and the AI writes a short song about your look: your outfit, colours and vibe.
          </p>
          <div className="row" role="group" aria-label="Song tone" style={{ gap: 6, flexWrap: "wrap" }}>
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
          <button className="small" style={{ marginTop: 8 }} disabled={busy} onClick={() => fileRef.current?.click()}>
            {busy ? "Sending…" : "Take or choose a photo"}
          </button>
          <input
            ref={fileRef}
            type="file"
            accept="image/*"
            capture="user"
            hidden
            aria-label="Your photo"
            onChange={(e) => {
              void sendPhoto(e.target.files?.[0]);
              e.target.value = "";
            }}
          />
          <p className="muted" style={{ marginBottom: 0 }}>
            Only your clothes, colours and style go into the song. Never your body, age or anything personal.
            The photo stays with the song as its cover and is deleted with it after your ride.
          </p>
        </div>
      )}
      {view.status === "RENDERED" && audioURL ? (
        <>
          {view.has_photo && (
            <img
              src={`/v1/track/${token}/soundscape/photo?v=${view.version ?? ""}`}
              alt="Song cover: your photo"
              style={{ width: 120, height: 120, objectFit: "cover", borderRadius: 12, float: "right", marginLeft: 12 }}
            />
          )}
          <p>
            <strong>{view.title || "Signature Ride"}</strong>
            {view.genre ? ` — ${view.genre}` : ""}
            {view.mood ? `, ${view.mood}` : ""}
          </p>
          <audio key={audioURL} controls preload="none" src={audioURL} style={{ width: "100%" }} />
          <p className="muted">
            {view.sung ? "Written and sung by AI" : "Composed by AI"}
            {view.provider ? ` (${view.provider})` : ""}
            {view.has_photo
              ? ` from ${view.photo_by === "chauffeur" ? "the photo your chauffeur took" : "your photo"}` +
                (view.tone === "roast" ? ", roast style" : ", hype style") + ", just for this journey."
              : " from your ride preferences, just for this journey."}
          </p>
          {view.sung && view.lyrics && (
            <details open>
              <summary>Lyrics</summary>
              <p style={{ whiteSpace: "pre-line", lineHeight: 1.5 }}>
                {view.lyrics.split("\n").filter((l) => !/^\[.*\]$/.test(l.trim())).join("\n")}
              </p>
            </details>
          )}
        </>
      ) : view.status === "DEGRADED" && view.detail?.startsWith("rider-prefers") ? (
        <p className="muted">
          Quiet ride, per your preference — no soundtrack this time.
        </p>
      ) : view.status === "DEGRADED" ? (
        <p className="muted">
          Your personal composer is off duty today — your chauffeur has a
          curated {view.genre || "lounge"} playlist ready instead.
        </p>
      ) : (
        <p className="muted">
          {view.title?.startsWith("A song")
            ? "Writing and recording your song… this takes a minute or two."
            : "Composing your soundtrack… check back shortly."}
        </p>
      )}
      {err && <p className="error">{err}</p>}
    </div>
  );
}

// Phase 61: the rider's end-to-end journey — flight, ground transfer,
// hotel — as one honest timeline. Statuses and delays come from the GDS
// chain (labeled live / scheduled); we never invent an ETA.
type JourneyLeg = {
  id: string;
  kind: string;
  title: string;
  origin?: string;
  destination?: string;
  sched_start: string;
  sched_end?: string;
  actual_start?: string;
  status: string;
  delay_minutes?: number;
  source?: string;
};

const LEG_KIND_LABELS: Record<string, string> = {
  flight: "Flight",
  hotel: "Stay",
  ground: "Transfer",
  partner: "Partner",
};

function legTime(l: JourneyLeg): string {
  const t = l.actual_start || l.sched_start;
  return t ? fmtDateTime(t) : "";
}

function JourneyTimeline({ token }: { token: string }) {
  const [legs, setLegs] = useState<JourneyLeg[]>([]);

  useEffect(() => {
    let alive = true;
    const load = async () => {
      try {
        const r = await tokenCall<{ legs: JourneyLeg[] }>("GET", `/v1/track/${token}/journey`);
        if (alive) setLegs(r.legs ?? []);
      } catch {
        // journey context is additive — the tracking view stands alone
      }
    };
    load();
    const iv = setInterval(load, 60_000);
    return () => { alive = false; clearInterval(iv); };
  }, [token]);

  if (legs.length === 0) return null;
  return (
    <div className="card" style={{ maxWidth: 480 }}>
      <h3>Your journey</h3>
      <ol style={{ listStyle: "none", padding: 0, margin: 0 }}>
        {legs.map((l) => (
          <li key={l.id} style={{ marginBottom: 10 }}>
            <span className="badge">{LEG_KIND_LABELS[l.kind] ?? l.kind}</span>{" "}
            <strong>{l.title}</strong>
            <br />
            <span className="muted">
              {legTime(l)}
              {l.delay_minutes ? ` · ${l.delay_minutes} min delay` : ""}
              {l.status === "DELAYED" ? " · rescheduled" : ""}
              {l.status === "ARRIVED" || l.status === "COMPLETED" ? " · done" : ""}
            </span>
            {l.kind === "flight" && l.source && (
              <span className="muted">
                {" "}· {l.source === "live" ? "live flight data" : "scheduled times"}
              </span>
            )}
          </li>
        ))}
      </ol>
    </div>
  );
}

// Phase 62: the rider marks this chauffeur for future matching — a
// favorite is a strong signal, a block is a hard exclusion. The mark
// lands on the rider's profile, never just on this trip.
function ChauffeurMark({ token, driverName, current }: {
  token: string; driverName: string; current?: string;
}) {
  const [mark, setMark] = useState(current ?? "");
  const [msg, setMsg] = useState("");

  async function set(kind: string) {
    setMsg("");
    try {
      await tokenCall("PUT", `/v1/track/${token}/chauffeur`, { kind });
      setMark(kind === "none" ? "" : kind);
      setMsg(kind === "favorite" ? `${driverName} is now your preferred chauffeur`
        : kind === "blocked" ? "Noted — you won't be matched again"
        : "Preference cleared");
    } catch { setMsg("Couldn't save right now — please try again later"); }
  }

  return (
    <div className="card" style={{ maxWidth: 480 }}>
      <h3>Your chauffeur, {driverName}</h3>
      <div className="row">
        <button className={mark === "favorite" ? "" : "secondary"} onClick={() => set("favorite")}>
          {mark === "favorite" ? "★ Preferred chauffeur" : "Ride together again"}
        </button>
        <button className={mark === "blocked" ? "danger" : "secondary"} onClick={() => set("blocked")}>
          {mark === "blocked" ? "Blocked" : "Don't match us again"}
        </button>
        {mark && <button className="secondary" onClick={() => set("none")}>Clear</button>}
      </div>
      {msg && <p className="muted">{msg}</p>}
    </div>
  );
}
