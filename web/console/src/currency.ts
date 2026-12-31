// The business's own currency (its pricing currency), so no screen guesses one. Fetched once per business and
// shared by every screen; "" until it has loaded.
import { useEffect, useState } from "react";
import { api, getTenantId } from "./api";

const cache = new Map<string, string>();
const inflight = new Map<string, Promise<string>>();

export function businessCurrency(): string {
  return cache.get(getTenantId()) ?? "";
}

export function loadBusinessCurrency(): Promise<string> {
  const t = getTenantId();
  if (!t) return Promise.resolve("");
  const hit = cache.get(t);
  if (hit !== undefined) return Promise.resolve(hit);
  let p = inflight.get(t);
  if (!p) {
    p = api.get<{ pricing_rules?: { currency?: string } }>("/v1/tenant")
      .then((x) => { const c = x.pricing_rules?.currency || ""; cache.set(t, c); return c; })
      .finally(() => inflight.delete(t));
    inflight.set(t, p);
  }
  return p;
}

/** The business's currency, re-rendering once it has loaded. */
export function useBusinessCurrency(): string {
  const t = getTenantId();
  const [c, setC] = useState(businessCurrency());
  useEffect(() => {
    let on = true;
    setC(businessCurrency());
    loadBusinessCurrency().then((v) => { if (on) setC(v); }).catch(() => {});
    return () => { on = false; };
  }, [t]);
  return c;
}

/** Fill an empty currency field with the business's currency once it is known. */
export function useDefaultCurrency(value: string, set: (c: string) => void) {
  const biz = useBusinessCurrency();
  useEffect(() => { if (biz && !value) set(biz); }, [biz, value, set]);
  return biz;
}

/** The currency choices for a form: the business's own first, then the usual ones. */
export function currencyChoices(biz: string): string[] {
  // A euro business is not offered naira (manual bug #15); a naira business keeps the usual choices.
  const usual = biz === "NGN" ? ["USD", "GBP", "EUR"] : ["EUR", "GBP", "USD"];
  return [...new Set([biz, ...usual].filter(Boolean))];
}

/** An example phone number start for the business's country (from its currency), for form hints. */
export function phoneExample(biz: string): string {
  if (biz === "NGN") return "+234…";
  if (biz === "GBP") return "+44…";
  if (biz === "USD") return "+1…";
  return "+351…";
}
