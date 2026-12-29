import posthog from "posthog-js";
import { getAnalyticsEnvironment, getSiteSection, isRedirectOnlyPath } from "./sections";
import { sanitizeAnalyticsProperties } from "./privacy";

export const DEFAULT_POSTHOG_HOST = "https://eu.i.posthog.com";

export type PostHogEnv = {
  VITE_POSTHOG_KEY?: string;
  VITE_POSTHOG_HOST?: string;
  VITE_POSTHOG_SESSION_RECORDING?: string;
};

let initialized = false;
let lastPageviewKey = "";
let identifiedUid = "";

export function readPostHogConfig(env: PostHogEnv = import.meta.env): { key: string; host: string; sessionRecording: boolean } | null {
  const key = String(env.VITE_POSTHOG_KEY ?? "").trim();
  if (!key) return null;
  const host = String(env.VITE_POSTHOG_HOST ?? "").trim() || DEFAULT_POSTHOG_HOST;
  const sessionRecording = env.VITE_POSTHOG_SESSION_RECORDING === "true";
  return { key, host, sessionRecording };
}

export function isPostHogReady(): boolean {
  return initialized;
}

export function analyticsBaseProperties(
  hostname = typeof window === "undefined" ? "" : window.location.hostname,
  pathname = typeof window === "undefined" ? "/" : window.location.pathname,
): {
  product: "jobos";
  product_name: "jobOS";
  app_domain: "jobs.ikr.one";
  environment: ReturnType<typeof getAnalyticsEnvironment>;
  site_section: ReturnType<typeof getSiteSection>;
} {
  return {
    product: "jobos",
    product_name: "jobOS",
    app_domain: "jobs.ikr.one",
    environment: getAnalyticsEnvironment(hostname),
    site_section: getSiteSection(pathname),
  };
}

/** Production jobOS shares the .ikr.one cookie. Other hosts must not write it. */
export function sharesProductionCookie(hostname: string): boolean {
  return getAnalyticsEnvironment(hostname) === "production";
}

export function initPostHog(env: PostHogEnv = import.meta.env, hostname = typeof window === "undefined" ? "" : window.location.hostname): boolean {
  if (typeof window === "undefined") return false;
  if (initialized) return true;
  const config = readPostHogConfig(env);
  if (!config) return false;

  const productionCookie = sharesProductionCookie(hostname);
  posthog.init(config.key, {
    api_host: config.host,
    // Keep the current capture surface. Do not adopt a defaults snapshot:
    // later snapshots turn on extra recording and browser-detection behavior.
    persistence: "localStorage+cookie",
    cookieWinsOnConflict: true,
    cross_subdomain_cookie: productionCookie,
    person_profiles: "identified_only",
    capture_pageview: false,
    capture_pageleave: true,
    autocapture: true,
    disable_session_recording: !config.sessionRecording,
    disable_capture_url_hashes: true,
    mask_all_text: true,
    mask_personal_data_properties: true,
    before_send: (event) => {
      if (!event) return event;
      const path = typeof window !== "undefined" ? window.location.pathname : "/";
      const host = typeof window !== "undefined" ? window.location.hostname : hostname;
      event.properties = {
        ...sanitizeAnalyticsProperties(event.properties as Record<string, unknown> | undefined),
        ...analyticsBaseProperties(host, path),
      };
      return event;
    },
  });

  initialized = true;
  registerBaseProperties(hostname);
  return true;
}

export function registerBaseProperties(hostname = typeof window === "undefined" ? "" : window.location.hostname): void {
  if (!initialized) return;
  posthog.register(analyticsBaseProperties(hostname, typeof window === "undefined" ? "/" : window.location.pathname));
}

export function syncAnalyticsRoute(pathname: string, search = ""): void {
  if (!initialized) return;
  const site_section = getSiteSection(pathname);
  posthog.register({ site_section });
  if (isRedirectOnlyPath(pathname)) return;
  const pageviewKey = `${pathname}${search}`;
  if (pageviewKey === lastPageviewKey) return;
  lastPageviewKey = pageviewKey;
  posthog.capture("$pageview", { site_section });
}

export function captureAnalyticsEvent(event: string, properties: Record<string, string | number | boolean> = {}): void {
  if (!initialized) return;
  posthog.capture(event, properties);
}

export function captureJobStatusUpdated(status: string): void {
  const clean = status.trim();
  if (!clean) return;
  captureAnalyticsEvent("job_status_updated", { status: clean });
}

const PROJECT_PREFIX = /^[a-z0-9][a-z0-9-]{0,62}:/;

/** Return the raw Firebase UID, stripping a stored `<projectId>:` prefix. */
export function rawFirebaseUid(value: string): string {
  const trimmed = value.trim();
  if (!trimmed) return "";
  if (PROJECT_PREFIX.test(trimmed)) return trimmed.replace(PROJECT_PREFIX, "");
  return trimmed;
}

export function identifyUser(uid: string): void {
  if (!initialized) return;
  const raw = rawFirebaseUid(uid);
  if (!raw) return;
  if (identifiedUid === raw) return;
  identifiedUid = raw;
  // Resume AI identifies with the raw Firebase UID only. jobOS redacts emails
  // from analytics properties, so person traits stay off this call.
  posthog.identify(raw);
  registerBaseProperties();
}

export function resetUser(): void {
  if (!initialized) return;
  identifiedUid = "";
  posthog.reset();
  registerBaseProperties();
}

/** Reset only after this tab identified someone. A first signed-out load must
 *  leave a sibling product's shared identity alone. */
export function resetUserIfIdentified(): void {
  if (!identifiedUid) return;
  resetUser();
}

export function resetPostHogForTests(): void {
  initialized = false;
  lastPageviewKey = "";
  identifiedUid = "";
}
