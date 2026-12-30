// Long pages split into tabs. The open tab is kept in the address (?tab=…), so a reload or a shared link opens the
// same tab; only the open tab is drawn, so hidden tabs make no requests.
import { useSearchParams } from "react-router-dom";
import type { ReactNode } from "react";

export type Tab = { id: string; label: string; content: ReactNode; hidden?: boolean };

export default function Tabs({ tabs, param = "tab" }: { tabs: Tab[]; param?: string }) {
  const [sp, setSp] = useSearchParams();
  const list = tabs.filter((t) => !t.hidden);
  const cur = list.find((t) => t.id === sp.get(param)) ?? list[0];
  if (!cur) return null;
  function open(id: string) {
    const next = new URLSearchParams(sp);
    next.set(param, id);
    setSp(next, { replace: true });
  }
  return (
    <>
      <div className="tabs" role="tablist" aria-label="Sections">
        {list.map((t) => (
          <button key={t.id} type="button" role="tab" id={`tab-${t.id}`} aria-selected={t.id === cur.id} aria-controls={`panel-${t.id}`}
            className={t.id === cur.id ? "tab on" : "tab"} onClick={() => open(t.id)}>{t.label}</button>
        ))}
      </div>
      <div role="tabpanel" id={`panel-${cur.id}`} aria-labelledby={`tab-${cur.id}`} key={cur.id}>{cur.content}</div>
    </>
  );
}
