// Phase 32: Catalog page — the service catalog as a first-class console
// surface. Until now a greenfield tenant could only seed services through
// the import JSON on the Setup page; here services are created, priced,
// re-imaged and (de)activated directly. Every write is API-first
// (POST /v1/catalog, PUT /v1/catalog/{id} — PATCH-shaped).
import { useCallback, useEffect, useState } from "react";
import { api, askChangeReason, getTenantId } from "../api";
import MediaThumb from "../components/MediaThumb";
import PagedList from "../components/PagedList";
import PriceTester from "../components/PriceTester";
import type { CatalogService, Media, Tenant } from "../types";
import { money } from "../types";

// Editable draft of one service. Money fields are MAJOR units in the form,
// converted to minor on save.
type Draft = {
  name: string;
  vertical: string;
  currency: string;
  base: string;
  per_km: string;
  per_hour: string;
  auto_quotable: boolean;
  active: boolean;
  image_id: string;
};

const EMPTY: Draft = {
  name: "", vertical: "ground", currency: "", base: "", per_km: "", per_hour: "",
  auto_quotable: true, active: true, image_id: "",
};

function toDraft(s: CatalogService): Draft {
  return {
    name: s.name, vertical: s.vertical, currency: s.currency,
    base: (s.base_minor / 100).toString(),
    per_km: (s.per_km_minor / 100).toString(),
    per_hour: (s.per_hour_minor / 100).toString(),
    auto_quotable: s.auto_quotable, active: s.active, image_id: s.image_id ?? "",
  };
}

function minor(major: string): number {
  const n = parseFloat(major);
  return Number.isFinite(n) ? Math.round(n * 100) : 0;
}

// The fields of one service, for Add a service and for editing one. Top-level so inputs keep focus while typing.
function ServiceFields({ id, d, set, media, currency, withActive }: {
  id: string; d: Draft; set: (p: Partial<Draft>) => void; media: Media[]; currency?: string; withActive?: boolean;
}) {
  return (
    <div className="form-grid">
      <div className="field span-2">
        <label htmlFor={`${id}-name`}>Name<span className="req" aria-hidden="true"> *</span></label>
        <input id={`${id}-name`} required placeholder="e.g. Airport Transfer" value={d.name} onChange={(e) => set({ name: e.target.value })} />
      </div>
      <div className="field">
        <label htmlFor={`${id}-vertical`}>Vertical</label>
        <input id={`${id}-vertical`} value={d.vertical} onChange={(e) => set({ vertical: e.target.value })} />
        <small className="hint">For example ground, air or yacht.</small>
      </div>
      <div className="field">
        <label htmlFor={`${id}-ccy`}>Currency</label>
        <input id={`${id}-ccy`} maxLength={3} autoCapitalize="characters" spellCheck={false} value={d.currency || currency || ""}
          onChange={(e) => set({ currency: e.target.value })} />
        <small className="hint">Three-letter code, e.g. EUR.</small>
      </div>
      <div className="field">
        <label htmlFor={`${id}-base`}>Base price</label>
        <input id={`${id}-base`} type="number" min={0} step="0.01" inputMode="decimal" value={d.base} onChange={(e) => set({ base: e.target.value })} />
      </div>
      <div className="field">
        <label htmlFor={`${id}-km`}>Per km</label>
        <input id={`${id}-km`} type="number" min={0} step="0.01" inputMode="decimal" value={d.per_km} onChange={(e) => set({ per_km: e.target.value })} />
      </div>
      <div className="field">
        <label htmlFor={`${id}-hour`}>Per hour</label>
        <input id={`${id}-hour`} type="number" min={0} step="0.01" inputMode="decimal" value={d.per_hour} onChange={(e) => set({ per_hour: e.target.value })} />
      </div>
      <div className="field">
        <label htmlFor={`${id}-image`}>Card image</label>
        <select id={`${id}-image`} value={d.image_id} onChange={(e) => set({ image_id: e.target.value })}>
          <option value="">No image (monogram tile)</option>
          {media.map((m) => (
            <option key={m.id} value={m.id}>
              {m.kind} · {m.id.slice(0, 8)} ({Math.round(m.size_bytes / 1024)} KiB)
            </option>
          ))}
        </select>
        {media.length === 0 && <small className="hint">No images yet — upload card imagery in Site Studio → Media library.</small>}
      </div>
      <div className="field span-2">
        <label className="row" style={{ alignItems: "center", gap: 6 }}>
          <input type="checkbox" checked={d.auto_quotable} onChange={(e) => set({ auto_quotable: e.target.checked })} />
          Auto-quotable (the concierge agent may quote it without you)
        </label>
        {withActive && <label className="row" style={{ alignItems: "center", gap: 6 }}>
          <input type="checkbox" checked={d.active} onChange={(e) => set({ active: e.target.checked })} />
          Active (shown on your site)
        </label>}
      </div>
    </div>
  );
}

export default function Catalog() {
  const [services, setServices] = useState<CatalogService[]>([]);
  const [partners, setPartners] = useState<{ id: string; name: string }[]>([]);
  useEffect(() => { api.get<{ id: string; name: string }[]>("/v1/partners").then((l) => setPartners(Array.isArray(l) ? l : [])).catch(() => setPartners([])); }, []);
  const [media, setMedia] = useState<Media[]>([]);
  const [currency, setCurrency] = useState("");
  const [err, setErr] = useState("");
  const [msg, setMsg] = useState("");
  const [create, setCreate] = useState<Draft>(EMPTY);
  const [edits, setEdits] = useState<Record<string, Draft>>({});
  const tenant = getTenantId();

  const load = useCallback(() => {
    if (!tenant) return;
    api.get<CatalogService[]>("/v1/catalog").then(setServices).catch((e) => setErr(String(e)));
    api.get<Media[]>("/v1/media").then(setMedia).catch(() => {});
    api.get<Tenant>("/v1/tenant")
      .then((t) => setCurrency(t.pricing_rules?.currency || ""))
      .catch(() => {});
  }, [tenant]);

  useEffect(load, [load]);

  const add = async () => {
    setErr(""); setMsg("");
    try {
      await api.post("/v1/catalog", {
        vertical: create.vertical.trim(), name: create.name.trim(),
        currency: (create.currency || currency).toUpperCase(),
        base_minor: minor(create.base),
        per_km_minor: minor(create.per_km),
        per_hour_minor: minor(create.per_hour),
        auto_quotable: create.auto_quotable,
        image_id: create.image_id || undefined,
      });
      setCreate(EMPTY);
      setMsg("Service created and live on your site.");
      load();
    } catch (e) { setErr(String(e)); }
  };

  const save = async (id: string) => {
    const d = edits[id];
    if (!d) return;
    setErr(""); setMsg("");
    const was = services.find((s) => s.id === id);
    const priceChanged = !was || was.currency !== d.currency.toUpperCase() || was.base_minor !== minor(d.base) ||
      was.per_km_minor !== minor(d.per_km) || was.per_hour_minor !== minor(d.per_hour);
    const reason = priceChanged ? askChangeReason("this price") : "";
    if (reason === null) return;
    try {
      await api.put(`/v1/catalog/${id}`, {
        name: d.name.trim(), vertical: d.vertical.trim(),
        currency: d.currency.toUpperCase(),
        base_minor: minor(d.base),
        per_km_minor: minor(d.per_km),
        per_hour_minor: minor(d.per_hour),
        auto_quotable: d.auto_quotable, active: d.active,
        image_id: d.image_id,
      }, reason || undefined);
      setMsg("Saved.");
      setEdits((prev) => { const n = { ...prev }; delete n[id]; return n; });
      load();
    } catch (e) { setErr(String(e)); }
  };

  const setEdit = (id: string, patch: Partial<Draft>) =>
    setEdits((prev) => ({ ...prev, [id]: { ...prev[id], ...patch } }));

  if (!tenant) return <p className="muted">Set a tenant id on the capture page first.</p>;

  return (
    <div>
      <h1>Catalog</h1>
      <p className="muted">
        The services you sell. Everything here is live on your public site and
        quotable by the concierge agent immediately after saving.
      </p>
      {err && <p className="error">{err}</p>}
      {msg && <p className="ok">{msg}</p>}

      <form className="card form" onSubmit={(e) => { e.preventDefault(); void add(); }}>
        <h2>Add a service</h2>
        <ServiceFields id="new-svc" d={create} set={(p) => setCreate({ ...create, ...p })} media={media} currency={currency} />
        <div className="form-actions">
          <button type="submit" disabled={!create.name.trim()}>Create service</button>
        </div>
      </form>

      <div className="card">
        <h2>Services ({services.length})</h2>
        {services.length === 0 && (
          <p className="muted">
            No services yet. Add one above, or bulk-import an existing price
            list on the Setup page.
          </p>
        )}
        <PagedList items={services} render={(s) => {
          const d = edits[s.id];
          return (
            <div key={s.id} style={{ borderTop: "1px solid #e5e5e5", padding: "10px 0" }}>
              {d ? (
                <form className="form" onSubmit={(e) => { e.preventDefault(); void save(s.id); }}>
                  <ServiceFields id={`svc-${s.id}`} d={d} set={(p) => setEdit(s.id, p)} media={media} withActive />
                  <div className="form-actions">
                    <button type="submit" disabled={!d.name.trim()}>Save</button>
                    <button type="button" className="secondary" onClick={() => setEdits((prev) => {
                      const n = { ...prev }; delete n[s.id]; return n;
                    })}>Cancel</button>
                  </div>
                </form>
              ) : (
                <div className="row" style={{ alignItems: "center" }}>
                  {s.image_id && <MediaThumb id={s.image_id} />}
                  <div style={{ flex: 1 }}>
                    <strong>{s.name}</strong>{" "}
                    <span className="badge">{s.vertical}</span>{" "}
                    {!s.active && <span className="badge">inactive</span>}{" "}
                    {!s.auto_quotable && <span className="badge">manual quote</span>}{" "}
                    {/* Phase 33: surfaces the service_imagery onboarding gap
                        right where it is fixed. */}
                    {s.active && !s.image_id && <span className="badge">no card image</span>}
                    <p className="muted" style={{ margin: 0 }}>
                      {money(s.base_minor, s.currency)} base
                      {s.per_km_minor > 0 && ` + ${money(s.per_km_minor, s.currency)}/km`}
                      {s.per_hour_minor > 0 && ` + ${money(s.per_hour_minor, s.currency)}/h`}
                    </p>
                  </div>
                  <button onClick={() => setEdits((prev) => ({ ...prev, [s.id]: toDraft(s) }))}>
                    Edit
                  </button>
                </div>
              )}
            </div>
          );
        }} />
      </div>
      <PriceTester services={services.filter((s) => s.active)} partners={partners} />
    </div>
  );
}
