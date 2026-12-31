// Partner desk: what a hotel's front desk, or a referral partner (travel
// agency, transport company, tour operator), sees after signing in with the
// "partner" role. Book a car for a guest, follow the rides, and see the
// monthly statement. core-api limits this sign-in to /v1/partner/*.
import { useCallback, useEffect, useState } from "react";
import { api } from "../api";
import { getSession, signOut } from "../auth";
import { setBusinessZone } from "../time";
import PagedTable from "../components/PagedTable";
import PagedList from "../components/PagedList";
import { newestFirst } from "../lists";

type Service = { id: string; name: string; currency: string; from_minor: number };
type Me = {
  partner_name: string; kind: string; monthly_account: boolean; has_location: boolean;
  business_name: string; time_zone: string; services: Service[];
  min_notice_hours?: number;
  can_book: boolean; // false until the business has vetted this partner
};
type Ride = {
  request_id: string; reference: string; guest_name: string; room?: string; pickup: string;
  dropoff: string; pickup_at: number; passengers: number; service?: string; total_minor?: number;
  currency?: string; status: string; driver?: string; vehicle?: string; track_url?: string;
};
type Statement = {
  id: string; period: string; currency: string; state: string; total_minor: number;
  paid_minor: number; outstanding_minor: number; due_at?: string; overdue_days: number;
  lines?: { booking_id: string; guest_name?: string; amount_minor: number }[]; pay_url?: string;
  references?: Record<string, string>;
};
type Booked = {
  reference: string; state: string; total_minor?: number; currency?: string; monthly_account: boolean;
  confirm_error?: string; on_statement?: boolean;
};

const money = (minor: number | undefined, cur?: string) =>
  minor === undefined ? "" : `${cur ?? ""} ${(minor / 100).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`.trim();

function whenIn(unix: number, zone: string) {
  return new Date(unix * 1000).toLocaleString("en-GB", {
    timeZone: zone, weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit",
  });
}

function periodLabel(p: string) {
  const [y, m] = p.split("-").map(Number);
  return y && m ? new Date(Date.UTC(y, m - 1, 1)).toLocaleString("en-GB", { month: "long", year: "numeric", timeZone: "UTC" }) : p;
}

const STATEMENT_STATE: Record<string, string> = {
  OPEN: "This month, still adding rides", ISSUED: "Issued, payment due", SETTLED: "Paid",
};

export default function PartnerDesk() {
  const session = getSession();
  const [me, setMe] = useState<Me | null>(null);
  const [rides, setRides] = useState<Ride[]>([]);
  const [statements, setStatements] = useState<Statement[]>([]);
  const [tab, setTab] = useState<"book" | "rides" | "statements">("book");
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      const [m, r, s] = await Promise.all([
        api.get<Me>("/v1/partner/me"),
        api.get<Ride[]>("/v1/partner/rides"),
        api.get<{ statements: Statement[] }>("/v1/partner/statements"),
      ]);
      setBusinessZone(m.time_zone);
      setMe(m); setRides(r); setStatements(s.statements ?? []); setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not load");
    }
  }, []);
  useEffect(() => { void load(); }, [load]);
  // Ride status moves while the desk watches (driver assigned, on the way…).
  useEffect(() => {
    const t = setInterval(() => { if (tab !== "book") void load(); }, 15000);
    return () => clearInterval(t);
  }, [tab, load]);

  const hotel = me?.kind === "hotel";
  const guestWord = hotel ? "Guest" : "Passenger";

  return (
    <div className="public-shell desk">
      <header className="public-head desk-head">
        <span>{me ? me.business_name : "Concierge"}</span>
        <span className="desk-who">
          {me && <strong>{me.partner_name}</strong>}
          {session && <span>{session.name}</span>}
          {session && <button className="link" onClick={signOut}>Sign out</button>}
        </span>
      </header>
      <main className="public-main">
        <h1>{hotel ? "Hotel desk" : "Partner desk"}</h1>
        {me && (
          <p className="muted">
            Book cars with {me.business_name} for your {hotel ? "guests" : "passengers"}.{" "}
            {me.monthly_account
              ? "Rides go on your monthly account: no card at booking, one statement at the end of the month."
              : `${me.business_name} confirms each ride and sends the ${guestWord.toLowerCase()} a secure payment link.`}
          </p>
        )}
        {error && <p className="error">{error}</p>}
        <nav className="desk-tabs" role="tablist">
          <button role="tab" aria-selected={tab === "book"} className={tab === "book" ? "on" : ""} onClick={() => setTab("book")}>Book a car</button>
          <button role="tab" aria-selected={tab === "rides"} className={tab === "rides" ? "on" : ""} onClick={() => { setTab("rides"); void load(); }}>
            Rides ({rides.length})
          </button>
          <button role="tab" aria-selected={tab === "statements"} className={tab === "statements" ? "on" : ""} onClick={() => { setTab("statements"); void load(); }}>
            Monthly statements
          </button>
        </nav>
        {me && tab === "book" && !me.can_book && (
          <div className="card empty-state">
            <p>{me.business_name} has not approved this desk yet. Bookings open once it has; you can still look around.</p>
          </div>
        )}
        {me && tab === "book" && me.can_book && <BookForm me={me} onBooked={() => void load()} />}
        {me && tab === "rides" && <RidesList rides={rides} zone={me.time_zone} guestWord={guestWord} hotel={hotel} />}
        {me && tab === "statements" && <Statements statements={statements} monthly={me.monthly_account} />}
      </main>
    </div>
  );
}

function BookForm({ me, onBooked }: { me: Me; onBooked: () => void }) {
  const hotel = me.kind === "hotel";
  const blank = {
    guest_name: "", guest_phone: "", guest_email: "", room: "", from_here: hotel && me.has_location,
    pickup: "", dropoff: "", date: "", time: "", passengers: "1", service_id: me.services[0]?.id ?? "", notes: "",
    flight_number: "", client_reference: "", child_seat: "",
  };
  const [f, setF] = useState(blank);
  const [key, setKey] = useState(() => crypto.randomUUID());
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const [done, setDone] = useState<Booked | null>(null);
  const set = (k: keyof typeof blank) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>) =>
    setF({ ...f, [k]: e.target.type === "checkbox" ? (e.target as HTMLInputElement).checked : e.target.value });

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true); setProblem("");
    try {
      const res = await api.post<Booked>("/v1/partner/bookings", {
        ...f, passengers: Number(f.passengers), idempotency_key: key,
      });
      setDone(res); setF(blank); setKey(crypto.randomUUID()); onBooked();
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Could not book";
      const m = msg.match(/"message":"([^"]+)"/);
      setProblem(m ? m[1].replace(/\b[a-z_]+: /g, "") : msg);
    } finally {
      setBusy(false);
    }
  }

  if (done) {
    const confirmed = done.state === "CONFIRMED";
    return (
      <div className="card desk-done">
        <h2>{confirmed ? "Booked" : "Request sent"}: {done.reference}</h2>
        {done.total_minor !== undefined && <p className="desk-price">{money(done.total_minor, done.currency)}</p>}
        <p>
          {confirmed
            ? (done.on_statement === false
              ? `Confirmed. This month's statement has already been issued, so ${me.business_name} will bill this ride separately. You'll see the driver and car under Rides once they're assigned.`
              : "Confirmed and added to this month's statement. You'll see the driver and car under Rides once they're assigned.")
            : `${me.business_name} will confirm it and send the ${hotel ? "guest" : "passenger"} a secure payment link.`}
        </p>
        {done.confirm_error && <p className="muted">{done.confirm_error}</p>}
        <button onClick={() => setDone(null)}>Book another car</button>
      </div>
    );
  }

  const word = hotel ? "Guest" : "Passenger";
  return (
    <form className="card form desk-form" onSubmit={(e) => void submit(e)}>
      <fieldset className="form-section"><legend>{word}</legend>
      <div className="form-grid desk-grid">
        <div className="field"><label htmlFor="desk-guest_name">{word} name<span className="req" aria-hidden="true"> *</span></label><input id="desk-guest_name" name="guest_name" required value={f.guest_name} onChange={set("guest_name")} /></div>
        <div className="field"><label htmlFor="desk-room">{hotel ? "Room" : "Your reference"}</label><input id="desk-room" name="room" value={f.room} onChange={set("room")} placeholder={hotel ? "e.g. 412" : "optional"} /></div>
        <div className="field"><label htmlFor="desk-guest_phone">Phone (WhatsApp)</label><input id="desk-guest_phone" name="guest_phone" type="tel" value={f.guest_phone} onChange={set("guest_phone")} placeholder="+351 …" /></div>
        <div className="field"><label htmlFor="desk-guest_email">E-mail</label><input id="desk-guest_email" name="guest_email" type="email" value={f.guest_email} onChange={set("guest_email")} /><small className="hint">Optional if a phone number is given.</small></div>
      </div>
      </fieldset>
      <fieldset className="form-section"><legend>Trip</legend>
      {me.has_location && (
        <label className="desk-check">
          <input type="checkbox" name="from_here" checked={f.from_here} onChange={set("from_here")} />
          Pick up at {me.partner_name}
        </label>
      )}
      <div className="form-grid desk-grid">
        {!f.from_here && <div className="field"><label htmlFor="desk-pickup">Pick-up<span className="req" aria-hidden="true"> *</span></label><input id="desk-pickup" name="pickup" required value={f.pickup} onChange={set("pickup")} placeholder="e.g. Lisbon Airport, Terminal 1" /></div>}
        <div className="field"><label htmlFor="desk-dropoff">Drop-off<span className="req" aria-hidden="true"> *</span></label><input id="desk-dropoff" name="dropoff" required value={f.dropoff} onChange={set("dropoff")} placeholder="Address, airport or hotel" /></div>
        <div className="field"><label htmlFor="desk-date">Date<span className="req" aria-hidden="true"> *</span></label><input id="desk-date" name="date" type="date" required value={f.date} onChange={set("date")} /></div>
        <div className="field"><label htmlFor="desk-time">Pick-up time<span className="req" aria-hidden="true"> *</span></label><input id="desk-time" name="time" type="time" required value={f.time} onChange={set("time")} /></div>
        <div className="field"><label htmlFor="desk-passengers">{hotel ? "Guests" : "Passengers"}<span className="req" aria-hidden="true"> *</span></label><input id="desk-passengers" name="passengers" type="number" min={1} max={50} required value={f.passengers} onChange={set("passengers")} /></div>
        <div className="field"><label htmlFor="desk-service_id">Service</label>
          <select id="desk-service_id" name="service_id" value={f.service_id} onChange={set("service_id")}>
            {me.services.map((s) => <option key={s.id} value={s.id}>{s.name} (from {money(s.from_minor, s.currency)})</option>)}
          </select>
        </div>
      </div>
      <div className="form-grid desk-grid">
        <div className="field"><label htmlFor="desk-flight_number">Flight number</label><input id="desk-flight_number" name="flight_number" value={f.flight_number} onChange={set("flight_number")} placeholder="TP1234" /><small className="hint">Optional.</small></div>
        {hotel && <div className="field"><label htmlFor="desk-client_reference">Booking reference</label><input id="desk-client_reference" name="client_reference" value={f.client_reference} onChange={set("client_reference")} /><small className="hint">Optional.</small></div>}
        <div className="field"><label htmlFor="desk-child_seat">Child seat</label><input id="desk-child_seat" name="child_seat" value={f.child_seat} onChange={set("child_seat")} placeholder="1 booster seat" /><small className="hint">Optional.</small></div>
      </div>
      <div className="form-grid"><div className="field span-2"><label htmlFor="desk-notes">Notes for the driver</label><textarea id="desk-notes" name="notes" rows={2} value={f.notes} onChange={set("notes")} placeholder="Luggage, meeting point…" /></div></div>
      </fieldset>
      {problem && <p className="error" role="alert">{problem}</p>}
      <p className="muted">Times are {me.business_name}'s local time ({me.time_zone.replace("_", " ")}).
        {me.min_notice_hours ? ` Book at least ${me.min_notice_hours} hours ahead; for anything sooner, please call ${me.business_name}.` : ""}</p>
      <div className="form-actions"><button type="submit" disabled={busy}>{busy ? "Booking…" : "Book the car"}</button></div>
    </form>
  );
}

function RidesList({ rides, zone, guestWord, hotel }: { rides: Ride[]; zone: string; guestWord: string; hotel: boolean }) {
  const [copied, setCopied] = useState("");
  if (rides.length === 0) return <div className="card empty-state"><p>No rides yet. Book one under "Book a car".</p></div>;
  async function copy(r: Ride) {
    const url = window.location.origin + r.track_url;
    try { await navigator.clipboard.writeText(url); setCopied(r.request_id); } catch { window.prompt("Tracking link", url); }
  }
  return (
    <div className="card">
      <PagedTable className="desk-rides">
        <thead><tr><th>{guestWord}</th><th>Trip</th><th>Pick-up</th><th>Price</th><th>Status</th><th /></tr></thead>
        <tbody>
          {newestFirst(rides).map((r) => (
            <tr key={r.request_id}>
              <td><strong>{r.guest_name}</strong>{r.room && <div className="muted">{hotel ? "Room" : "Ref"} {r.room}</div>}<div className="muted mono">{r.reference}</div></td>
              <td>{r.pickup} → {r.dropoff}<div className="muted">{r.service} · {r.passengers} {r.passengers === 1 ? "person" : "people"}</div></td>
              <td>{r.pickup_at ? whenIn(r.pickup_at, zone) : ""}</td>
              <td>{money(r.total_minor, r.currency)}</td>
              <td><strong>{r.status}</strong>{(r.driver || r.vehicle) && <div className="muted">{[r.driver, r.vehicle].filter(Boolean).join(" · ")}</div>}</td>
              <td>
                {r.track_url && (
                  <>
                    <a href={r.track_url} target="_blank" rel="noreferrer">Live map</a>{" "}
                    <button className="link" onClick={() => void copy(r)}>{copied === r.request_id ? "Link copied" : `Copy link for ${guestWord.toLowerCase()}`}</button>
                  </>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </PagedTable>
    </div>
  );
}

function Statements({ statements, monthly }: { statements: Statement[]; monthly: boolean }) {
  if (!monthly) return <div className="card empty-state"><p>Your rides are paid one by one, so there are no monthly statements. Ask the business about a monthly account.</p></div>;
  if (statements.length === 0) return <div className="card empty-state"><p>No statement yet. Rides you book are added to this month's statement as they're confirmed.</p></div>;
  return (
    <>
      <PagedList items={newestFirst(statements, "period")} render={(s) => (
        <div className="card desk-statement" key={s.id}>
          <div className="row" style={{ justifyContent: "space-between", alignItems: "baseline" }}>
            <h2>{periodLabel(s.period)}</h2>
            <span style={{ flex: "none" }} className={"badge " + (s.state === "SETTLED" ? "badge-good" : s.overdue_days > 0 ? "badge-bad" : "")}>
              {STATEMENT_STATE[s.state] ?? s.state}{s.state === "ISSUED" && s.overdue_days > 0 ? `, ${s.overdue_days} days overdue` : ""}
            </span>
          </div>
          <p className="desk-price">{money(s.total_minor, s.currency)}</p>
          <p className="muted">
            {s.lines?.length ?? 0} ride{(s.lines?.length ?? 0) === 1 ? "" : "s"}
            {s.state !== "OPEN" && ` · paid ${money(s.paid_minor, s.currency)} · still due ${money(s.outstanding_minor, s.currency)}`}
            {s.due_at && s.state === "ISSUED" && ` · due by ${new Date(s.due_at).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" })}`}
          </p>
          {s.lines && s.lines.length > 0 && (
            <PagedTable>
              <tbody>
                {s.lines.map((l) => (
                  <tr key={l.booking_id}><td>{l.guest_name || "Guest"}</td><td className="mono muted">{s.references?.[l.booking_id] ?? l.booking_id.slice(0, 8).toUpperCase()}</td><td style={{ textAlign: "right" }}>{money(l.amount_minor, s.currency)}</td></tr>
                ))}
              </tbody>
            </PagedTable>
          )}
          {s.pay_url && <p><a className="btn" href={s.pay_url}>Pay this statement</a></p>}
        </div>
      )} />
    </>
  );
}
