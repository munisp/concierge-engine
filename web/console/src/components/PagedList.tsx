// Card lists (not tables) a page at a time, with the same controls as PagedTable.
import { useEffect, useState } from "react";
import type { ReactNode } from "react";

const SIZES = [10, 25, 50, 100];

export default function PagedList<T>({ items, render, pageSize = 10, empty }: {
  items: T[]; render: (item: T, i: number) => ReactNode; pageSize?: number; empty?: ReactNode;
}) {
  const [size, setSize] = useState(pageSize);
  const [page, setPage] = useState(0);
  const pages = Math.max(1, Math.ceil(items.length / size));
  useEffect(() => { if (page > pages - 1) setPage(pages - 1); }, [page, pages]);
  const p = Math.min(page, pages - 1);
  if (items.length === 0) return <>{empty ?? null}</>;
  return (
    <>
      {items.slice(p * size, p * size + size).map((it, i) => render(it, p * size + i))}
      {items.length > SIZES[0] && (
        <div className="pager" role="navigation" aria-label="Pages">
          <button type="button" className="secondary small" disabled={p === 0} onClick={() => setPage(p - 1)}>Previous</button>
          <span>Page {p + 1} of {pages} · {items.length} in all</span>
          <button type="button" className="secondary small" disabled={p >= pages - 1} onClick={() => setPage(p + 1)}>Next</button>
          <label>Show <select value={size} onChange={(e) => { setSize(Number(e.target.value)); setPage(0); }}>
            {SIZES.map((n) => <option key={n} value={n}>{n}</option>)}</select></label>
        </div>
      )}
    </>
  );
}
