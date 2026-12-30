import { useState } from "react";
import { api } from "../api";

// Upload a picture for the guest e-mails (DDPortugal, 2026-12-30): the business logo or a chauffeur's photo.
// PNG or JPEG only (what every e-mail program shows); stored with the website's images and shown from there.
const MAX_BYTES = 2 * 1024 * 1024;

export default function ImageUpload({ label, url, onChange, onError }: {
  label: string; url?: string; onChange: (url: string) => void; onError: (m: string) => void;
}) {
  const [busy, setBusy] = useState(false);
  async function pick(file?: File) {
    if (!file) return;
    if (file.type !== "image/png" && file.type !== "image/jpeg") { onError("Please choose a PNG or JPEG picture."); return; }
    if (file.size > MAX_BYTES) { onError("That picture is larger than 2 MB. Please choose a smaller one."); return; }
    setBusy(true);
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      let bin = "";
      for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
      const r = await api.post<{ url: string }>("/v1/media", { kind: "misc", content_type: file.type, data_base64: btoa(bin) });
      onChange(r.url);
    } catch (e) { onError(String(e)); } finally { setBusy(false); }
  }
  return (
    <div style={{ display: "flex", gap: 10, alignItems: "center", flexWrap: "wrap" }}>
      {url && <img src={url} alt={label} style={{ height: 48, maxWidth: 200, objectFit: "contain", background: "#1d1d1f", padding: 4, borderRadius: 4 }} />}
      <label className="secondary small" style={{ cursor: "pointer" }}>
        {busy ? "Uploading…" : url ? `Change ${label.toLowerCase()}` : `Upload ${label.toLowerCase()}`}
        <input type="file" accept="image/png,image/jpeg" disabled={busy} style={{ display: "none" }}
          onChange={(e) => { void pick(e.target.files?.[0]); e.target.value = ""; }} />
      </label>
      {url && <button type="button" className="secondary small" onClick={() => onChange("")}>Remove</button>}
    </div>
  );
}
