import { describe, expect, it } from "vitest";
import { getAnalyticsEnvironment, getSiteSection, normalizePathname, SITE_SECTIONS } from "./sections";

describe("getSiteSection", () => {
  it("maps every jobOS app area to a clean site_section", () => {
    const cases: Array<[string, ReturnType<typeof getSiteSection>]> = [
      ["/", "landing"],
      ["/start", "landing"],
      ["/home", "dashboard"],
      ["/board", "jobs"],
      ["/board/", "jobs"],
      ["/agents", "agents"],
      ["/loops", "loops"],
      ["/admin/loops", "loops"],
      ["/profile", "profile"],
      ["/onboarding", "profile"],
      ["/admin", "settings"],
      ["/admin/users", "settings"],
      ["/admin/data", "settings"],
      ["/admin/skills", "settings"],
      ["/admin/memory", "settings"],
      ["/login", "auth"],
      ["/signin", "auth"],
      ["/admin/signup", "auth"],
      ["/missing", "other"],
      ["/admin/unknown", "settings"],
    ];
    for (const [pathname, section] of cases) {
      expect(getSiteSection(pathname), pathname).toBe(section);
    }
  });

  it("matches React Router case-insensitive paths", () => {
    expect(getSiteSection("/BOARD")).toBe("jobs");
    expect(getSiteSection("/ADMIN/LOOPS")).toBe("loops");
    expect(getSiteSection("/Login")).toBe("auth");
  });

  it("ignores query strings and hashes", () => {
    expect(getSiteSection("/board?pipeline")).toBe("jobs");
    expect(getSiteSection("/login?next=/home")).toBe("auth");
    expect(getSiteSection("/onboarding#resume")).toBe("profile");
  });

  it("returns only known section names", () => {
    expect(SITE_SECTIONS).toContain(getSiteSection("/home"));
    expect(SITE_SECTIONS).toContain(getSiteSection("/nope"));
  });
});

describe("normalizePathname", () => {
  it("strips trailing slashes except for root", () => {
    expect(normalizePathname("/")).toBe("/");
    expect(normalizePathname("/home/")).toBe("/home");
  });
});

describe("getAnalyticsEnvironment", () => {
  it("classifies production, preview, and local hosts", () => {
    expect(getAnalyticsEnvironment("jobs.ikr.one")).toBe("production");
    expect(getAnalyticsEnvironment("JOBS.IKR.ONE")).toBe("production");
    expect(getAnalyticsEnvironment("localhost")).toBe("development");
    expect(getAnalyticsEnvironment("127.0.0.1")).toBe("development");
    expect(getAnalyticsEnvironment("preview.jobs.ikr.one")).toBe("preview");
    expect(getAnalyticsEnvironment("jobos-command-xyz.run.app")).toBe("preview");
    expect(getAnalyticsEnvironment("staging.example.com")).toBe("preview");
  });
});
