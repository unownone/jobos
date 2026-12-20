export class ApiError extends Error {
  status: number;
  data: unknown;

  constructor(message: string, status: number, data: unknown) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.data = data;
  }
}

let csrfMemory = "";
let identityGeneration = 0;

const identityEvents = new EventTarget();
export function onAuthTransition(reset: () => void) {
  identityEvents.addEventListener("change", reset);
  return () => identityEvents.removeEventListener("change", reset);
}

export function rememberCSRF(token: string) {
  if (token) csrfMemory = token;
}

function csrf(): string {
  if (csrfMemory) return csrfMemory;
  const match = document.cookie.match(/(?:^|; )hub_csrf=([^;]+)/);
  return match ? decodeURIComponent(match[1]) : "";
}

type ApiBody = BodyInit | null | undefined;

export type ApiOptions = Omit<RequestInit, "body" | "headers"> & {
  body?: ApiBody;
  headers?: HeadersInit;
};

type CachedJSON = { revision_epoch?: string; revision?: number; generated_at?: string };

const memCache = new Map<string, CachedJSON>();
const etags = new Map<string, string>();

export function peekCache<T>(path: string): T | undefined {
  return memCache.get(path) as T | undefined;
}

export function rememberCache(path: string, data: unknown): unknown {
  if (!data || typeof data !== "object") return data;
  const rec = data as CachedJSON;
  const prev = memCache.get(path);
  if (
    prev && prev.revision_epoch === rec.revision_epoch &&
    typeof rec.revision === "number" &&
    typeof prev.revision === "number" &&
    rec.revision < prev.revision
  ) {
    return prev;
  }
  memCache.set(path, rec);
  return rec;
}

export function clearApiCache() {
  identityGeneration += 1;
  memCache.clear();
  etags.clear();
  csrfMemory = "";
}

function isAuthTransition(path: string, method: string): boolean {
  return method === "POST" && /^\/api\/auth\/(?:login|signup|firebase|bootstrap|logout)$/.test(path);
}

export async function api<T = unknown>(path: string, options: ApiOptions = {}): Promise<T> {
  const headers = new Headers(options.headers || {});
  if (options.body && !headers.has("Content-Type") && typeof options.body === "string") {
    headers.set("Content-Type", "application/json");
  }
  const token = csrf();
  if (token && options.method && options.method !== "GET") {
    headers.set("X-CSRF", token);
  }
  const method = (options.method || "GET").toUpperCase();
  const generation = identityGeneration;
  if (method === "GET") {
    const tag = etags.get(path);
    if (tag && !headers.has("If-None-Match")) headers.set("If-None-Match", tag);
  }
  const res = await fetch(path, { credentials: "include", ...options, headers });
  // Public sign-in discovery can race an anonymous /me response. It is
  // independent of the previous account and carries no session state.
  if (path === "/api/auth/firebase" && method === "GET" && res.ok) return res.json();
  const authTransition = isAuthTransition(path, method);
  if (res.ok && authTransition) {
    clearApiCache();
    identityEvents.dispatchEvent(new Event("change"));
  }
  const responseGeneration = res.ok && authTransition ? identityGeneration : generation;
  if (responseGeneration !== identityGeneration) throw new DOMException("Account changed", "AbortError");
  rememberCSRF(res.headers.get("X-CSRF") || "");
  if (path === "/api/auth/me" && res.status === 401 && generation === identityGeneration) clearApiCache();
  if (res.status === 304) {
    const hit = peekCache<T>(path);
    if (hit !== undefined) return hit;
  }
  const etag = res.headers.get("ETag");
  if (etag && generation === identityGeneration) etags.set(path, etag);
  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text) as unknown;
    } catch {
      data = text;
    }
  }
  if (responseGeneration !== identityGeneration && res.ok) throw new DOMException("Account changed", "AbortError");
  if (responseGeneration === identityGeneration && data && typeof data === "object" && typeof (data as { csrf?: unknown }).csrf === "string") {
    rememberCSRF((data as { csrf: string }).csrf);
  }
  if (!res.ok) {
    const record = data && typeof data === "object" ? (data as Record<string, unknown>) : null;
    const detail = record?.detail ?? record?.message ?? res.statusText;
    const message = typeof detail === "string" ? detail : JSON.stringify(detail);
    throw new ApiError(message, res.status, data);
  }
  if (method === "GET" && generation === identityGeneration) {
    data = rememberCache(path, data);
  }
  return data as T;
}
