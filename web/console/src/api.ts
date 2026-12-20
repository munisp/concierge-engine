// API-first: everything the UI does is an API call (Master Spec section 1).
import { authHeaders, getSession, signInAgain } from "./auth";

const TENANT_KEY = "ce_tenant_id";

export function getTenantId(): string {
  return localStorage.getItem(TENANT_KEY) ?? "";
}

/** Choose the business the console works in. A signed-in business user is
 *  fixed to their own (force is used once, at sign-in); only the
 *  platform-admin role may switch. */
export function setTenantId(id: string, force = false): void {
  const session = getSession();
  if (!force && session && !session.isPlatformAdmin) return;
  localStorage.setItem(TENANT_KEY, id);
}

async function call<T>(method: string, path: string, body?: unknown, reason?: string): Promise<T> {
  const resp = await fetch(path, {
    method,
    headers: {
      ...(await authHeaders()),
      // DDPortugal FIN-09: why a price changed (URL-encoded so accents survive the header).
      ...(reason ? { "X-Change-Reason": encodeURIComponent(reason) } : {}),
      "Content-Type": "application/json",
      // Used only for in-cluster calls and the platform-admin role; a signed-in
      // business user's business always comes from their token.
      "X-Tenant-ID": getTenantId(),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (resp.status === 401) signInAgain();
  if (!resp.ok) {
    const text = await resp.text();
    throw new Error(`${resp.status}: ${text.slice(0, 300)}`);
  }
  if (resp.status === 204) return undefined as T;
  return (await resp.json()) as T;
}

/** A raw request with the same sign-in token and business header as api.*,
 *  for callers that need the Response itself (binary bodies, 202 checks). */
export async function apiFetch(path: string, init: RequestInit = {}): Promise<Response> {
  const resp = await fetch(path, {
    ...init,
    headers: { ...(await authHeaders()), "X-Tenant-ID": getTenantId(), ...(init.headers ?? {}) },
  });
  if (resp.status === 401) signInAgain();
  return resp;
}

/** DDPortugal FIN-09: ask staff why a price is changing. null = they cancelled. */
export function askChangeReason(what: string): string | null {
  const r = window.prompt(`Reason for changing ${what} (kept in the price-change log):`, "");
  return r === null ? null : r.trim();
}

/** Opens a binary API response (zip, PNG, PDF) as a download or in a new tab. */
export async function openApiFile(path: string, downloadName?: string): Promise<void> {
  const resp = await apiFetch(path);
  if (!resp.ok) throw new Error(`${resp.status}: ${(await resp.text()).slice(0, 200)}`);
  const url = URL.createObjectURL(await resp.blob());
  const a = document.createElement("a");
  a.href = url;
  if (downloadName) a.download = downloadName; else a.target = "_blank";
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

export const api = {
  get: <T>(path: string) => call<T>("GET", path),
  post: <T>(path: string, body?: unknown) => call<T>("POST", path, body ?? {}),
  put: <T>(path: string, body: unknown, reason?: string) => call<T>("PUT", path, body, reason),
  patch: <T>(path: string, body: unknown) => call<T>("PATCH", path, body),
  del: (path: string, reason?: string) => call<void>("DELETE", path, undefined, reason),
};

/** What dispatchStream returns: the part of EventSource the console uses. */
export type DispatchStream = {
  addEventListener(type: string, fn: (e: MessageEvent) => void): void;
  close(): void;
};

/** Dispatch board live feed (server-sent events: booking, assignment, trip_status,
 *  geostamp). Read with fetch rather than EventSource so the sign-in token
 *  goes in a header, not the URL. Reconnects after 3 s like EventSource. */
export function dispatchStream(tenantId: string): DispatchStream {
  const listeners = new Map<string, Set<(e: MessageEvent) => void>>();
  const stop = new AbortController();

  const emit = (block: string) => {
    let type = "message";
    const data: string[] = [];
    for (const line of block.split("\n")) {
      if (line.startsWith("event:")) type = line.slice(6).trim();
      else if (line.startsWith("data:")) data.push(line.slice(5).replace(/^ /, ""));
    }
    if (data.length === 0) return;
    const ev = new MessageEvent(type, { data: data.join("\n") });
    listeners.get(type)?.forEach((fn) => fn(ev));
  };

  (async () => {
    while (!stop.signal.aborted) {
      try {
        const resp = await fetch("/v1/dispatch/stream", {
          headers: { ...(await authHeaders()), "X-Tenant-ID": tenantId, Accept: "text/event-stream" },
          signal: stop.signal,
        });
        if (resp.status === 401) signInAgain();
        if (resp.ok && resp.body) {
          const reader = resp.body.pipeThrough(new TextDecoderStream()).getReader();
          let buf = "";
          for (;;) {
            const { value, done } = await reader.read();
            if (done) break;
            buf += value.replace(/\r\n/g, "\n");
            let cut: number;
            while ((cut = buf.indexOf("\n\n")) >= 0) {
              emit(buf.slice(0, cut));
              buf = buf.slice(cut + 2);
            }
          }
        }
      } catch {
        if (stop.signal.aborted) return;
      }
      await new Promise((r) => setTimeout(r, 3000));
    }
  })();

  return {
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, new Set());
      listeners.get(type)!.add(fn);
    },
    close() {
      stop.abort();
    },
  };
}
