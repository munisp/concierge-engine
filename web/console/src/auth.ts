// Keycloak sign-in for the staff console.
//
// The deployment serves /auth-config.json ({url, realm, clientId}). Without it
// the console runs as before (local development, no sign-in). Pages opened
// from signed links (/track, /chauffeur, /partner) never ask for sign-in:
// their token is the credential.
//
// Token claims (set by the realm): org_id / org_name = the business the user
// belongs to; realm role = one of viewer, chauffeur, dispatcher, concierge,
// tenant-owner, platform-admin, or partner (a hotel or referral partner's
// staff: the token also carries partner_id, and they get the partner desk
// instead of the console). core-api enforces all of this; the console only
// uses it to show the right things.
import Keycloak from "keycloak-js";

export type Session = {
  username: string;
  name: string;
  role: string;
  orgId: string;
  orgName: string;
  isPlatformAdmin: boolean;
  isPartner: boolean;
};

type AuthConfig = { url: string; realm: string; clientId: string };

const PUBLIC_PAGES = ["/track", "/chauffeur", "/partner", "/register"];
const APP_ROLES = ["platform-admin", "tenant-owner", "concierge", "dispatcher", "finance", "marketing", "chauffeur", "viewer", "partner"];

let kc: Keycloak | null = null;
let session: Session | null = null;

export function isPublicPage(path = window.location.pathname): boolean {
  return PUBLIC_PAGES.some((p) => path === p || path.startsWith(p + "/"));
}

async function loadConfig(): Promise<AuthConfig | null> {
  try {
    const r = await fetch("/auth-config.json", { cache: "no-store" });
    if (!r.ok || !(r.headers.get("content-type") ?? "").includes("json")) return null;
    const c = (await r.json()) as AuthConfig;
    return c.url && c.realm && c.clientId ? c : null;
  } catch {
    return null;
  }
}

/** Signs the user in (redirecting to Keycloak if needed). Resolves to the
 *  session, or null when sign-in is not configured or not needed here. */
export async function initAuth(): Promise<Session | null> {
  if (isPublicPage()) return null;
  const cfg = await loadConfig();
  if (!cfg) return null;
  kc = new Keycloak(cfg);
  await kc.init({ onLoad: "login-required", pkceMethod: "S256", checkLoginIframe: false });
  const t = (kc.tokenParsed ?? {}) as Record<string, unknown>;
  const str = (k: string) => (typeof t[k] === "string" ? (t[k] as string) : "");
  // Same rule as core-api: an explicit "role" claim, else the first realm
  // role the app knows (Keycloak's own default roles are skipped).
  const realmRoles = ((t["realm_access"] as { roles?: string[] } | undefined)?.roles ?? []);
  const role = str("role") || realmRoles.find((r) => APP_ROLES.includes(r)) || "";
  session = {
    username: str("preferred_username"),
    name: str("name") || str("preferred_username"),
    role,
    orgId: str("org_id"),
    orgName: str("org_name"),
    isPlatformAdmin: role === "platform-admin",
    isPartner: role === "partner",
  };
  return session;
}

export function getSession(): Session | null {
  return session;
}

/** Authorization header for API calls, refreshing the token when it is
 *  about to expire. Empty when sign-in is not in use. */
export async function authHeaders(): Promise<Record<string, string>> {
  if (!kc) return {};
  try {
    await kc.updateToken(30);
  } catch {
    await kc.login();
    throw new Error("Your session ended. Please sign in again.");
  }
  return kc.token ? { Authorization: `Bearer ${kc.token}` } : {};
}

/** Called when the API answers 401: the session is gone, sign in again. */
export function signInAgain(): void {
  void kc?.login();
}

export function signOut(): void {
  void kc?.logout({ redirectUri: window.location.origin + "/" });
}

/** Roles that may change things (the server's "write" scope). True when sign-in is off. */
export function canWrite(): boolean {
  const r = session?.role;
  return !r || !["viewer", "chauffeur"].includes(r);
}

/** Owner-level actions (AI autonomy dial, a client's full data export). True when sign-in is off. */
export function isOwner(): boolean {
  const r = session?.role;
  return !r || r === "tenant-owner" || r === "platform-admin";
}
