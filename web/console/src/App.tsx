import React, { useEffect, useState } from "react";
import { NavLink, Navigate, Route, Routes, useLocation } from "react-router-dom";
import { api, getTenantId, setTenantId } from "./api";
import { canWrite, getSession, signOut } from "./auth";
import { getLang, setLang, type Lang } from "./i18n";
import ReadOnlyGuard from "./ReadOnlyGuard";
import { setBusinessZone } from "./time";
import Businesses from "./pages/Businesses";
import Register from "./pages/Register";
import Admin from "./pages/Admin";
import Aging from "./pages/Aging";
import Capture from "./pages/Capture";
import Cases from "./pages/Cases";
import Catalog from "./pages/Catalog";
import Chauffeur from "./pages/Chauffeur";
import PartnerPortal from "./pages/PartnerPortal";
import PartnerDesk from "./pages/PartnerDesk";
import Console from "./pages/Console";
import Corporate from "./pages/Corporate";
import Dispatch from "./pages/Dispatch";
import Geo from "./pages/Geo";
import Insights from "./pages/Insights";
import Integrations from "./pages/Integrations";
import Leads from "./pages/Leads";
import Partners from "./pages/Partners";
import Receipts from "./pages/Receipts";
import Growth from "./pages/Growth";
import Sequences from "./pages/Sequences";
import Clients from "./pages/Clients";
import Referrals from "./pages/Referrals";
import Settings from "./pages/Settings";
import Studio from "./pages/Studio";
import Onboarding from "./pages/Onboarding";
import Track from "./pages/Track";
import Kyc from "./pages/Kyc";
import Profit from "./pages/Profit";
import Fleet from "./pages/Fleet";
import Flights from "./pages/Flights";
import DispatchMap from "./pages/DispatchMap";
import ChannelReport from "./pages/ChannelReport";
import Experiences from "./pages/Experiences";
import Invoicing from "./pages/Invoicing";
import Incentives from "./pages/Incentives";

type NavItem = { to: string; label: string; adminOnly?: boolean; ownerOnly?: boolean };
const NAV: { group: string; items: NavItem[] }[] = [
  { group: "Bookings", items: [
    { to: "/capture", label: "New booking" },
    { to: "/console", label: "Concierge desk" },
    { to: "/dispatch", label: "Dispatch board" },
    { to: "/dispatch-map", label: "Dispatch map" },
    { to: "/flights", label: "Flights" },
    { to: "/cases", label: "Cases" },
    { to: "/kyc", label: "KYC checks" },
  ] },
  { group: "Money & service", items: [
    { to: "/profit", label: "Profit", ownerOnly: true },
    { to: "/incentives", label: "Partner incentives", ownerOnly: true },
    { to: "/receipts", label: "Receipts & SLA" },
    { to: "/aging", label: "Aging" },
    { to: "/invoicing", label: "Invoicing" },
    { to: "/geo", label: "Geo" },
  ] },
  { group: "Clients & growth", items: [
    { to: "/clients", label: "Clients" },
    { to: "/leads", label: "Leads" },
    { to: "/sequences", label: "Campaigns" },
    { to: "/referrals", label: "Referrals" },
    { to: "/corporate", label: "Corporate" },
    { to: "/growth", label: "Growth" },
    { to: "/insights", label: "Insights" },
    { to: "/channels", label: "Channel report" },
  ] },
  { group: "Supply", items: [
    { to: "/fleet", label: "Fleet" },
    { to: "/partners", label: "Partners" },
    { to: "/catalog", label: "Catalog" },
    { to: "/experiences", label: "Experiences" },
  ] },
  { group: "Business", items: [
    { to: "/studio", label: "Site Studio" },
    { to: "/integrations", label: "Integrations" },
    { to: "/onboarding", label: "Setup" },
    { to: "/settings", label: "Settings" },
    { to: "/admin", label: "Admin" },
    { to: "/businesses", label: "Businesses", adminOnly: true },
  ] },
];
const LABELS: Record<string, string> = Object.fromEntries(NAV.flatMap((g) => g.items.map((i) => [i.to, i.label])));
const GROUP_OF: Record<string, string> = Object.fromEntries(NAV.flatMap((g) => g.items.map((i) => [i.to, g.group])));

function Mark() {
  return (
    <svg viewBox="0 0 64 64" width="30" height="30" aria-hidden="true">
      <rect width="64" height="64" rx="14" fill="#0e1116" />
      <rect x="1.5" y="1.5" width="61" height="61" rx="12.5" fill="none" stroke="#8a6d3b" strokeWidth="1.5" />
      <path d="M16 44h32" stroke="#c9a96a" strokeWidth="3" strokeLinecap="round" />
      <path d="M19 40a13 13 0 0 1 26 0z" fill="#c9a96a" />
      <circle cx="32" cy="23.5" r="2.6" fill="#c9a96a" />
    </svg>
  );
}

function initials(name: string) {
  return name.split(/[\s.]+/).filter(Boolean).slice(0, 2).map((w) => w[0]!.toUpperCase()).join("") || "?";
}

// Who is signed in, which business they work in, and sign-out. Platform
// admins pick the business here (from /v1/platform/tenants).
function SessionBar() {
  const session = getSession();
  const [tenants, setTenants] = useState<{ id: string; name: string }[]>([]);
  const current = getTenantId();
  useEffect(() => {
    if (!session?.isPlatformAdmin) return;
    api.get<{ id: string; name: string }[]>("/v1/platform/tenants").then(setTenants).catch(() => setTenants([]));
  }, []);
  if (!session) return null;
  return (
    <div className="session">
      {session.isPlatformAdmin ? (
        <label className="business-pick">
          <span className="sr-only">Business</span>
          <select
            aria-label="Business"
            value={current}
            onChange={(e) => {
              setTenantId(e.target.value);
              window.location.reload();
            }}
          >
            <option value="">Choose a business…</option>
            {tenants.map((t) => (
              <option key={t.id} value={t.id}>{t.name}</option>
            ))}
          </select>
        </label>
      ) : (
        <span className="business-name">{session.orgName || "Your business"}</span>
      )}
      <span className="who-am-i">
        <span className="avatar" aria-hidden="true">{initials(session.name)}</span>
        <span className="who-text">
          <span className="who-name">{session.name}</span>
          <span className="who-role">{session.role.replace("-", " ")}</span>
        </span>
      </span>
      <select className="small" aria-label="Language" translate="no" defaultValue={getLang()}
        onChange={(e) => setLang(e.target.value as Lang)}>
        <option value="en">English</option>
        <option value="pt">Português</option>
      </select>
      <button className="secondary small" onClick={signOut}>Sign out</button>
    </div>
  );
}

function Sidebar({ onNavigate }: { onNavigate: () => void }) {
  const session = getSession();
  return (
    <aside className="sidebar">
      <div className="side-brand">
        <Mark />
        <span translate="no">Concierge<small>Engine</small></span>
      </div>
      <nav className="side-nav" aria-label="Main">
        {NAV.map((g) => (
          <div className="side-group" key={g.group}>
            <div className="side-group-label">{g.group}</div>
            {g.items
              .filter((i) => !i.adminOnly || !session || session.isPlatformAdmin)
              .filter((i) => !i.ownerOnly || !session || session.isPlatformAdmin || session.role === "tenant-owner" || session.role === "finance") // core-api ownerOnly(); finance may view (ROLE-08)
              .map((i) => (
                <NavLink key={i.to} to={i.to} onClick={onNavigate} className={({ isActive }) => (isActive ? "active" : "")}>
                  {i.label}
                </NavLink>
              ))}
          </div>
        ))}
      </nav>
    </aside>
  );
}

function PublicPage({ children }: { children: React.ReactNode }) {
  return (
    <div className="public-shell">
      <header className="public-head"><Mark /><span>Concierge</span></header>
      <main className="public-main">{children}</main>
    </div>
  );
}

// The business's time zone, read once per load: every page shows and reads times in it.
function useBusinessZone(enabled: boolean): boolean {
  const [ready, setReady] = useState(!enabled);
  useEffect(() => {
    if (!enabled) return;
    api.get<{ time_zone?: string }>("/v1/tenant")
      .then((t) => setBusinessZone(t.time_zone))
      .catch(() => {})
      .finally(() => setReady(true));
  }, [enabled]);
  return ready;
}

export default function App() {
  const location = useLocation();
  const [menuOpen, setMenuOpen] = useState(false);
  useEffect(() => setMenuOpen(false), [location.pathname]);
  const isPublic = /^\/(track|chauffeur|partner|register)(\/|$)/.test(location.pathname);
  const signedIn = getSession();
  const zoneReady = useBusinessZone(!isPublic && !!signedIn && !signedIn.isPartner && !!getTenantId());

  if (location.pathname === "/track" || location.pathname.startsWith("/track/")) return <PublicPage><Track /></PublicPage>;
  if (location.pathname === "/chauffeur" || location.pathname.startsWith("/chauffeur/")) return <PublicPage><Chauffeur /></PublicPage>;
  if (location.pathname === "/partner" || location.pathname.startsWith("/partner/")) return <PublicPage><PartnerPortal /></PublicPage>;
  if (location.pathname === "/register" || location.pathname.startsWith("/register/")) return <PublicPage><Register /></PublicPage>;

  const session = getSession();
  // A hotel or referral partner's staff get their own desk, never the console.
  if (session?.isPartner) return <PartnerDesk />;
  // A platform admin has no business of their own: until they pick one, the
  // business pages would only show "forbidden" errors.
  const needsBusiness = !!session?.isPlatformAdmin && !getTenantId() && location.pathname !== "/businesses";
  const label = LABELS[location.pathname] ?? "";
  const group = GROUP_OF[location.pathname] ?? "";
  return (
    <div className={"shell" + (menuOpen ? " menu-open" : "")}>
      <Sidebar onNavigate={() => setMenuOpen(false)} />
      <div className="scrim" onClick={() => setMenuOpen(false)} />
      <div className="workspace">
        <header className="topbar">
          <button className="menu-btn" aria-label="Open menu" onClick={() => setMenuOpen((o) => !o)}>
            <span /><span /><span />
          </button>
          <div className="crumbs">
            {group && <span className="crumb-group">{group}</span>}
            {label && <span className="crumb-page">{label}</span>}
          </div>
          <SessionBar />
        </header>
        <main className="page">
          {session && !canWrite() && <ReadOnlyGuard />}
          {!zoneReady ? (
            <div className="card empty-state"><p className="muted">Loading…</p></div>
          ) : needsBusiness ? (
            <div className="card empty-state">
              <h1>Choose a business</h1>
              <p className="muted">You are signed in as a platform admin. Pick the business to work in from the menu at the top right; every page then shows that business.</p>
              <p><a className="btn" href="/businesses">Businesses and new requests</a></p>
            </div>
          ) : (
          <Routes>
            <Route path="/" element={<Navigate to="/capture" replace />} />
            <Route path="/capture" element={<Capture />} />
            <Route path="/catalog" element={<Catalog />} />
            <Route path="/console" element={<Console />} />
            <Route path="/cases" element={<Cases />} />
            <Route path="/kyc" element={<Kyc />} />
            <Route path="/dispatch" element={<Dispatch />} />
            <Route path="/dispatch-map" element={<DispatchMap />} />
            <Route path="/channels" element={<ChannelReport />} />
            <Route path="/experiences" element={<Experiences />} />
            <Route path="/invoicing" element={<Invoicing />} />
            <Route path="/fleet" element={<Fleet />} />
            <Route path="/flights" element={<Flights />} />
            <Route path="/incentives" element={<Incentives />} />
            <Route path="/partners" element={<Partners />} />
            <Route path="/aging" element={<Aging />} />
            <Route path="/geo" element={<Geo />} />
            <Route path="/profit" element={<Profit />} />
            <Route path="/receipts" element={<Receipts />} />
            <Route path="/growth" element={<Growth />} />
            <Route path="/sequences" element={<Sequences />} />
            <Route path="/leads" element={<Leads />} />
            <Route path="/insights" element={<Insights />} />
            <Route path="/studio" element={<Studio />} />
            <Route path="/clients" element={<Clients />} />
            <Route path="/referrals" element={<Referrals />} />
            <Route path="/corporate" element={<Corporate />} />
            <Route path="/integrations" element={<Integrations />} />
            <Route path="/admin" element={<Admin />} />
            <Route path="/businesses" element={<Businesses />} />
            <Route path="/settings" element={<Settings />} />
            <Route path="/onboarding" element={<Onboarding />} />
            <Route path="*" element={<Navigate to="/capture" replace />} />
          </Routes>
          )}
        </main>
      </div>
    </div>
  );
}
