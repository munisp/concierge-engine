// Plain words for codes the server uses (manual bugs #13–#18, 2026-12-31). The codes stay as they are in the
// data and the API; only what a person reads changes.

export const TRIP_STATUS: Record<string, string> = {
  UNASSIGNED: "No chauffeur yet",
  ASSIGNED: "Chauffeur assigned",
  ACKNOWLEDGED: "Chauffeur confirmed",
  PARTNER_ACCEPTED: "Partner accepted",
  PARTNER_DECLINED: "Partner declined",
  EN_ROUTE_TO_PICKUP: "On the way to pick-up",
  ARRIVED: "Arrived at pick-up",
  PASSENGER_ON_BOARD: "Guest on board",
  IN_TRIP: "Trip in progress",
  COMPLETED_TRIP: "Trip completed",
  CANCELLED_TRIP: "Trip cancelled",
  NO_SHOW: "Guest didn't show",
};

/** The next step's button text on the dispatch board. */
export const TRIP_NEXT: Record<string, string> = {
  EN_ROUTE_TO_PICKUP: "On the way to pick-up",
  ARRIVED: "Arrived at pick-up",
  PASSENGER_ON_BOARD: "Guest on board",
  IN_TRIP: "Trip started",
  COMPLETED_TRIP: "Trip completed",
};

const words = (code: string) => {
  const w = code.replace(/[_-]+/g, " ").trim().toLowerCase();
  return w ? w[0].toUpperCase() + w.slice(1) : code;
};

export const tripStatus = (s: string) => TRIP_STATUS[s] ?? words(s);

const CLASS: Record<string, string> = {
  BUSINESS_SEDAN: "Business sedan", FIRST_CLASS: "First class", FIRST_CLASS_SEDAN: "First-class sedan",
  LUXURY_SEDAN: "Luxury sedan", EXECUTIVE_SEDAN: "Executive sedan", BUSINESS_VAN: "Business van",
  EXECUTIVE_VAN: "Executive van", LUXURY_SUV: "Luxury SUV", SUV: "SUV", VAN: "Van", MPV: "People carrier",
  SEDAN: "Sedan", MINIBUS: "Minibus", ELECTRIC: "Electric",
};

/** A car class as people say it: "BUSINESS_SEDAN" → "Business sedan". Free text is left alone. */
export function carClass(c?: string): string {
  if (!c) return "";
  const k = c.trim().toUpperCase().replace(/[\s-]+/g, "_");
  if (CLASS[k]) return CLASS[k];
  return /^[A-Z0-9_]+$/.test(c) ? words(c).replace(/\bsuv\b/i, "SUV") : c;
}

/** Time zones by the city people know them by. */
export const ZONE_LABEL: Record<string, string> = {
  "Europe/Lisbon": "Lisbon (Portugal)", "Europe/London": "London (UK)", "Europe/Madrid": "Madrid (Spain)",
  "Europe/Paris": "Paris (France)", "Europe/Berlin": "Berlin (Germany)", "Africa/Lagos": "Lagos (Nigeria)",
  "Africa/Accra": "Accra (Ghana)", "Africa/Nairobi": "Nairobi (Kenya)", "Africa/Johannesburg": "Johannesburg (South Africa)",
  "Asia/Dubai": "Dubai (UAE)", "America/New_York": "New York (USA)", "America/Sao_Paulo": "São Paulo (Brazil)",
  "Atlantic/Madeira": "Madeira (Portugal)", "Atlantic/Azores": "Azores (Portugal)", UTC: "UTC",
};
export const zoneLabel = (z: string) => ZONE_LABEL[z] ?? z.replace(/_/g, " ");

/** Languages a client may read their messages in. */
export const LOCALES: [string, string][] = [
  ["pt-PT", "Portuguese (Portugal)"], ["en-GB", "English (UK)"], ["en-US", "English (US)"], ["es-ES", "Spanish"],
  ["fr-FR", "French"], ["de-DE", "German"], ["it-IT", "Italian"], ["pt-BR", "Portuguese (Brazil)"], ["en-NG", "English (Nigeria)"],
];
