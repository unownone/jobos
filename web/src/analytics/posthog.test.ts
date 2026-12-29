import { afterEach, describe, expect, it, vi } from "vitest";

const init = vi.fn();
const register = vi.fn();
const capture = vi.fn();
const identify = vi.fn();
const reset = vi.fn();
const get_distinct_id = vi.fn();

vi.mock("posthog-js", () => ({
  default: {
    init,
    register,
    capture,
    identify,
    reset,
    get_distinct_id,
  },
}));

describe("posthog analytics", () => {
  afterEach(async () => {
    init.mockReset();
    register.mockReset();
    capture.mockReset();
    identify.mockReset();
    reset.mockReset();
    get_distinct_id.mockReset();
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
    expect(initPostHog({ VITE_POSTHOG_KEY: "phc_test", VITE_POSTHOG_HOST: "https://eu.i.posthog.com" }, "jobs.ikr.one")).toBe(true);
    expect(init).toHaveBeenCalledWith(
      "phc_test",
      expect.objectContaining({
        api_host: "https://eu.i.posthog.com",
        persistence: "localStorage+cookie",
        cookieWinsOnConflict: true,
        cross_subdomain_cookie: true,
        person_profiles: "identified_only",
        capture_pageview: false,
        capture_pageleave: true,
        autocapture: true,
        disable_session_recording: true,
      }),
    );
    expect(init.mock.calls[0]?.[1]).not.toHaveProperty("defaults");
    expect(init.mock.calls[0]?.[1]).not.toHaveProperty("persistence_name");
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

  it("keeps preview and local hosts off the production .ikr.one cookie", async () => {
    const { initPostHog, sharesProductionCookie } = await import("./posthog");
    expect(sharesProductionCookie("jobs.ikr.one")).toBe(true);
    expect(sharesProductionCookie("preview.jobs.ikr.one")).toBe(false);
    expect(sharesProductionCookie("localhost")).toBe(false);
    expect(initPostHog({ VITE_POSTHOG_KEY: "phc_test" }, "preview.jobs.ikr.one")).toBe(true);
    expect(init).toHaveBeenCalledWith(
      "phc_test",
      expect.objectContaining({
        cookieWinsOnConflict: true,
        cross_subdomain_cookie: false,
        persistence_name: "jobos_nonprod",
      }),
    );
  });

  it("stamps product and environment on every event after sanitizing", async () => {
    const { initPostHog } = await import("./posthog");
    expect(initPostHog({ VITE_POSTHOG_KEY: "phc_test" }, "jobs.ikr.one")).toBe(true);
    const beforeSend = init.mock.calls[0]?.[1]?.before_send as (event: { properties?: Record<string, unknown> }) => {
      properties?: Record<string, unknown>;
    };
    const sent = beforeSend({
      properties: {
        $current_url: "https://jobs.ikr.one/login?next=/home",
        contact: "ada@example.com",
      },
    });
    expect(sent.properties).toEqual(
      expect.objectContaining({
        $current_url: "https://jobs.ikr.one/login",
        contact: "[redacted]",
        product: "jobos",
        product_name: "jobOS",
        app_domain: "jobs.ikr.one",
        environment: "development",
        site_section: "landing",
      }),
    );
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

  it("restores the signed-in Firebase UID after a sibling changes the shared cookie", async () => {
    const { initPostHog, identifyUser } = await import("./posthog");
    expect(initPostHog({ VITE_POSTHOG_KEY: "phc_test" }, "jobs.ikr.one")).toBe(true);
    identifyUser("firebase-uid");
    get_distinct_id.mockReturnValue("sibling-anonymous-id");
    const beforeSend = init.mock.calls[0]?.[1]?.before_send as (event: { properties?: Record<string, unknown> }) => {
      properties?: Record<string, unknown>;
    };
    const sent = beforeSend({ properties: { distinct_id: "sibling-anonymous-id" } });
    expect(identify).toHaveBeenCalledTimes(2);
    expect(identify).toHaveBeenLastCalledWith("firebase-uid");
    expect(sent.properties?.distinct_id).toBe("firebase-uid");
    expect(sent.properties?.product).toBe("jobos");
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
    expect(register).toHaveBeenCalledWith(
      expect.objectContaining({
        product: "jobos",
        environment: "development",
      }),
    );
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

  it("does not reset a signed-out first load that never identified", async () => {
    const { initPostHog, resetUserIfIdentified } = await import("./posthog");
    expect(initPostHog({ VITE_POSTHOG_KEY: "phc_test" })).toBe(true);
    resetUserIfIdentified();
    expect(reset).not.toHaveBeenCalled();
  });

  it("resets after this tab identified and the session later ends", async () => {
    const { initPostHog, identifyUser, resetUserIfIdentified } = await import("./posthog");
    expect(initPostHog({ VITE_POSTHOG_KEY: "phc_test" })).toBe(true);
    identifyUser("firebase-uid");
    resetUserIfIdentified();
    expect(reset).toHaveBeenCalledTimes(1);
  });

  it("no-ops identify and reset when PostHog is not initialized", async () => {
    const { identifyUser, resetUser } = await import("./posthog");
    identifyUser("jobos-509314:firebase-uid");
    resetUser();
    expect(identify).not.toHaveBeenCalled();
    expect(reset).not.toHaveBeenCalled();
  });
});
