import { useState } from "react";
import { apiError, apiFetch } from "../api";

// DDPortugal CRM-05: download a console list as a CSV file (owner sign-in only; the server checks).
export default function ExportCSV({ list, label = "Export CSV" }: { list: string; label?: string }) {
  const [msg, setMsg] = useState("");
  async function download() {
    setMsg("");
    const resp = await apiFetch(`/v1/export/${list}`);
    if (resp.status === 403) {
      setMsg("Only the business owner can export lists.");
      return;
    }
    if (!resp.ok) {
      setMsg(apiError(resp.status, await resp.text()).message);
      return;
    }
    const name = /filename="([^"]+)"/.exec(resp.headers.get("Content-Disposition") ?? "")?.[1] ?? `${list}.csv`;
    const url = URL.createObjectURL(await resp.blob());
    const a = document.createElement("a");
    a.href = url;
    a.download = name;
    a.click();
    URL.revokeObjectURL(url);
  }
  return (
    <span>
      <button className="secondary" onClick={() => void download()}>{label}</button>
      {msg && <span className="muted"> {msg}</span>}
    </span>
  );
}
