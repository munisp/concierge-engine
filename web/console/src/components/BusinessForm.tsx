import type { ReactNode } from "react";
import { COUNTRIES, CURRENCIES, type RegForm } from "../registerShared";

// The fields this form shows; an error about one of them is shown next to it, any other error by the caller.
export const BUSINESS_FIELDS = ["business_name", "country", "currency", "time_zone", "fleet_size", "owner_name", "email", "phone", "website", "note"];

// Outside the form so React keeps the same inputs (and focus) between keystrokes.
function Field({ k, label, req, wide, hint, field, message, children }: {
  k: string; label: string; req?: boolean; wide?: boolean; hint?: string; field?: string; message?: string; children: ReactNode;
}) {
  return (
    <div className={wide ? "field span-2" : "field"}>
      <label htmlFor={`bf-${k}`}>{label}{req && <span className="req" aria-hidden="true"> *</span>}</label>
      {children}
      {hint && field !== k && <small className="hint">{hint}</small>}
      {field === k && message && <small className="field-error" id={`bf-${k}-err`} role="alert">{message}</small>}
    </div>
  );
}

// The business + owner fields, used on Register your business and on the platform admin's New business.
export default function BusinessForm({ f, set, field, message, full }: {
  f: RegForm; set: (p: Partial<RegForm>) => void; field?: string; message?: string; full?: boolean;
}) {
  const err = (k: string) => (field === k ? { "aria-invalid": true as const, "aria-describedby": `bf-${k}-err` } : {});
  const pick = (code: string) => {
    const c = COUNTRIES.find((x) => x[0] === code);
    set(c ? { country: code, currency: c[2], time_zone: c[3] } : { country: code });
  };
  return (
    <>
      <fieldset className="form-section">
        <legend>The business</legend>
        <div className="form-grid">
          <Field field={field} message={message} k="business_name" label="Business name" req wide>
            <input id="bf-business_name" required autoComplete="organization" value={f.business_name}
              onChange={(e) => set({ business_name: e.target.value })} {...err("business_name")} />
          </Field>
          <Field field={field} message={message} k="country" label="Country" req hint="Sets the currency and time zone; you can change them.">
            <select id="bf-country" value={f.country} onChange={(e) => pick(e.target.value)} {...err("country")}>
              {COUNTRIES.map(([c, n]) => <option key={c} value={c}>{n}</option>)}</select>
          </Field>
          <Field field={field} message={message} k="currency" label="Currency" req>
            <select id="bf-currency" value={f.currency} onChange={(e) => set({ currency: e.target.value })} {...err("currency")}>
              {CURRENCIES.map((c) => <option key={c}>{c}</option>)}</select>
          </Field>
          <Field field={field} message={message} k="time_zone" label="Time zone" req>
            <select id="bf-time_zone" value={f.time_zone} onChange={(e) => set({ time_zone: e.target.value })} {...err("time_zone")}>
              {[...new Set(COUNTRIES.map((c) => c[3]))].map((z) => <option key={z}>{z}</option>)}</select>
          </Field>
          <Field field={field} message={message} k="fleet_size" label="Cars in your fleet" hint="Roughly; a number.">
            <input id="bf-fleet_size" inputMode="numeric" pattern="[0-9]*" placeholder="e.g. 6" value={f.fleet_size}
              onChange={(e) => set({ fleet_size: e.target.value.replace(/\D/g, "") })} {...err("fleet_size")} />
          </Field>
          <Field field={field} message={message} k="website" label="Website">
            <input id="bf-website" type="url" placeholder="https://…" value={f.website} onChange={(e) => set({ website: e.target.value })} {...err("website")} />
          </Field>
        </div>
      </fieldset>
      <fieldset className="form-section">
        <legend>{full ? "The owner" : "You"}</legend>
        <div className="form-grid">
          <Field field={field} message={message} k="owner_name" label={full ? "Owner's full name" : "Your full name"} req wide>
            <input id="bf-owner_name" required autoComplete="name" value={f.owner_name}
              onChange={(e) => set({ owner_name: e.target.value })} {...err("owner_name")} />
          </Field>
          <Field field={field} message={message} k="email" label={full ? "Owner's e-mail" : "Your e-mail"} req hint={full ? "This is their login." : "This is your login."}>
            <input id="bf-email" required type="email" autoComplete="email" value={f.email}
              onChange={(e) => set({ email: e.target.value })} {...err("email")} />
          </Field>
          <Field field={field} message={message} k="phone" label="Phone">
            <input id="bf-phone" type="tel" autoComplete="tel" placeholder="+351 …" value={f.phone} onChange={(e) => set({ phone: e.target.value })} {...err("phone")} />
          </Field>
          {!full && <Field field={field} message={message} k="note" label="Tell us about your business" wide hint="Optional.">
            <textarea id="bf-note" rows={3} value={f.note} onChange={(e) => set({ note: e.target.value })} {...err("note")} />
          </Field>}
        </div>
      </fieldset>
      {/* Left empty by people; form robots fill it. */}
      <label className="reg-trap" aria-hidden="true">Fax<input tabIndex={-1} autoComplete="off" value={f.company_fax}
        onChange={(e) => set({ company_fax: e.target.value })} /></label>
    </>
  );
}
