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

export function initPostHog(env: PostHogEnv = import.meta.env): boolean {
  if (typeof window === "undefined") return false;
  if (initialized) return true;
  const config = readPostHogConfig(env);
  if (!config) return false;

  posthog.init(config.key, {
    api_host: config.host,
    cross_subdomain_cookie: true,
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
      const pathname = typeof window !== "undefined" ? window.location.pathname : "/";
      event.properties = {
        ...sanitizeAnalyticsProperties(event.properties as Record<string, unknown> | undefined),
        site_section: getSiteSection(pathname),
      };
      return event;
    },
  });

  initialized = true;
  registerBaseProperties();
  return true;
}

export function registerBaseProperties(hostname = typeof window === "undefined" ? "" : window.location.hostname): void {
  if (!initialized) return;
  posthog.register({
    product: "jobos",
    product_name: "jobOS",
    app_domain: "jobs.ikr.one",
    environment: getAnalyticsEnvironment(hostname),
    site_section: getSiteSection(typeof window === "undefined" ? "/" : window.location.pathname),
  });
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

export function resetPostHogForTests(): void {
  initialized = false;
  lastPageviewKey = "";
}
