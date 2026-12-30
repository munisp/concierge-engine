// Shared by Register your business (public) and the platform admin's Businesses page.
export const COUNTRIES: [string, string, string, string][] = [
  // code, name, currency, time zone
  ["PT", "Portugal", "EUR", "Europe/Lisbon"], ["ES", "Spain", "EUR", "Europe/Madrid"], ["FR", "France", "EUR", "Europe/Paris"],
  ["IT", "Italy", "EUR", "Europe/Rome"], ["DE", "Germany", "EUR", "Europe/Berlin"], ["NL", "Netherlands", "EUR", "Europe/Amsterdam"],
  ["IE", "Ireland", "EUR", "Europe/Dublin"], ["GB", "United Kingdom", "GBP", "Europe/London"], ["NG", "Nigeria", "NGN", "Africa/Lagos"],
  ["GH", "Ghana", "GHS", "Africa/Accra"], ["KE", "Kenya", "KES", "Africa/Nairobi"], ["ZA", "South Africa", "ZAR", "Africa/Johannesburg"],
  ["AE", "United Arab Emirates", "AED", "Asia/Dubai"], ["US", "United States", "USD", "America/New_York"],
];
export const CURRENCIES = ["EUR", "GBP", "NGN", "GHS", "KES", "ZAR", "AED", "USD"];

export type RegForm = {
  business_name: string; country: string; currency: string; time_zone: string; owner_name: string; email: string;
  phone: string; website: string; fleet_size: string; note: string; company_fax: string;
};
export const emptyForm = (): RegForm => ({ business_name: "", country: "PT", currency: "EUR", time_zone: "Europe/Lisbon",
  owner_name: "", email: "", phone: "", website: "", fleet_size: "", note: "", company_fax: "" });
export const toBody = (f: RegForm) => ({ ...f, fleet_size: f.fleet_size ? Number(f.fleet_size) : 0 });

/** Reads a server answer: ok, or the message and the field it is about. */
export async function readAnswer(r: Response): Promise<{ ok: boolean; data?: any; message?: string; field?: string }> {
  const j = await r.json().catch(() => ({}));
  if (r.ok) return { ok: true, data: j };
  if (r.status === 429) return { ok: false, message: "Too many tries. Please wait a minute and try again." };
  return { ok: false, message: j?.error?.message || `Something went wrong (${r.status}). Please try again.`, field: j?.error?.field };
}
