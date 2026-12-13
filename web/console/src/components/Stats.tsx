// A row of figure tiles: big number, small label underneath. tone "bad"
// paints the tile red (e.g. SLA breaches), only when the value is non-zero.
export type Stat = { label: string; value: React.ReactNode; tone?: "bad" | "good"; hint?: string };

export default function Stats({ items }: { items: Stat[] }) {
  return (
    <div className="cards">
      {items.map((s) => (
        <div key={s.label} className={"card stat" + (s.tone ? " stat-" + s.tone : "")} title={s.hint}>
          <div className="card-value">{s.value}</div>
          <div className="card-label">{s.label}</div>
        </div>
      ))}
    </div>
  );
}
