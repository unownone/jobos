import { afterEach, describe, expect, it, vi } from "vitest";

const init = vi.fn();
const register = vi.fn();
const capture = vi.fn();

vi.mock("posthog-js", () => ({
  default: {
    init,
    register,
    capture,
  },
}));

describe("posthog analytics", () => {
  afterEach(async () => {
    init.mockReset();
    register.mockReset();
    capture.mockReset();
    const { resetPostHogForTests } = await import("./posthog");
    resetPostHogForTests();
    vi.resetModules();
  });

  it("no-ops when the public key is absent", async () => {
    const { initPostHog, readPostHogConfig, syncAnalyticsRoute, captureJobStatusUpdated } = await import("./posthog");
    expect(readPostHogConfig({})).toBeNull();
    expect(initPostHog({})).toBe(false);
    syncAnalyticsRoute("/home");
    captureJobStatusUpdated("applied");
    expect(init).not.toHaveBeenCalled();
    expect(capture).not.toHaveBeenCalled();
  });

  it("initializes in the browser with the shared taxonomy", async () => {
    const { initPostHog, syncAnalyticsRoute } = await import("./posthog");
    expect(initPostHog({ VITE_POSTHOG_KEY: "phc_test", VITE_POSTHOG_HOST: "https://eu.i.posthog.com" })).toBe(true);
    expect(init).toHaveBeenCalledWith(
      "phc_test",
      expect.objectContaining({
        api_host: "https://eu.i.posthog.com",
        cross_subdomain_cookie: true,
        person_profiles: "identified_only",
        capture_pageview: false,
        capture_pageleave: true,
        autocapture: true,
        disable_session_recording: true,
      }),
    );
    expect(register).toHaveBeenCalledWith(
      expect.objectContaining({
        product: "jobos",
        product_name: "jobOS",
        app_domain: "jobs.ikr.one",
      }),
    );
    syncAnalyticsRoute("/board", "?pipeline");
    syncAnalyticsRoute("/board", "?pipeline");
    expect(capture).toHaveBeenCalledTimes(1);
    expect(capture).toHaveBeenCalledWith("$pageview", { site_section: "jobs" });
  });

  it("enables recording only for the exact string true and skips redirect aliases", async () => {
    const { initPostHog, readPostHogConfig, syncAnalyticsRoute } = await import("./posthog");
    expect(readPostHogConfig({ VITE_POSTHOG_KEY: "phc_test", VITE_POSTHOG_SESSION_RECORDING: "TRUE" })?.sessionRecording).toBe(false);
    expect(readPostHogConfig({ VITE_POSTHOG_KEY: "phc_test", VITE_POSTHOG_SESSION_RECORDING: "true" })?.sessionRecording).toBe(true);
    expect(initPostHog({ VITE_POSTHOG_KEY: "phc_test" })).toBe(true);
    syncAnalyticsRoute("/");
    syncAnalyticsRoute("/home");
    expect(capture).toHaveBeenCalledTimes(1);
    expect(capture).toHaveBeenCalledWith("$pageview", { site_section: "dashboard" });
  });
});
