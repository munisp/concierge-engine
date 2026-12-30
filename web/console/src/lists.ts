// Newest first, for every list in the console. Picks the first date-ish field the rows have
// (created_at, updated_at, occurred_at, submitted_at, at, pickup_at), or uses `key` when given.
const FIELDS = ["created_at", "updated_at", "occurred_at", "submitted_at", "decided_at", "at", "pickup_at"];

function stamp(v: unknown): number {
  if (typeof v === "number") return v > 1e12 ? v : v * 1000;
  if (typeof v === "string" && v) { const t = Date.parse(v); return Number.isNaN(t) ? 0 : t; }
  return 0;
}

export function newestFirst<T>(rows: T[] | null | undefined, key?: keyof T): T[] {
  if (!rows) return [];
  const pick = (r: T): unknown => {
    const o = r as Record<string, unknown>;
    if (key) return o[key as string];
    for (const f of FIELDS) if (o[f] != null && o[f] !== "") return o[f];
    return undefined;
  };
  return [...rows].sort((a, b) => stamp(pick(b)) - stamp(pick(a)));
}
