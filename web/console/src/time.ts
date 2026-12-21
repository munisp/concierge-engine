// Times in the business's own zone (2026-12-16). The console used the viewer's computer zone, so a Lisbon
// business looked at from Lagos saw its rides an hour late, and a pick-up typed in "New booking" was read
// in the typist's zone. Every page now shows and reads times in the zone of the business it shows.
//
// The zone is set once per page load: the console from GET /v1/tenant, the public pages (track, chauffeur,
// partner portal) and the partner desk from their own views' time_zone.

let zone = "";

export function setBusinessZone(z: string | undefined | null): void {
  if (!z) return;
  try {
    new Intl.DateTimeFormat("en-GB", { timeZone: z });
    zone = z;
  } catch {
    /* unknown zone name: keep the previous one */
  }
}

/** The zone times are shown in: the business's, else this computer's. */
export function businessZone(): string {
  return zone || Intl.DateTimeFormat().resolvedOptions().timeZone;
}

type When = number | string | Date | null | undefined;

/** unix seconds (number < 1e12), unix ms, ISO string or Date -> Date. */
function toDate(t: When): Date | null {
  if (t === null || t === undefined || t === "") return null;
  if (t instanceof Date) return t;
  if (typeof t === "number") return new Date(t < 1e12 ? t * 1000 : t);
  const d = new Date(t);
  return isNaN(d.getTime()) ? null : d;
}

function fmt(t: When, opts: Intl.DateTimeFormatOptions): string {
  const d = toDate(t);
  if (!d) return "";
  // Portuguese console (DDPortugal NFR-12): dates follow the language the person chose.
  const locale = document.documentElement.lang === "pt-PT" ? "pt-PT" : "en-GB";
  return d.toLocaleString(locale, { timeZone: businessZone(), ...opts });
}

/** "Fri 18 Dec 2026, 09:00" */
export const fmtDateTime = (t: When) =>
  fmt(t, { weekday: "short", day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
/** "18 Dec 2026" */
export const fmtDate = (t: When) => fmt(t, { day: "numeric", month: "short", year: "numeric" });
/** "09:00" */
export const fmtTime = (t: When) => fmt(t, { hour: "2-digit", minute: "2-digit" });

/** The zone's short name for labels, e.g. "Lisbon". */
export function zoneLabel(): string {
  const z = businessZone();
  return z.split("/").pop()!.replace(/_/g, " ");
}

// ---- reading times typed into <input type="datetime-local"> / date + time ----

function offsetMinutes(utcMs: number, z: string): number {
  // What the wall clock in zone z shows at utcMs, read back as if it were UTC, minus utcMs.
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: z, hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit",
    hour: "2-digit", minute: "2-digit", second: "2-digit",
  }).formatToParts(new Date(utcMs));
  const n = (type: string) => Number(parts.find((p) => p.type === type)?.value ?? 0);
  const asUtc = Date.UTC(n("year"), n("month") - 1, n("day"), n("hour"), n("minute"), n("second"));
  return Math.round((asUtc - utcMs) / 60000);
}

/** "2026-12-18T09:00" (or date "2026-12-18" + time "09:00") as a wall-clock time in the business's zone
 *  -> unix ms. NaN when the text is not a date. */
export function zonedInputToMs(local: string, time?: string): number {
  const text = time !== undefined ? `${local}T${time}` : local;
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(text);
  if (!m) return NaN;
  const guess = Date.UTC(+m[1]!, +m[2]! - 1, +m[3]!, +m[4]!, +m[5]!);
  const z = businessZone();
  // Two passes settle the offset across a daylight-saving change.
  let ms = guess - offsetMinutes(guess, z) * 60000;
  ms = guess - offsetMinutes(ms, z) * 60000;
  return ms;
}

/** unix seconds / ms / ISO -> "2026-12-18T09:00" in the business's zone, for datetime-local inputs. */
export function msToZonedInput(t: When): string {
  const d = toDate(t);
  if (!d) return "";
  const parts = new Intl.DateTimeFormat("en-GB", {
    timeZone: businessZone(), hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit",
    hour: "2-digit", minute: "2-digit",
  }).formatToParts(d);
  const p = (type: string) => parts.find((x) => x.type === type)?.value ?? "";
  return `${p("year")}-${p("month")}-${p("day")}T${p("hour")}:${p("minute")}`;
}
