// Staff console in Portuguese (DDPortugal NFR-12, 2026-12-21).
//
// Each person picks English or Português (top bar); the choice is kept in this browser. In Portuguese the
// page's words are swapped for their translation as they appear (text, placeholders, tooltips, labels),
// from the dictionary in i18n/pt.json; anything not in it stays in English. Names, addresses, amounts and
// anything inside <code>, <pre>, inputs or an element marked translate="no" are never touched.
import pt from "./i18n/pt.json";

export type Lang = "en" | "pt";
const KEY = "ce.lang";
const DICT: Record<string, string> = pt as Record<string, string>;
const ATTRS = ["placeholder", "title", "aria-label", "alt"];
const SKIP = new Set(["SCRIPT", "STYLE", "CODE", "PRE", "TEXTAREA", "INPUT", "SELECT"]);

export function getLang(): Lang {
  const v = localStorage.getItem(KEY);
  if (v === "pt" || v === "en") return v;
  return navigator.language?.toLowerCase().startsWith("pt") ? "pt" : "en";
}

// The core of a piece of text: what the dictionary is keyed on, without the spaces and punctuation around it
// (React splits "Bookings to dispatch (3)" into "Bookings to dispatch (", "3", ")").
const LEAD = /^[\s([:·—–\-,;/|)]+/;
const TRAIL = /[\s([:·—–\-,;/|]+$/;
function splitCore(t: string): [string, string, string] {
  const lead = LEAD.exec(t)?.[0] ?? "";
  const rest = t.slice(lead.length);
  const trail = TRAIL.exec(rest)?.[0] ?? "";
  return [lead, rest.slice(0, rest.length - trail.length), trail];
}

function lookup(core: string): string | undefined {
  const k = core.replace(/\s+/g, " ");
  const hit = DICT[k] ?? (k.endsWith(".") ? DICT[k.slice(0, -1)]?.concat(".") : undefined);
  if (hit !== undefined) return hit;
  // A label with a count in one piece of text, like a tab's "Requests to approve (3)".
  const m = /^(.*\S) \((\d[\d,.]*)\)$/.exec(k);
  return m && DICT[m[1]] !== undefined ? `${DICT[m[1]]} (${m[2]})` : undefined;
}

const original = new WeakMap<Node, string>(); // text node -> English
const originalAttr = new WeakMap<Element, Record<string, string>>();
let lang: Lang = "en";
let observer: MutationObserver | null = null;

function skipped(el: Element | null): boolean {
  for (let e = el; e; e = e.parentElement) {
    if (SKIP.has(e.tagName) || e.getAttribute("translate") === "no") return true;
  }
  return false;
}

function doText(n: Text) {
  const en = original.get(n) ?? n.data;
  if (lang === "en") {
    if (original.has(n) && n.data !== en) n.data = en;
    return;
  }
  if (skipped(n.parentElement)) return;
  const [lead, core, trail] = splitCore(en);
  if (!core) return;
  const tr = lookup(core);
  if (tr === undefined) return;
  original.set(n, en);
  const want = lead + tr + trail;
  if (n.data !== want) n.data = want;
}

function doAttrs(el: Element) {
  if (skipped(el.parentElement) && el.tagName !== "INPUT" && el.tagName !== "TEXTAREA") return;
  const saved = originalAttr.get(el) ?? {};
  for (const a of ATTRS) {
    if (!el.hasAttribute(a)) continue;
    const cur = el.getAttribute(a) ?? "";
    const en = saved[a] ?? cur;
    if (lang === "en") {
      if (saved[a] !== undefined && cur !== en) el.setAttribute(a, en);
      continue;
    }
    const [lead, core, trail] = splitCore(en);
    const tr = core ? lookup(core) : undefined;
    if (tr === undefined) continue;
    saved[a] = en;
    const want = lead + tr + trail;
    if (cur !== want) el.setAttribute(a, want);
  }
  originalAttr.set(el, saved);
}

function walk(root: Node) {
  if (root.nodeType === Node.TEXT_NODE) return doText(root as Text);
  if (root.nodeType !== Node.ELEMENT_NODE) return;
  doAttrs(root as Element);
  const w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT);
  for (let n = w.nextNode(); n; n = w.nextNode()) {
    if (n.nodeType === Node.TEXT_NODE) doText(n as Text);
    else doAttrs(n as Element);
  }
}

export function setLang(l: Lang) {
  lang = l;
  localStorage.setItem(KEY, l);
  document.documentElement.lang = l === "pt" ? "pt-PT" : "en";
  walk(document.body);
}

export function startI18n() {
  lang = getLang();
  document.documentElement.lang = lang === "pt" ? "pt-PT" : "en";
  observer?.disconnect();
  observer = new MutationObserver((muts) => {
    if (lang === "en") return;
    for (const m of muts) {
      if (m.type === "characterData") {
        const n = m.target as Text;
        // React wrote new English text into a node we had translated: start again from it.
        if (original.has(n) && n.data !== lookupFull(original.get(n)!)) original.delete(n);
        doText(n);
      } else if (m.type === "attributes") {
        const el = m.target as Element;
        const saved = originalAttr.get(el);
        if (saved && m.attributeName) delete saved[m.attributeName];
        doAttrs(el);
      } else {
        m.addedNodes.forEach(walk);
      }
    }
  });
  observer.observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ATTRS });
  walk(document.body);
}

function lookupFull(en: string): string {
  const [lead, core, trail] = splitCore(en);
  const tr = core ? lookup(core) : undefined;
  return tr === undefined ? en : lead + tr + trail;
}
