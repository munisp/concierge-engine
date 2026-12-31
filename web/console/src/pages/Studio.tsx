// Phase 30: Site Studio — design + content layer for the public site.
// Presets/theme tokens, business-case content generation (agent or
// template — provenance shown, applied only on explicit click), static
// export for external hosting, and CMS/WordPress integration snippets.
// Phase 32: media library (upload/list/delete, hero assignment, gallery
// membership) and the design layer (layout family + section visibility).
import { useCallback, useEffect, useState } from "react";
import { api, getTenantId, openApiFile } from "../api";
import MediaThumb from "../components/MediaThumb";
import type { Media, Tenant } from "../types";
import Tabs from "../components/Tabs";
import PagedList from "../components/PagedList";
import { newestFirst } from "../lists";

type Preset = {
  name: string; description: string;
  primary: string; accent: string; font: string; corners: string;
};
// Phase 75: art-direction packages — full token sets + type pairings.
type Pack = {
  name: string; description: string;
  Resolved: {
    name: string; ink: string; ink_muted: string; accent: string;
    on_accent: string; surface: string; surface_raised: string;
    hairline: string; radius: string; font_display: string;
    font_body: string; fonts_url: string; motion: string;
  };
};
type Draft = {
  locale: string; tagline: string; description: string;
  service_descs: Record<string, string>; engine: string;
  story_title?: string; story_body?: string;
  faqs?: { q: string; a: string }[];
};
type Integrations = { shapes: Record<string, Record<string, string>> };

// Keep in sync with domain.SiteDesigns / domain.SiteSections (core-api).
const DESIGN_FAMILIES: Record<string, string> = {
  classic: "Card grid — the default premium layout",
  editorial: "Editorial — oversized serif display, asymmetric hero, alternating rows",
};
const SECTIONS: [string, string][] = [
  ["trust", "Trust chips"], ["stats", "Stats band"], ["services", "Services"],
  ["story", "Story block"], ["fleet", "Fleet showcase"],
  ["gallery", "Gallery strip"], ["steps", "How it works"], ["platform", "Platform band"],
  ["reviews", "Reviews"], ["areas", "Service areas"], ["trustedby", "Trusted-by marquee"],
  ["faq", "Landing FAQ"], ["cta", "Call to action"],
];
const GALLERY_MAX = 8;

// Phase 75: keep in sync with domain.HeroVariants / FleetClasses /
// StockSlots / MotionLevels (core-api).
const HERO_VARIANTS: [string, string][] = [
  ["fullbleed", "Full-bleed — image behind centered copy (default)"],
  ["split", "Split — copy left, media panel right"],
  ["video", "Video — looping muted video with poster fallback"],
  ["typographic", "Typographic — oversized display type, no imagery needed"],
];
const MOTION_LEVELS: [string, string][] = [
  ["full", "Full — scroll reveal + hero parallax"],
  ["subtle", "Subtle — gentle reveals, no parallax"],
  ["none", "None — static pages, zero animation"],
];
const FLEET_CLASSES = ["sedan", "suv", "van", "minibus", "coach"];
const STOCK_SLOTS = [
  "hero", "fleet-sedan", "fleet-suv", "fleet-van", "fleet-minibus",
  "fleet-coach", "airport", "city",
  "gallery-1", "gallery-2", "gallery-3", "gallery-4",
];
const FLEET_MAX = 8;
const chunk = <T,>(xs: T[], n: number): T[][] => Array.from({ length: Math.ceil(xs.length / n) }, (_, i) => xs.slice(i * n, i * n + n));
const TRUSTED_MAX = 12;
const FAQ_MAX = 8;

// Phase 54: marketer content blocks — keep in sync with
// domain.SiteContentBlocks (core-api). Plain text, 280 chars, per-locale.
const CONTENT_BLOCKS: [string, string][] = [
  ["hero_tagline", "Hero tagline — the big line under your name (search snippets stay automatic)"],
  ["cta_label", "CTA button label — the primary landing button"],
  ["story_title", "Story headline — the editorial section title"],
  ["story_body", "Story prose — the editorial section body (up to 1200 chars)"],
  ["footer_note", "Footer note — the closing line at the bottom of every page"],
  ["announcement", "Announcement bar — a slim banner on top of the site; clear it to remove"],
];

type SiteConfig = NonNullable<Tenant["site_config"]>;

export default function Studio() {
  const [presets, setPresets] = useState<Preset[]>([]);
  const [packs, setPacks] = useState<Pack[]>([]);
  const [tenantSlug, setTenantSlug] = useState("");
  const [previewKey, setPreviewKey] = useState(0);
  const [previewMode, setPreviewMode] = useState<"desktop" | "mobile">("desktop");
  const [theme, setTheme] = useState("");
  const [saved, setSaved] = useState("");
  const [err, setErr] = useState("");
  const [biz, setBiz] = useState("");
  const [locale, setLocale] = useState("en");
  const [draft, setDraft] = useState<Draft | null>(null);
  const [integrations, setIntegrations] = useState<Integrations | null>(null);
  const [media, setMedia] = useState<Media[]>([]);
  const [site, setSite] = useState<SiteConfig | null>(null);
  const [blocks, setBlocks] = useState<Record<string, Record<string, string>>>({});
  const [blocksDirty, setBlocksDirty] = useState(false);
  const [uploading, setUploading] = useState(false);
  const tenant = getTenantId();

  // Phase 54: local edit buffer for content blocks — text edits save on
  // an explicit click, not per keystroke.
  useEffect(() => {
    if (site) setBlocks(site.content_blocks ?? {});
  }, [site]);

  const load = useCallback(() => {
    if (!tenant) return;
    api.get<{ presets: Preset[] }>("/v1/studio/presets").then((r) => setPresets(r.presets)).catch(() => {});
    api.get<{ packs: Pack[] }>("/v1/studio/packs").then((r) => setPacks(r.packs)).catch(() => {});
    api.get<Integrations>("/v1/studio/integrations").then(setIntegrations).catch(() => {});
    api.get<Media[]>("/v1/media").then(setMedia).catch(() => {});
    api.get<Tenant>("/v1/tenant")
      .then((t) => { setSite(t.site_config ?? {}); setTenantSlug(t.slug); })
      .catch(() => {});
  }, [tenant]);

  useEffect(load, [load]);

  const applyPreset = async (p: Preset) => {
    setErr("");
    try {
      await api.put("/v1/studio/theme", {
        theme: { preset: p.name },
      });
      setSaved(`Theme "${p.name}" is live on your public site.`);
      load();
    } catch (e) { setErr(String(e)); }
  };

  const generate = async () => {
    setErr(""); setDraft(null);
    try {
      setDraft(await api.post<Draft>("/v1/studio/generate", { business_case: biz, locale }));
    } catch (e) { setErr(String(e)); }
  };

  const applyDraft = async () => {
    if (!draft) return;
    setErr("");
    try {
      await api.post("/v1/studio/apply", draft);
      setSaved(`Content applied (${draft.locale}, engine: ${draft.engine}).`);
      setDraft(null);
      setPreviewKey((k) => k + 1);
    } catch (e) { setErr(String(e)); }
  };

  // --- Phase 32: media library -------------------------------------------
  // Uploads are JSON base64 (same envelope as the API); 8 MB decoded cap
  // is enforced server-side.
  const upload = async (file: File, kind: string) => {
    setErr(""); setUploading(true);
    try {
      const buf = await file.arrayBuffer();
      let bin = "";
      new Uint8Array(buf).forEach((b) => { bin += String.fromCharCode(b); });
      await api.post("/v1/media", {
        kind, content_type: file.type, data_base64: btoa(bin),
      });
      setSaved(`Uploaded ${file.name}.`);
      load();
    } catch (e) { setErr(String(e)); } finally { setUploading(false); }
  };

  const removeMedia = async (id: string) => {
    setErr("");
    try {
      // Phase 33: the server scrubs every reference (catalog card images,
      // site hero, gallery) before deleting, so this is just del + reload —
      // load() re-reads the tenant with the references already cleared.
      await api.del(`/v1/media/${id}`);
      setSaved("Image deleted.");
      load();
    } catch (e) { setErr(String(e)); }
  };

  // --- Phase 32: design layer --------------------------------------------
  // site_config is patched WHOLESALE server-side, so every save carries the
  // full object (theme, brand_i18n, locales…) back — never a partial.
  const saveSite = async (next: SiteConfig, silent = false) => {
    setErr("");
    try {
      await api.put("/v1/tenant", { site_config: next });
      if (!silent) setSaved("Design saved — live on your public site.");
      setPreviewKey((k) => k + 1);
    } catch (e) { setErr(String(e)); }
  };

  const patchSite = (patch: Partial<SiteConfig>) => {
    if (!site) return;
    const next = { ...site, ...patch };
    setSite(next);
    void saveSite(next);
  };

  const toggleSection = (id: string) => {
    if (!site) return;
    const hidden = new Set(site.hidden_sections ?? []);
    if (hidden.has(id)) { hidden.delete(id); } else { hidden.add(id); }
    patchSite({ hidden_sections: [...hidden] });
  };

  const toggleGallery = (id: string) => {
    if (!site) return;
    const cur = site.gallery_ids ?? [];
    if (cur.includes(id)) {
      patchSite({ gallery_ids: cur.filter((g) => g !== id) });
    } else if (cur.length < GALLERY_MAX) {
      patchSite({ gallery_ids: [...cur, id] });
    } else {
      setErr(`Gallery holds at most ${GALLERY_MAX} images — remove one first.`);
    }
  };

  // --- Phase 75: art direction + new sections ----------------------------
  const applyPack = async (p: Pack) => {
    setErr("");
    try {
      await api.put("/v1/studio/theme", { theme: { preset: p.name } });
      setSaved(`Design package "${p.name}" is live on your public site.`);
      load();
    } catch (e) { setErr(String(e)); }
  };

  const setMotion = (motion: string) => {
    if (!site) return;
    patchSite({ theme: { ...(site.theme ?? {}), motion } });
  };

  const updateFleet = (i: number, patch: Record<string, string>) => {
    if (!site) return;
    const fleet = [...(site.fleet ?? [])];
    fleet[i] = { ...fleet[i], ...patch };
    patchSite({ fleet });
  };
  const addFleet = () => {
    if (!site) return;
    const fleet = [...(site.fleet ?? [])];
    if (fleet.length >= FLEET_MAX) { setErr(`Fleet showcase holds at most ${FLEET_MAX} vehicles.`); return; }
    patchSite({ fleet: [...fleet, { name: "", class: "sedan" }] });
  };
  const removeFleet = (i: number) => {
    if (!site) return;
    patchSite({ fleet: (site.fleet ?? []).filter((_, j) => j !== i) });
  };

  const setTrusted = (raw: string) => {
    if (!site) return;
    const names = raw.split(",").map((s) => s.trim()).filter(Boolean);
    if (names.length > TRUSTED_MAX) { setErr(`The marquee holds at most ${TRUSTED_MAX} names.`); return; }
    patchSite({ trusted_by: names });
  };

  const updateFaq = (i: number, patch: Record<string, string>) => {
    if (!site) return;
    const faqs = [...(site.faqs ?? [])];
    faqs[i] = { ...faqs[i], ...patch };
    patchSite({ faqs });
  };
  const addFaq = () => {
    if (!site) return;
    const faqs = [...(site.faqs ?? [])];
    if (faqs.length >= FAQ_MAX) { setErr(`Landing FAQ holds at most ${FAQ_MAX} entries.`); return; }
    patchSite({ faqs: [...faqs, { q: "", a: "" }] });
  };
  const removeFaq = (i: number) => {
    if (!site) return;
    patchSite({ faqs: (site.faqs ?? []).filter((_, j) => j !== i) });
  };

  // --- Phase 54: content blocks ------------------------------------------
  const setBlock = (slot: string, loc: string, val: string) => {
    setBlocks((b) => ({ ...b, [slot]: { ...(b[slot] ?? {}), [loc]: val } }));
    setBlocksDirty(true);
  };

  const saveBlocks = async () => {
    if (!site) return;
    // Drop empty values — clearing a block restores the engine copy.
    const cleaned: Record<string, Record<string, string>> = {};
    for (const [slot, perLoc] of Object.entries(blocks)) {
      const kept = Object.fromEntries(Object.entries(perLoc).filter(([, v]) => v.trim() !== ""));
      if (Object.keys(kept).length > 0) cleaned[slot] = kept;
    }
    await saveSite({ ...site, content_blocks: cleaned });
    setBlocksDirty(false);
    setSaved("Content blocks saved — live on your public site.");
  };

  const siteLocales = site?.locales?.length ? site.locales : [site?.locale || "en"];

  if (!tenant) return <p className="muted">Set a tenant ID first (Settings).</p>;

  return (
    <div>
      <h1>Site Studio</h1>
      <p className="muted">
        Design and content for your public booking site. Changes go live
        immediately at your site URL; nothing here affects booking logic.
      </p>
      {err && <p className="error">{err}</p>}
      {saved && <p className="ok">{saved}</p>}

      <Tabs tabs={[
        { id: "look", label: "Look", content: (<>
            <div className="card">
              <h2>Theme presets</h2>
              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill,minmax(220px,1fr))", gap: 12 }}>
                {presets.map((p) => (
                  <div key={p.name} style={{ border: "1px solid #ddd", borderRadius: 8, overflow: "hidden" }}>
                    <div style={{ background: p.primary, color: p.accent, padding: "18px 14px",
                      fontFamily: p.font === "serif" ? "Georgia,serif" : "system-ui,sans-serif" }}>
                      Aa — {p.name}
                    </div>
                    <div style={{ padding: 10 }}>
                      <p className="muted" style={{ margin: "0 0 8px", fontSize: 13 }}>{p.description}</p>
                      <button onClick={() => applyPreset(p)}>Apply theme</button>
                    </div>
                  </div>
                ))}
              </div>
              <p className="muted" style={{ marginTop: 8 }}>
                Custom tokens (exact brand colors, font, corners) via the API:
                PUT /v1/studio/theme with preset "custom" + hex overrides.
              </p>
              <div className="form">
                <div className="form-grid">
                  <div className="field span-2">
                    <label htmlFor="st-theme">Active selection (reference)</label>
                    <input id="st-theme" value={theme} onChange={(e) => setTheme(e.target.value)} placeholder="custom overrides via API" />
                  </div>
                </div>
              </div>
            </div>

            <div className="card">
              <h2>Design packages <span className="badge">new</span></h2>
              <p className="muted">
                Full art direction in one click — palette, typography pairing,
                motion level. Each package is a complete taste decision, not a
                bag of knobs.
                {tenantSlug && <> Preview live: <a href={`/site/${tenantSlug}/`} target="_blank" rel="noreferrer">/site/{tenantSlug}/</a></>}
              </p>
              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill,minmax(240px,1fr))", gap: 12 }}>
                {packs.map((p) => {
                  const r = p.Resolved;
                  const active = site?.theme?.preset === p.name;
                  return (
                    <div key={p.name} style={{ border: active ? `2px solid ${r.accent}` : "1px solid #ddd", borderRadius: 10, overflow: "hidden" }}>
                      <div style={{ background: r.ink, padding: "22px 16px 16px" }}>
                        <div style={{ fontFamily: r.font_display, color: r.surface, fontSize: 22, lineHeight: 1.1 }}>
                          Aa — {p.name}
                        </div>
                        <div style={{ fontFamily: r.font_body, color: r.ink_muted, fontSize: 12, marginTop: 4 }}>
                          The quick brown fox · body copy
                        </div>
                        <div style={{ display: "flex", gap: 6, marginTop: 12 }}>
                          {[r.accent, r.surface, r.surface_raised, r.ink_muted].map((c) => (
                            <span key={c} title={c} style={{ width: 18, height: 18, borderRadius: "50%", background: c, border: "1px solid rgba(128,128,128,.4)" }} />
                          ))}
                          <span style={{ color: r.ink_muted, fontSize: 11, marginLeft: "auto" }}>motion: {r.motion}</span>
                        </div>
                      </div>
                      <div style={{ padding: 10 }}>
                        <p className="muted" style={{ margin: "0 0 8px", fontSize: 13 }}>{p.description}</p>
                        <button onClick={() => applyPack(p)}>{active ? "Active ✓" : "Apply package"}</button>
                      </div>
                    </div>
                  );
                })}
              </div>
              <h3 style={{ margin: "16px 0 4px" }}>Hero &amp; motion</h3>
              <div className="form">
                <div className="form-grid">
                  <div className="field">
                    <label htmlFor="st-hero">Hero layout</label>
                    <select id="st-hero" value={site?.hero_variant || "fullbleed"} onChange={(e) => patchSite({ hero_variant: e.target.value })}>
                      {HERO_VARIANTS.map(([v, d]) => <option key={v} value={v}>{d}</option>)}
                    </select>
                  </div>
                  <div className="field">
                    <label htmlFor="st-motion">Motion</label>
                    <select id="st-motion" value={site?.theme?.motion || "full"} onChange={(e) => setMotion(e.target.value)}>
                      {MOTION_LEVELS.map(([v, d]) => <option key={v} value={v}>{d}</option>)}
                    </select>
                  </div>
                  {site?.hero_variant === "video" && (
                    <div className="field span-2">
                      <label htmlFor="st-video">Hero video URL</label>
                      <input id="st-video" type="url" placeholder="https://cdn.example/hero.mp4"
                        defaultValue={site?.hero_video_url ?? ""}
                        onBlur={(e) => patchSite({ hero_video_url: e.target.value.trim() })} />
                      <small className="hint">https link to an mp4 or webm file. Saves when you leave the field.</small>
                    </div>
                  )}
                  <div className="field span-2">
                    <label htmlFor="st-stock" style={{ display: "flex", alignItems: "center", gap: 6 }}>
                      <input id="st-stock" type="checkbox" checked={site?.stock_opt_out ?? false}
                        onChange={(e) => patchSite({ stock_opt_out: e.target.checked })} />
                      Use only my own images (disable curated stock)
                    </label>
                  </div>
                </div>
              </div>
            </div>

            {tenantSlug && (
              <div className="card">
                <h2>Live preview</h2>
                <p className="muted">
                  Your real public site, rendered by the engine with the latest
                  saved config. Every save above refreshes this frame
                  automatically — nothing here is a mock.
                </p>
                <div className="row" style={{ gap: 8, marginBottom: 10 }}>
                  <button onClick={() => setPreviewMode("desktop")} disabled={previewMode === "desktop"}>Desktop</button>
                  <button onClick={() => setPreviewMode("mobile")} disabled={previewMode === "mobile"}>Mobile</button>
                  <button onClick={() => setPreviewKey((k) => k + 1)}>Refresh</button>
                  <a href={`/site/${tenantSlug}/`} target="_blank" rel="noreferrer">Open full page ↗</a>
                </div>
                <div style={{ display: "flex", justifyContent: "center" }}>
                  <iframe
                    key={previewKey}
                    title="Site preview"
                    src={`/site/${tenantSlug}/`}
                    style={{
                      width: previewMode === "mobile" ? 390 : "100%",
                      maxWidth: "100%",
                      height: 640,
                      border: "1px solid #ddd",
                      borderRadius: 10,
                      background: "#fff",
                    }}
                  />
                </div>
              </div>
            )}

        </>) },
        { id: "content", label: "Content", content: (<>
            <div className="card">
              <h2>Generate content from your business case</h2>
              <p className="muted">
                Describe the business in one paragraph — the concierge agent drafts
                tagline, site description and per-service copy from your real
                catalog (it never invents services or prices). The draft shows its
                engine; nothing publishes until you apply it.
              </p>
              <form className="form" onSubmit={(e) => { e.preventDefault(); if (biz.trim()) void generate(); }}>
                <div className="form-grid">
                  <div className="field span-2">
                    <label htmlFor="st-biz">Business case <span className="req">*</span></label>
                    <textarea id="st-biz" required rows={4} value={biz} onChange={(e) => setBiz(e.target.value)}
                      placeholder="Luxury airport transfers and private day tours in Lisbon for international hotel guests…" />
                    <small className="hint">One paragraph about who you serve and what you offer.</small>
                  </div>
                  <div className="field">
                    <label htmlFor="st-locale">Language</label>
                    <input id="st-locale" value={locale} onChange={(e) => setLocale(e.target.value)} placeholder="en" />
                    <small className="hint">Language code, e.g. en or pt.</small>
                  </div>
                </div>
                <div className="form-actions"><button type="submit" disabled={!biz.trim()}>Generate draft</button></div>
              </form>
              {draft && (
                <div style={{ marginTop: 12 }}>
                  <p><strong>Engine:</strong> <code>{draft.engine}</code> (labeled provenance — template = deterministic fallback, agent = concierge-agent)</p>
                  <p><strong>Tagline:</strong> {draft.tagline}</p>
                  <p><strong>Description:</strong> {draft.description}</p>
                  <p><strong>Service copy:</strong> {Object.keys(draft.service_descs).length} services drafted</p>
                  {draft.story_title && (
                    <p><strong>Story:</strong> {draft.story_title}
                      {draft.story_body && <> — <span className="muted">{draft.story_body.slice(0, 140)}{draft.story_body.length > 140 ? "…" : ""}</span></>}
                    </p>
                  )}
                  {draft.faqs && draft.faqs.length > 0 && (
                    <div>
                      <strong>Landing FAQs:</strong> {draft.faqs.length} drafted
                      <ul style={{ margin: "6px 0 0 18px" }}>
                        {draft.faqs.map((f, i) => (
                          <li key={i}><strong>{f.q}</strong> — <span className="muted">{f.a.slice(0, 120)}{f.a.length > 120 ? "…" : ""}</span></li>
                        ))}
                      </ul>
                    </div>
                  )}
                  <p /><button onClick={applyDraft}>Apply draft to site</button>
                </div>
              )}
            </div>

            <div className="card">
              <h2>Content blocks</h2>
              <p className="muted">
                Marketer-editable copy slots on the public site — plain text only
                (max 280 chars; story prose up to 1200), per locale. Clearing a
                field restores the engine-written copy. Search and social snippets
                stay automatic.
              </p>
              {CONTENT_BLOCKS.map(([slot, desc]) => {
                const cap = slot === "story_body" ? 1200 : 280;
                return (
                <div key={slot} style={{ marginBottom: 14 }}>
                  <strong>{slot.replace(/_/g, " ")}</strong>{" "}
                  <span className="muted">— {desc}</span>
                  {siteLocales.map((loc) => (
                    <div className="row" key={loc} style={{ gap: 8, marginTop: 4, alignItems: cap > 280 ? "flex-start" : "center" }}>
                      <span className="badge">{loc}</span>
                      {cap > 280 ? (
                        <textarea
                          aria-label={`${slot.replace(/_/g, " ")} (${loc})`}
                          style={{ flex: 1, minHeight: 90 }}
                          maxLength={cap}
                          placeholder="engine copy"
                          value={blocks[slot]?.[loc] ?? ""}
                          onChange={(e) => setBlock(slot, loc, e.target.value)}
                        />
                      ) : (
                        <input
                          aria-label={`${slot.replace(/_/g, " ")} (${loc})`}
                          style={{ flex: 1 }}
                          maxLength={cap}
                          placeholder="engine copy"
                          value={blocks[slot]?.[loc] ?? ""}
                          onChange={(e) => setBlock(slot, loc, e.target.value)}
                        />
                      )}
                    </div>
                  ))}
                </div>
                );
              })}
              <button onClick={() => void saveBlocks()} disabled={!blocksDirty}>Save content blocks</button>
            </div>

            <div className="card">
              <h2>Trusted-by marquee &amp; landing FAQ <span className="badge">new</span></h2>
              <p className="muted">
                Client or partner names scrolling under How-it-works — list only
                relationships you may publicly claim. Comma-separated, up to {TRUSTED_MAX}.
              </p>
              <div className="form">
                <div className="field span-2">
                  <label htmlFor="st-trusted">Names shown</label>
                  <input id="st-trusted" placeholder="Hotel Avenida, Altis Group, …"
                    defaultValue={(site?.trusted_by ?? []).join(", ")}
                    onBlur={(e) => setTrusted(e.target.value)} />
                  <small className="hint">Separate names with commas. Saves when you leave the field.</small>
                </div>
              </div>
              <h3 style={{ margin: "16px 0 4px" }}>Landing FAQ</h3>
              <p className="muted">
                Rendered as a section AND as structured data (FAQ rich results).
                Studio drafts can fill these — review before applying.
              </p>
              {(site?.faqs ?? []).map((f, i) => (
                <fieldset key={i} className="form-section">
                  <legend>Question {i + 1}</legend>
                  <div className="form-grid">
                    <div className="field span-2">
                      <label htmlFor={`st-faq-q-${i}`}>Question</label>
                      <input id={`st-faq-q-${i}`} defaultValue={f.q} maxLength={160} onBlur={(e) => updateFaq(i, { q: e.target.value })} />
                      <small className="hint">Up to 160 characters.</small>
                    </div>
                    <div className="field span-2">
                      <label htmlFor={`st-faq-a-${i}`}>Answer</label>
                      <textarea id={`st-faq-a-${i}`} rows={2} defaultValue={f.a} maxLength={600} onBlur={(e) => updateFaq(i, { a: e.target.value })} />
                      <small className="hint">Up to 600 characters.</small>
                    </div>
                  </div>
                  <div className="form-actions"><button type="button" className="secondary" onClick={() => removeFaq(i)}>Remove</button></div>
                </fieldset>
              ))}
              <button onClick={addFaq}>Add FAQ</button>
            </div>

            <div className="card">
              <h2>Fleet showcase <span className="badge">new</span></h2>
              <p className="muted">
                Up to {FLEET_MAX} vehicles on the landing page. Your uploaded
                images win; otherwise a curated photo fills the slot. Changes
                save when you leave each field.
              </p>
              {(site?.fleet ?? []).map((f, i) => (
                <fieldset key={i} className="form-section">
                  <legend>{f.name || `Vehicle ${i + 1}`}</legend>
                  <div className="form-grid">
                    <div className="field">
                      <label htmlFor={`st-fl-name-${i}`}>Vehicle name</label>
                      <input id={`st-fl-name-${i}`} placeholder="e.g. Mercedes S-Class"
                        defaultValue={f.name} onBlur={(e) => updateFleet(i, { name: e.target.value })} />
                    </div>
                    <div className="field">
                      <label htmlFor={`st-fl-class-${i}`}>Class</label>
                      <select id={`st-fl-class-${i}`} value={f.class || "sedan"} onChange={(e) => updateFleet(i, { class: e.target.value })}>
                        {FLEET_CLASSES.map((c) => <option key={c} value={c}>{c}</option>)}
                      </select>
                    </div>
                    <div className="field">
                      <label htmlFor={`st-fl-stock-${i}`}>Stock photo</label>
                      <select id={`st-fl-stock-${i}`} value={f.stock_slot || ""} onChange={(e) => updateFleet(i, { stock_slot: e.target.value })}>
                        <option value="">auto from class</option>
                        {STOCK_SLOTS.map((s) => <option key={s} value={s}>{s}</option>)}
                      </select>
                    </div>
                    <div className="field">
                      <label htmlFor={`st-fl-img-${i}`}>My image</label>
                      <select id={`st-fl-img-${i}`} value={f.image_id || ""} onChange={(e) => updateFleet(i, { image_id: e.target.value })}>
                        <option value="">none</option>
                        {newestFirst(media, "created_at").map((m) => <option key={m.id} value={m.id}>{m.id.slice(0, 8)}</option>)}
                      </select>
                      <small className="hint">Your own image wins over the stock photo.</small>
                    </div>
                    <div className="field span-2">
                      <label htmlFor={`st-fl-blurb-${i}`}>Blurb (optional)</label>
                      <input id={`st-fl-blurb-${i}`} defaultValue={f.blurb ?? ""} maxLength={200}
                        onBlur={(e) => updateFleet(i, { blurb: e.target.value })} />
                      <small className="hint">Up to 200 characters.</small>
                    </div>
                  </div>
                  <div className="form-actions"><button type="button" className="secondary" onClick={() => removeFleet(i)}>Remove</button></div>
                </fieldset>
              ))}
              <button onClick={addFleet}>Add vehicle</button>
            </div>

        </>) },
        { id: "layout", label: "Layout and media", content: (<>
            <div className="card">
              <h2>Layout &amp; sections</h2>
              <p className="muted">
                The layout family restructures the whole page; the theme above only
                retints it. Changes apply on save and are visible immediately.
              </p>
              {Object.entries(DESIGN_FAMILIES).map(([id, desc]) => (
                <label key={id} style={{ display: "block", margin: "6px 0" }}>
                  <input type="radio" name="design" style={{ marginRight: 8 }}
                    checked={(site?.design || "classic") === id}
                    onChange={() => patchSite({ design: id === "classic" ? "" : id })} />
                  <strong>{id}</strong> — <span className="muted">{desc}</span>
                </label>
              ))}
              <h3 style={{ margin: "14px 0 4px" }}>Sections</h3>
              <p className="muted">Turn landing sections on or off. Ordering stays fixed so the page narrative always makes sense.</p>
              <div style={{ display: "flex", flexWrap: "wrap", gap: 14 }}>
                {SECTIONS.map(([id, label]) => (
                  <label key={id} style={{ display: "flex", alignItems: "center", gap: 6 }}>
                    <input type="checkbox"
                      checked={!(site?.hidden_sections ?? []).includes(id)}
                      onChange={() => toggleSection(id)} />
                    {label}
                  </label>
                ))}
              </div>
            </div>

            <div className="card">
              <h2>Media library</h2>
              <p className="muted">
                Site imagery — hero, service cards, gallery. JPEG/PNG/WebP up to
                8 MB. Images are served publicly on your site URL.
              </p>
              <div className="field">
                <label htmlFor="st-upload">Upload an image</label>
                <input id="st-upload" type="file" accept="image/jpeg,image/png,image/webp" disabled={uploading}
                  onChange={(e) => {
                    const f = e.target.files?.[0];
                    if (f) void upload(f, "misc");
                    e.target.value = "";
                  }} />
                <small className="hint">JPEG, PNG or WebP, up to 8 MB.</small>
              </div>
              {media.length === 0 && <p className="muted">No images uploaded yet.</p>}
              {/* Newest uploads first, four to a row, three rows a page. */}
              <PagedList items={chunk(newestFirst(media, "created_at"), 4)} pageSize={3} render={(group, gi) => (
              <div key={gi} style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill,minmax(180px,1fr))", gap: 12, marginTop: 10 }}>
                {group.map((m) => {
                  const isHero = site?.hero_image_id === m.id;
                  const inGallery = (site?.gallery_ids ?? []).includes(m.id);
                  return (
                    <div key={m.id} style={{ border: "1px solid #ddd", borderRadius: 8, padding: 8 }}>
                      <MediaThumb id={m.id} width={164} height={92} />
                      <p className="muted" style={{ margin: "6px 0", fontSize: 12 }}>
                        {m.id.slice(0, 8)} · {Math.round(m.size_bytes / 1024)} KiB
                        {isHero && <> · <strong>hero</strong></>}
                        {inGallery && <> · <strong>gallery</strong></>}
                      </p>
                      <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                        <button disabled={isHero} onClick={() => patchSite({ hero_image_id: m.id })}>
                          {isHero ? "Hero ✓" : "Set as hero"}
                        </button>
                        <button onClick={() => toggleGallery(m.id)}>
                          {inGallery ? "Remove from gallery" : "Add to gallery"}
                        </button>
                        <button onClick={() => void removeMedia(m.id)}>Delete</button>
                      </div>
                    </div>
                  );
                })}
              </div>
              )} />
              <p className="muted" style={{ marginTop: 8 }}>
                Gallery: {(site?.gallery_ids ?? []).length}/{GALLERY_MAX} images. Service
                card images are attached on the Catalog page.
              </p>
            </div>

        </>) },
        { id: "publish", label: "Publish", content: (<>
            <div className="card">
              <h2>Deploy &amp; integrate</h2>
              <p>
                <a className="btn" href="/v1/studio/export"
                  onClick={(e) => {
                    // sign-in token + business header needed — fetch as a blob
                    e.preventDefault();
                    openApiFile("/v1/studio/export", "site-export.zip").catch((err) => setErr(String(err)));
                  }}>Download static export (zip)</a>
              </p>
              {integrations && Object.entries(integrations.shapes).map(([k, v]) => (
                <div key={k} style={{ marginBottom: 14 }}>
                  <h3 style={{ margin: "8px 0 4px" }}>{k.replace(/_/g, " ")}</h3>
                  <p className="muted" style={{ margin: 0 }}>{v.description}</p>
                  {v.iframe && <pre style={{ whiteSpace: "pre-wrap", fontSize: 12, background: "#f5f5f5", padding: 8 }}>{v.iframe}</pre>}
                  {v.plugin_php && <p className="muted" style={{ fontSize: 12 }}>WordPress: save the plugin as {v.plugin_file}, activate, use <code>{v.shortcode}</code>. Plugin source via GET /v1/studio/integrations.</p>}
                </div>
              ))}
            </div>
        </>) },
      ]} />
    </div>
  );
}
