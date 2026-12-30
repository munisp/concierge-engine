import { COUNTRIES, CURRENCIES, type RegForm } from "../registerShared";

// The business + owner fields, used on Register your business and on the platform admin's New business.
export default function BusinessForm({ f, set, field, full }: {
  f: RegForm; set: (p: Partial<RegForm>) => void; field?: string; full?: boolean;
}) {
  const err = (k: string) => (field === k ? { "aria-invalid": true as const } : {});
  const pick = (code: string) => {
    const c = COUNTRIES.find((x) => x[0] === code);
    set(c ? { country: code, currency: c[2], time_zone: c[3] } : { country: code });
  };
  return (
    <div className="reg-grid">
      <label className="reg-wide">Business name<input required autoComplete="organization" value={f.business_name}
        onChange={(e) => set({ business_name: e.target.value })} {...err("business_name")} /></label>
      <label>Country<select value={f.country} onChange={(e) => pick(e.target.value)} {...err("country")}>
        {COUNTRIES.map(([c, n]) => <option key={c} value={c}>{n}</option>)}</select></label>
      <label>Currency<select value={f.currency} onChange={(e) => set({ currency: e.target.value })} {...err("currency")}>
        {CURRENCIES.map((c) => <option key={c}>{c}</option>)}</select></label>
      <label>Time zone<select value={f.time_zone} onChange={(e) => set({ time_zone: e.target.value })} {...err("time_zone")}>
        {[...new Set(COUNTRIES.map((c) => c[3]))].map((z) => <option key={z}>{z}</option>)}</select></label>
      <label>Cars in your fleet<input inputMode="numeric" pattern="[0-9]*" placeholder="e.g. 6" value={f.fleet_size}
        onChange={(e) => set({ fleet_size: e.target.value.replace(/\D/g, "") })} {...err("fleet_size")} /></label>
      <label className="reg-wide">{full ? "Owner's full name" : "Your full name"}<input required autoComplete="name" value={f.owner_name}
        onChange={(e) => set({ owner_name: e.target.value })} {...err("owner_name")} /></label>
      <label>{full ? "Owner's e-mail (their login)" : "Your e-mail (your login)"}<input required type="email" autoComplete="email" value={f.email}
        onChange={(e) => set({ email: e.target.value })} {...err("email")} /></label>
      <label>Phone<input type="tel" autoComplete="tel" placeholder="+351 …" value={f.phone} onChange={(e) => set({ phone: e.target.value })} /></label>
      <label className="reg-wide">Website<input type="url" placeholder="https://…" value={f.website} onChange={(e) => set({ website: e.target.value })} /></label>
      {!full && <label className="reg-wide">Tell us about your business (optional)<textarea rows={3} value={f.note}
        onChange={(e) => set({ note: e.target.value })} {...err("note")} /></label>}
      {/* Left empty by people; form robots fill it. */}
      <label className="reg-trap" aria-hidden="true">Fax<input tabIndex={-1} autoComplete="off" value={f.company_fax}
        onChange={(e) => set({ company_fax: e.target.value })} /></label>
    </div>
  );
}
