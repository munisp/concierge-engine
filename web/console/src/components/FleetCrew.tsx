// Cars and chauffeurs (Dispatch → Fleet and crew), 2026-12-31 redesign: an "Add car" / "Add chauffeur" button opens a
// sectioned form with checks before anything is sent; each card edits in place with the calls that already exist
// (POST /v1/dispatch/fleet|crew, PUT …/{id}/plate|details|phone|photo|vetting|active, DELETE …/{id}).
// Switch off keeps a car or chauffeur with its history but stops trips going to it; Remove is for one added by mistake.
// The API keeps no "added on" date for cars or chauffeurs (it lists them by name), so the ones added on this screen
// are shown first and highlighted; the rest keep the API's order.
import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { api } from "../api";
import type { CrewMember, FleetResource } from "../types";
import { newestFirst } from "../lists";
import Field, { apiMessage, splitList } from "./Field";
import ImageUpload from "./ImageUpload";
import PagedList from "./PagedList";

const KINDS: [string, string][] = [["sedan", "Saloon (sedan)"], ["suv", "SUV"], ["van", "Van / MPV"], ["minibus", "Minibus"], ["coach", "Coach"]];
const kindName = (k: string) => KINDS.find(([v]) => v === k)?.[1] ?? k;
const STYLES: [string, string][] = [["quiet", "Quiet"], ["light", "Light chat"], ["chatty", "Chatty"]];
// Older records hold other words (some typed in Portuguese): shown as the same plain labels (manual bug #18).
const STYLE_LABEL: Record<string, string> = { ...Object.fromEntries(STYLES), discreet: "Discreet", discreto: "Discreet",
  familiar: "Friendly", friendly: "Friendly", formal: "Formal", silencioso: "Quiet", conversador: "Chatty" };
const styleLabel = (v: string) => STYLE_LABEL[v.toLowerCase()] ?? v;
const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
const cleanPhone = (v: string) => v.replace(/[\s().-]/g, "");

type Errs = Record<string, string>;

function checkPlate(v: string) { return v.trim().length > 20 ? "Up to 20 characters." : ""; }
function checkSeats(v: string) {
  if (v.trim() === "") return "";
  const n = Number(v);
  return Number.isInteger(n) && n >= 0 && n <= 80 ? "" : "A whole number from 0 to 80.";
}
function checkFeatures(v: string) {
  const l = splitList(v);
  if (l.length > 20) return "Up to 20 features.";
  return l.some((x) => x.length > 40) ? "Each feature up to 40 characters." : "";
}
function checkPhone(v: string) {
  const p = cleanPhone(v);
  if (!p) return "";
  if (!p.startsWith("+")) return "Start with the country code, e.g. +351 912 345 678.";
  return /^\+\d{6,19}$/.test(p) ? "" : "Digits only after the +, up to 20 characters.";
}
function checkEmail(v: string) { return v.trim() && !EMAIL.test(v.trim()) ? "That does not look like an e-mail address." : ""; }
const firstError = (e: Errs) => Object.values(e).find(Boolean);

/** The ones added here first (newest first), then the rest in the API's order. */
// useLifecycle: switch on/off and remove for one list (cars or chauffeurs).
function useLifecycle(kind: "fleet" | "crew", onChanged: () => Promise<void>, onError: (m: string) => void, setDone: (m: string) => void) {
  const [busy, setBusy] = useState("");
  async function toggle(id: string, name: string, active: boolean) {
    setBusy(id);
    try {
      await api.put(`/v1/dispatch/${kind}/${id}/active`, { active });
      setDone(active ? `${name} is switched on again.` : `${name} is switched off: kept with its history, no new trips.`);
      await onChanged();
    } catch (err) { onError(apiMessage(err)); } finally { setBusy(""); }
  }
  async function remove(id: string, name: string) {
    if (!window.confirm(`Remove ${name}? This cannot be undone. If it has had trips, switch it off instead.`)) return;
    setBusy(id);
    try {
      await api.del(`/v1/dispatch/${kind}/${id}`);
      setDone(`${name} was removed.`);
      await onChanged();
    } catch (err) {
      const m = apiMessage(err);
      onError(/trips on record/.test(m) ? `${name} has trips on record, so it stays for the history. Switch it off instead.` : m);
    } finally { setBusy(""); }
  }
  return { busy, toggle, remove };
}

function addedFirst<T extends { id: string }>(rows: T[], added: string[]): T[] {
  const pos = (id: string) => added.indexOf(id);
  const fresh = rows.filter((r) => pos(r.id) >= 0).sort((a, b) => pos(a.id) - pos(b.id));
  return [...fresh, ...newestFirst(rows.filter((r) => pos(r.id) < 0))];
}

function useFocusNew(added: string[]) {
  const refs = useRef<Record<string, HTMLElement | null>>({});
  const want = useRef("");
  useEffect(() => {
    if (want.current && refs.current[want.current]) { refs.current[want.current]!.focus(); want.current = ""; }
  });
  return { refs, focus: (id: string) => { want.current = id; }, isNew: (id: string) => added.includes(id) };
}

export default function FleetCrew({ fleet, crew, onChanged, onError }: {
  fleet: FleetResource[]; crew: CrewMember[]; onChanged: () => Promise<void>; onError: (m: string) => void;
}) {
  return (
    <>
      <Cars fleet={fleet} onChanged={onChanged} onError={onError} />
      <Chauffeurs crew={crew} fleet={fleet} onChanged={onChanged} onError={onError} />
    </>
  );
}

// ───────── Cars ─────────

function Cars({ fleet, onChanged, onError }: { fleet: FleetResource[]; onChanged: () => Promise<void>; onError: (m: string) => void }) {
  const empty = { kind: "sedan", label: "", plate: "", seats: "", features: "" };
  const [open, setOpen] = useState(false);
  const [f, setF] = useState(empty);
  const [errs, setErrs] = useState<Errs>({});
  const [busy, setBusy] = useState(false);
  const [fail, setFail] = useState("");
  const [done, setDone] = useState("");
  const [added, setAdded] = useState<string[]>([]);
  const [editing, setEditing] = useState("");
  const { refs, focus, isNew } = useFocusNew(added);
  const listRef = useRef<HTMLHeadingElement>(null);
  const life = useLifecycle("fleet", onChanged, onError, setDone);

  function validate(v = f): Errs {
    return { label: v.label.trim() ? (v.label.trim().length > 80 ? "Up to 80 characters." : "") : "Give the car a name staff will recognise.",
      plate: checkPlate(v.plate), seats: checkSeats(v.seats), features: checkFeatures(v.features) };
  }
  const set = (k: keyof typeof empty, v: string) => {
    const next = { ...f, [k]: v };
    setF(next);
    if (errs[k]) setErrs({ ...errs, [k]: validate(next)[k] });
  };

  async function submit(e: FormEvent) {
    e.preventDefault();
    const v = validate();
    setErrs(v);
    if (firstError(v)) { document.getElementById(`car-${Object.keys(v).find((k) => v[k])}`)?.focus(); return; }
    setBusy(true); setFail("");
    try {
      const car = await api.post<FleetResource>("/v1/dispatch/fleet", { kind: f.kind, label: f.label.trim(), plate: f.plate.trim().toUpperCase() });
      if (f.seats.trim() || f.features.trim()) {
        await api.put(`/v1/dispatch/fleet/${car.id}/details`, { capacity: Number(f.seats || "0"), features: splitList(f.features) });
      }
      setAdded((a) => [car.id, ...a]);
      setDone(`${car.label} was added.`);
      setF(empty); setErrs({}); setOpen(false);
      focus(car.id);
      await onChanged();
    } catch (err) { setFail(apiMessage(err)); } finally { setBusy(false); }
  }

  const rows = addedFirst(fleet, added);
  return (
    <div className="card">
      <div className="res-head">
        <h2 ref={listRef} tabIndex={-1}>Cars ({fleet.length})</h2>
        {!open && <button type="button" onClick={() => { setOpen(true); setDone(""); }}>+ Add car</button>}
      </div>
      {done && <p className="form-banner" role="status">{done} <button type="button" className="secondary small" onClick={() => setDone("")}>Dismiss</button></p>}
      {open && (
        <form className="form" onSubmit={(e) => void submit(e)} noValidate aria-labelledby="car-form-title">
          <h3 id="car-form-title" style={{ margin: 0 }}>Add a car</h3>
          {fail && <p className="form-banner bad" role="alert">Could not add the car: {fail}</p>}
          <fieldset className="form-section">
            <legend>The car</legend>
            <div className="form-grid">
              <Field id="car-label" label="Name" required error={errs.label} hint="How staff see it on the board, e.g. Mercedes E-Class (black).">
                <input value={f.label} maxLength={80} autoFocus onChange={(e) => set("label", e.target.value)} onBlur={() => setErrs({ ...errs, label: validate().label })} />
              </Field>
              <Field id="car-kind" label="Type" required>
                <select value={f.kind} onChange={(e) => set("kind", e.target.value)}>
                  {KINDS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
                </select>
              </Field>
              <Field id="car-plate" label="Licence plate" error={errs.plate} hint="Sent to the guest with the chauffeur's details. You can add it later.">
                <input value={f.plate} maxLength={20} autoCapitalize="characters" placeholder="AA-00-BB" style={{ textTransform: "uppercase" }}
                  onChange={(e) => set("plate", e.target.value)} onBlur={() => setErrs({ ...errs, plate: validate().plate })} />
              </Field>
            </div>
          </fieldset>
          <fieldset className="form-section">
            <legend>Seats and features</legend>
            <small className="hint">Dispatch warns you when a booking needs more seats or a feature this car lacks.</small>
            <div className="form-grid">
              <Field id="car-seats" label="Passenger seats" error={errs.seats} hint="Leave empty if you are not sure.">
                <input type="number" inputMode="numeric" min={0} max={80} step={1} value={f.seats}
                  onChange={(e) => set("seats", e.target.value)} onBlur={() => setErrs({ ...errs, seats: validate().seats })} />
              </Field>
              <Field id="car-features" label="Features" error={errs.features} hint="Separate with commas, e.g. child seat, wifi, wheelchair access.">
                <input value={f.features} onChange={(e) => set("features", e.target.value)} onBlur={() => setErrs({ ...errs, features: validate().features })} />
              </Field>
            </div>
          </fieldset>
          <div className="form-actions">
            <button type="submit" disabled={busy}>{busy ? "Adding…" : "Add car"}</button>
            <button type="button" className="secondary" onClick={() => { setOpen(false); setF(empty); setErrs({}); setFail(""); listRef.current?.focus(); }}>Cancel</button>
          </div>
        </form>
      )}
      <div className="res-list">
        <PagedList items={rows} empty={<p className="muted">No cars yet. Add your first car to start assigning trips.</p>} render={(c) => (
          <div key={c.id} className={`res-item${isNew(c.id) ? " new" : ""}${c.active ? "" : " off"}`} tabIndex={-1} ref={(el) => { refs.current[c.id] = el; }}>
            <div className="res-top">
              <div>
                <span className="res-name">{c.label}</span>{" "}
                <span className="badge">{kindName(c.kind)}</span>{" "}
                {!c.active && <span className="badge warn">Switched off</span>}{" "}
                {c.partner_id && <span className="badge">Partner's car</span>}{" "}
                {isNew(c.id) && <span className="badge good">Just added</span>}
              </div>
              {editing !== c.id && (
                <div className="res-actions">
                  <button type="button" className="secondary small" onClick={() => setEditing(c.id)}>Edit</button>
                  <button type="button" className="secondary small" disabled={life.busy === c.id} aria-label={`${c.active ? "Switch off" : "Switch on"} ${c.label}`}
                    onClick={() => void life.toggle(c.id, c.label, !c.active)}>{c.active ? "Switch off" : "Switch on"}</button>
                  <button type="button" className="danger secondary small" disabled={life.busy === c.id} aria-label={`Remove ${c.label}`}
                    onClick={() => void life.remove(c.id, c.label)}>Remove</button>
                </div>
              )}
            </div>
            <p className="res-meta">
              <span>{c.plate ? <>Plate <strong>{c.plate}</strong></> : <span className="missing">No plate</span>}</span>
              <span>{c.capacity ? `${c.capacity} seats` : <span className="missing">Seats not set</span>}</span>
              {c.features?.length ? <span>{c.features.join(", ")}</span> : null}
            </p>
            {editing === c.id && <EditCar car={c} onClose={() => { setEditing(""); refs.current[c.id]?.focus(); }}
              onSaved={async () => { setEditing(""); setDone(`${c.label} was saved.`); focus(c.id); await onChanged(); }} onError={onError} />}
          </div>
        )} />
      </div>
    </div>
  );
}

function EditCar({ car, onClose, onSaved }: { car: FleetResource; onClose: () => void; onSaved: () => Promise<void>; onError: (m: string) => void }) {
  const [plate, setPlate] = useState(car.plate ?? "");
  const [seats, setSeats] = useState(car.capacity ? String(car.capacity) : "");
  const [features, setFeatures] = useState((car.features ?? []).join(", "));
  const [errs, setErrs] = useState<Errs>({});
  const [busy, setBusy] = useState(false);
  const [fail, setFail] = useState("");
  const p = `edit-car-${car.id}`;
  async function save(e: FormEvent) {
    e.preventDefault();
    const v = { plate: checkPlate(plate), seats: checkSeats(seats), features: checkFeatures(features) };
    setErrs(v);
    if (firstError(v)) return;
    setBusy(true); setFail("");
    try {
      if (plate.trim().toUpperCase() !== (car.plate ?? "")) await api.put(`/v1/dispatch/fleet/${car.id}/plate`, { plate: plate.trim() });
      const feats = splitList(features);
      if (Number(seats || "0") !== (car.capacity ?? 0) || feats.join(",") !== (car.features ?? []).join(",")) {
        await api.put(`/v1/dispatch/fleet/${car.id}/details`, { capacity: Number(seats || "0"), features: feats });
      }
      await onSaved();
    } catch (err) { setFail(apiMessage(err)); } finally { setBusy(false); }
  }
  return (
    <form className="form" onSubmit={(e) => void save(e)} noValidate aria-label={`Edit ${car.label}`}>
      {fail && <p className="form-banner bad" role="alert">Could not save: {fail}</p>}
      <div className="form-grid">
        <Field id={`${p}-plate`} label="Licence plate" error={errs.plate} hint="Empty removes it.">
          <input value={plate} maxLength={20} autoFocus style={{ textTransform: "uppercase" }} onChange={(e) => setPlate(e.target.value)} />
        </Field>
        <Field id={`${p}-seats`} label="Passenger seats" error={errs.seats}>
          <input type="number" inputMode="numeric" min={0} max={80} value={seats} onChange={(e) => setSeats(e.target.value)} />
        </Field>
        <Field id={`${p}-features`} label="Features" span2 error={errs.features} hint="Separate with commas.">
          <input value={features} onChange={(e) => setFeatures(e.target.value)} />
        </Field>
      </div>
      <div className="form-actions">
        <button type="submit" disabled={busy}>{busy ? "Saving…" : "Save"}</button>
        <button type="button" className="secondary" onClick={onClose}>Cancel</button>
      </div>
    </form>
  );
}

// ───────── Chauffeurs ─────────

function VehiclePicker({ fleet, value, onChange }: { fleet: FleetResource[]; value: string[]; onChange: (v: string[]) => void }) {
  // Only cars in use are offered, each plate once (manual bug #22). A switched-off car already ticked stays
  // listed, marked, so it can be unticked.
  const seen = new Set<string>();
  const own = fleet.filter((f) => !f.partner_id && (f.active || value.includes(f.id))).filter((f) => {
    const k = (f.plate || f.label || f.id).replace(/\s+/g, "").toUpperCase();
    if (seen.has(k) && !value.includes(f.id)) return false;
    seen.add(k);
    return true;
  });
  if (own.length === 0) return <p className="muted" style={{ margin: 0 }}>Add cars first to limit which ones this chauffeur drives.</p>;
  return (
    <div className="check-list" role="group" aria-label="Cars this chauffeur may drive">
      {own.map((f) => (
        <label key={f.id}>
          <input type="checkbox" checked={value.includes(f.id)}
            onChange={(e) => onChange(e.target.checked ? [...value, f.id] : value.filter((x) => x !== f.id))} />
          {f.label}{f.plate ? ` · ${f.plate}` : ""}{!f.active && <span className="muted"> (switched off)</span>}
        </label>
      ))}
    </div>
  );
}

function Chauffeurs({ crew, fleet, onChanged, onError }: {
  crew: CrewMember[]; fleet: FleetResource[]; onChanged: () => Promise<void>; onError: (m: string) => void;
}) {
  const empty = { name: "", phone: "", email: "", languages: "", styles: [] as string[], certs: "", vehicles: [] as string[], photo: "" };
  const [open, setOpen] = useState(false);
  const [f, setF] = useState(empty);
  const [errs, setErrs] = useState<Errs>({});
  const [busy, setBusy] = useState(false);
  const [fail, setFail] = useState("");
  const [done, setDone] = useState("");
  const [added, setAdded] = useState<string[]>([]);
  const [editing, setEditing] = useState("");
  const [vetBusy, setVetBusy] = useState("");
  const { refs, focus, isNew } = useFocusNew(added);
  const listRef = useRef<HTMLHeadingElement>(null);
  const life = useLifecycle("crew", onChanged, onError, setDone);

  function validate(v = f): Errs {
    return { name: v.name.trim() ? (v.name.trim().length > 120 ? "Up to 120 characters." : "") : "Enter the chauffeur's full name.",
      phone: checkPhone(v.phone), email: checkEmail(v.email) };
  }
  const set = <K extends keyof typeof empty>(k: K, val: (typeof empty)[K]) => {
    const next = { ...f, [k]: val };
    setF(next);
    if (errs[k as string]) setErrs({ ...errs, [k]: validate(next)[k as string] });
  };
  const blur = (k: string) => () => setErrs({ ...errs, [k]: validate()[k] });

  async function submit(e: FormEvent) {
    e.preventDefault();
    const v = validate();
    setErrs(v);
    if (firstError(v)) { document.getElementById(`crew-${Object.keys(v).find((k) => v[k])}`)?.focus(); return; }
    setBusy(true); setFail("");
    try {
      const c = await api.post<CrewMember>("/v1/dispatch/crew", {
        full_name: f.name.trim(), phone: cleanPhone(f.phone), certificates: splitList(f.certs),
        languages: splitList(f.languages).map((x) => x.toLowerCase()), styles: f.styles,
      });
      if (f.email.trim() || f.vehicles.length) await api.put(`/v1/dispatch/crew/${c.id}/details`, { email: f.email.trim(), vehicle_ids: f.vehicles });
      if (f.photo) await api.put(`/v1/dispatch/crew/${c.id}/photo`, { photo_url: f.photo });
      setAdded((a) => [c.id, ...a]);
      setDone(`${c.full_name} was added. Mark them vetted once checked; only vetted chauffeurs can be given trips.`);
      setF(empty); setErrs({}); setOpen(false);
      focus(c.id);
      await onChanged();
    } catch (err) { setFail(apiMessage(err)); } finally { setBusy(false); }
  }

  async function setVetted(c: CrewMember, vetted: boolean) {
    setVetBusy(c.id);
    try { await api.put(`/v1/dispatch/crew/${c.id}/vetting`, { vetted }); await onChanged(); }
    catch (err) { onError(apiMessage(err)); } finally { setVetBusy(""); }
  }

  const carNames = (ids?: string[]) => fleet.filter((x) => ids?.includes(x.id)).map((x) => x.label).join(", ");
  const rows = addedFirst(crew, added);
  return (
    <div className="card">
      <div className="res-head">
        <h2 ref={listRef} tabIndex={-1}>Chauffeurs ({crew.length})</h2>
        {!open && <button type="button" onClick={() => { setOpen(true); setDone(""); }}>+ Add chauffeur</button>}
      </div>
      {done && <p className="form-banner" role="status">{done} <button type="button" className="secondary small" onClick={() => setDone("")}>Dismiss</button></p>}
      {open && (
        <form className="form" onSubmit={(e) => void submit(e)} noValidate aria-labelledby="crew-form-title">
          <h3 id="crew-form-title" style={{ margin: 0 }}>Add a chauffeur</h3>
          {fail && <p className="form-banner bad" role="alert">Could not add the chauffeur: {fail}</p>}
          <fieldset className="form-section">
            <legend>Contact</legend>
            <div className="form-grid">
              <Field id="crew-name" label="Full name" required error={errs.name} span2>
                <input value={f.name} maxLength={120} autoComplete="off" autoFocus onChange={(e) => set("name", e.target.value)} onBlur={blur("name")} />
              </Field>
              <Field id="crew-phone" label="Mobile phone" error={errs.phone} hint="With the country code. The guest gets it with the chauffeur's details.">
                <input type="tel" inputMode="tel" autoComplete="off" placeholder="+351 912 345 678" value={f.phone}
                  onChange={(e) => set("phone", e.target.value)} onBlur={blur("phone")} />
              </Field>
              <Field id="crew-email" label="E-mail" error={errs.email} hint="Where job e-mails go.">
                <input type="email" inputMode="email" autoComplete="off" placeholder="name@example.com" value={f.email}
                  onChange={(e) => set("email", e.target.value)} onBlur={blur("email")} />
              </Field>
              <div className="field span-2">
                <span style={{ fontSize: 13, fontWeight: 600 }}>Photo</span>
                <ImageUpload label="Photo" url={f.photo} onChange={(u) => set("photo", u)} onError={setFail} />
                <small className="hint">Shown in the guest's "chauffeur assigned" e-mail. PNG or JPEG, up to 2 MB.</small>
              </div>
            </div>
          </fieldset>
          <fieldset className="form-section">
            <legend>Matching</legend>
            <small className="hint">Used to suggest the best chauffeur for each guest.</small>
            <div className="form-grid">
              <Field id="crew-languages" label="Languages spoken" hint="Language codes, separated by commas, e.g. en, pt, fr.">
                <input value={f.languages} autoComplete="off" onChange={(e) => set("languages", e.target.value)} />
              </Field>
              <Field id="crew-certs" label="Certificates" hint="Separate with commas, e.g. TVDE, first aid.">
                <input value={f.certs} autoComplete="off" onChange={(e) => set("certs", e.target.value)} />
              </Field>
              <fieldset className="field span-2" style={{ border: 0, padding: 0, margin: 0 }}>
                <legend style={{ fontSize: 13, fontWeight: 600, padding: 0, marginBottom: 6 }}>Conversation style</legend>
                <div className="check-list">
                  {STYLES.map(([v, l]) => (
                    <label key={v}><input type="checkbox" checked={f.styles.includes(v)}
                      onChange={(e) => set("styles", e.target.checked ? [...f.styles, v] : f.styles.filter((x) => x !== v))} />{l}</label>
                  ))}
                </div>
              </fieldset>
            </div>
          </fieldset>
          <fieldset className="form-section">
            <legend>Cars they may drive</legend>
            <small className="hint">Tick none to let them drive any of your cars.</small>
            <VehiclePicker fleet={fleet} value={f.vehicles} onChange={(v) => set("vehicles", v)} />
          </fieldset>
          <p className="muted" style={{ margin: 0 }}>New chauffeurs start as not vetted. Mark them vetted after your checks to give them trips.</p>
          <div className="form-actions">
            <button type="submit" disabled={busy}>{busy ? "Adding…" : "Add chauffeur"}</button>
            <button type="button" className="secondary" onClick={() => { setOpen(false); setF(empty); setErrs({}); setFail(""); listRef.current?.focus(); }}>Cancel</button>
          </div>
        </form>
      )}
      <div className="res-list">
        <PagedList items={rows} empty={<p className="muted">No chauffeurs yet.</p>} render={(c) => (
          <div key={c.id} className={`res-item${isNew(c.id) ? " new" : ""}${c.active ? "" : " off"}`} tabIndex={-1} ref={(el) => { refs.current[c.id] = el; }}>
            <div className="res-top">
              <div>
                <span className="res-name">{c.full_name}</span>{" "}
                {c.vetted ? <span className="badge good">Vetted</span> : <span className="badge warn">Not vetted</span>}{" "}
                {!c.active && <span className="badge warn">Switched off</span>}{" "}
                {isNew(c.id) && <span className="badge good">Just added</span>}
              </div>
              <div className="res-actions">
                {c.vetted
                  ? <button type="button" className="secondary small" disabled={vetBusy === c.id} onClick={() => void setVetted(c, false)}>Remove vetting</button>
                  : <button type="button" className="small" disabled={vetBusy === c.id} onClick={() => void setVetted(c, true)}>Mark vetted</button>}
                {editing !== c.id && <button type="button" className="secondary small" onClick={() => setEditing(c.id)}>Edit</button>}
                <button type="button" className="secondary small" disabled={life.busy === c.id} aria-label={`${c.active ? "Switch off" : "Switch on"} ${c.full_name}`}
                  onClick={() => void life.toggle(c.id, c.full_name, !c.active)}>{c.active ? "Switch off" : "Switch on"}</button>
                <button type="button" className="danger secondary small" disabled={life.busy === c.id} aria-label={`Remove ${c.full_name}`}
                  onClick={() => void life.remove(c.id, c.full_name)}>Remove</button>
              </div>
            </div>
            <p className="res-meta">
              <span>{c.phone || <span className="missing">No phone</span>}</span>
              <span>{c.email || <span className="missing">No e-mail</span>}</span>
              <span>{c.vehicle_ids?.length ? `Drives ${carNames(c.vehicle_ids)}` : "Drives any car"}</span>
              {c.languages?.length ? <span>Speaks {c.languages.join(", ")}</span> : null}
              {c.styles?.length ? <span><span>Style:</span> {c.styles.map((v, i) => <span key={v}>{i > 0 && " / "}<span>{styleLabel(v)}</span></span>)}</span> : null}
              {c.certificates?.length ? <span>{c.certificates.join(", ")}</span> : null}
            </p>
            {editing === c.id && <EditChauffeur c={c} fleet={fleet} onClose={() => { setEditing(""); refs.current[c.id]?.focus(); }}
              onSaved={async () => { setEditing(""); setDone(`${c.full_name} was saved.`); focus(c.id); await onChanged(); }} />}
          </div>
        )} />
      </div>
    </div>
  );
}

function EditChauffeur({ c, fleet, onClose, onSaved }: { c: CrewMember; fleet: FleetResource[]; onClose: () => void; onSaved: () => Promise<void> }) {
  const [phone, setPhone] = useState(c.phone ?? "");
  const [email, setEmail] = useState(c.email ?? "");
  const [photo, setPhoto] = useState(c.photo_url ?? "");
  const [vehicles, setVehicles] = useState<string[]>(c.vehicle_ids ?? []);
  const [errs, setErrs] = useState<Errs>({});
  const [busy, setBusy] = useState(false);
  const [fail, setFail] = useState("");
  const p = `edit-crew-${c.id}`;
  async function save(e: FormEvent) {
    e.preventDefault();
    const v = { phone: checkPhone(phone), email: checkEmail(email) };
    setErrs(v);
    if (firstError(v)) return;
    setBusy(true); setFail("");
    try {
      if (cleanPhone(phone) !== (c.phone ?? "")) await api.put(`/v1/dispatch/crew/${c.id}/phone`, { phone: cleanPhone(phone) });
      if (email.trim() !== (c.email ?? "") || [...vehicles].sort().join() !== [...(c.vehicle_ids ?? [])].sort().join()) {
        await api.put(`/v1/dispatch/crew/${c.id}/details`, { email: email.trim(), vehicle_ids: vehicles });
      }
      if (photo.trim() !== (c.photo_url ?? "")) await api.put(`/v1/dispatch/crew/${c.id}/photo`, { photo_url: photo.trim() });
      await onSaved();
    } catch (err) { setFail(apiMessage(err)); } finally { setBusy(false); }
  }
  return (
    <form className="form" onSubmit={(e) => void save(e)} noValidate aria-label={`Edit ${c.full_name}`}>
      {fail && <p className="form-banner bad" role="alert">Could not save: {fail}</p>}
      <div className="form-grid">
        <Field id={`${p}-phone`} label="Mobile phone" error={errs.phone} hint="With the country code. Empty removes it.">
          <input type="tel" inputMode="tel" autoFocus placeholder="+351 912 345 678" value={phone} onChange={(e) => setPhone(e.target.value)} />
        </Field>
        <Field id={`${p}-email`} label="E-mail for job e-mails" error={errs.email}>
          <input type="email" inputMode="email" placeholder="name@example.com" value={email} onChange={(e) => setEmail(e.target.value)} />
        </Field>
        <div className="field span-2">
          <span style={{ fontSize: 13, fontWeight: 600 }}>Photo</span>
          <ImageUpload label="Photo" url={photo} onChange={setPhoto} onError={setFail} />
          {photo && <button type="button" className="link" style={{ alignSelf: "flex-start" }} onClick={() => setPhoto("")}>Remove photo</button>}
        </div>
        <div className="field span-2">
          <span style={{ fontSize: 13, fontWeight: 600 }}>Cars they may drive</span>
          <VehiclePicker fleet={fleet} value={vehicles} onChange={setVehicles} />
          <small className="hint">Tick none to let them drive any of your cars.</small>
        </div>
      </div>
      <div className="form-actions">
        <button type="submit" disabled={busy}>{busy ? "Saving…" : "Save"}</button>
        <button type="button" className="secondary" onClick={onClose}>Cancel</button>
      </div>
    </form>
  );
}
