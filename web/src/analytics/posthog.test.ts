import { afterEach, describe, expect, it, vi } from "vitest";

const init = vi.fn();
const register = vi.fn();
const capture = vi.fn();
const identify = vi.fn();
const reset = vi.fn();

vi.mock("posthog-js", () => ({
  default: {
    init,
    register,
    capture,
    identify,
    reset,
  },
}));

describe("posthog analytics", () => {
  afterEach(async () => {
    init.mockReset();
    register.mockReset();
    capture.mockReset();
    identify.mockReset();
    reset.mockReset();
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

  it("identifies with the raw Firebase UID and skips repeats", async () => {
    const { initPostHog, identifyUser, rawFirebaseUid } = await import("./posthog");
    expect(rawFirebaseUid("jobos-509314:firebase-uid")).toBe("firebase-uid");
    expect(rawFirebaseUid("firebase-uid")).toBe("firebase-uid");
    expect(initPostHog({ VITE_POSTHOG_KEY: "phc_test" })).toBe(true);
    identifyUser("jobos-509314:firebase-uid");
    identifyUser("firebase-uid");
    expect(identify).toHaveBeenCalledTimes(1);
    expect(identify).toHaveBeenCalledWith("firebase-uid");
  });

  it("resets identity on logout and re-registers product properties", async () => {
    const { initPostHog, identifyUser, resetUser } = await import("./posthog");
    expect(initPostHog({ VITE_POSTHOG_KEY: "phc_test" })).toBe(true);
    identifyUser("firebase-uid");
    register.mockClear();
    resetUser();
    expect(reset).toHaveBeenCalledTimes(1);
    expect(register).toHaveBeenCalledWith(
      expect.objectContaining({
        product: "jobos",
        product_name: "jobOS",
        app_domain: "jobs.ikr.one",
      }),
    );
    identifyUser("firebase-uid");
    expect(identify).toHaveBeenCalledTimes(2);
  });

  it("no-ops identify and reset when PostHog is not initialized", async () => {
    const { identifyUser, resetUser } = await import("./posthog");
    identifyUser("jobos-509314:firebase-uid");
    resetUser();
    expect(identify).not.toHaveBeenCalled();
    expect(reset).not.toHaveBeenCalled();
  });
});
