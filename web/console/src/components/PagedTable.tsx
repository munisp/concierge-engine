// Every table in the console shows its rows a page at a time (10 by default), with controls under it only when
// there is more than one page. Rows are the <tbody>'s children (a Fragment holding a row and its detail row counts
// as one); a table without a <tbody> pages its direct rows after the header.
import { Children, Fragment, cloneElement, isValidElement, useEffect, useState } from "react";
import type { ReactElement, ReactNode, TableHTMLAttributes } from "react";

const SIZES = [10, 25, 50, 100];

type Props = TableHTMLAttributes<HTMLTableElement> & { pageSize?: number };

function isTag(n: ReactNode, tag: string): n is ReactElement<{ children?: ReactNode }> {
  return isValidElement(n) && n.type === tag;
}

export default function PagedTable({ children, pageSize = 10, ...rest }: Props) {
  const [size, setSize] = useState(pageSize);
  const [page, setPage] = useState(0);
  const kids = Children.toArray(children);
  const bodyAt = kids.findIndex((k) => isTag(k, "tbody"));
  const body = bodyAt >= 0 ? (kids[bodyAt] as ReactElement<{ children?: ReactNode }>) : null;
  const rows = body ? Children.toArray(body.props.children) : kids.filter((k) => !isTag(k, "thead") && !isTag(k, "tfoot") && !isTag(k, "caption") && !isTag(k, "colgroup"));
  const total = rows.length;
  const pages = Math.max(1, Math.ceil(total / size));
  useEffect(() => { if (page > pages - 1) setPage(pages - 1); }, [page, pages]);
  const p = Math.min(page, pages - 1);
  const shown = total > size ? rows.slice(p * size, p * size + size) : rows;

  let out: ReactNode[];
  if (body) {
    out = kids.map((k, i) => (i === bodyAt ? cloneElement(body, { key: "tbody" }, shown) : k));
  } else {
    let used = false;
    out = [];
    for (const k of kids) {
      if (rows.includes(k)) {
        if (!used) out.push(<Fragment key="rows">{shown}</Fragment>);
        used = true;
      } else out.push(k);
    }
  }

  return (
    <>
      <table {...rest}>{out}</table>
      {total > SIZES[0] && (
        <nav className="pager" aria-label="Table pages">
          <span className="muted">
            <span>{p * size + 1}–{Math.min(total, p * size + size)}</span> <span>of</span> <span>{total}</span>
          </span>
          <label className="pager-size">
            <span>Rows per page</span>
            <select value={size} onChange={(e) => { setSize(Number(e.target.value)); setPage(0); }}>
              {SIZES.map((n) => <option key={n} value={n}>{n}</option>)}
            </select>
          </label>
          {pages > 1 && (
            <span className="pager-nav">
              <button type="button" className="secondary small" disabled={p === 0} onClick={() => setPage(0)} aria-label="First page">«</button>
              <button type="button" className="secondary small" disabled={p === 0} onClick={() => setPage(p - 1)}>Previous</button>
              <span className="muted"><span>Page</span> {p + 1} / {pages}</span>
              <button type="button" className="secondary small" disabled={p >= pages - 1} onClick={() => setPage(p + 1)}>Next</button>
              <button type="button" className="secondary small" disabled={p >= pages - 1} onClick={() => setPage(pages - 1)} aria-label="Last page">»</button>
            </span>
          )}
        </nav>
      )}
    </>
  );
}
