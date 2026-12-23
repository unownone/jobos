import { describe, expect, it } from "vitest";
import { sanitizeAnalyticsProperties, stripUrlQueryAndHash } from "./privacy";

describe("analytics privacy", () => {
  it("strips query strings and hashes from URLs", () => {
    expect(stripUrlQueryAndHash("https://jobs.ikr.one/login?next=/home#token")).toBe("https://jobs.ikr.one/login");
    expect(stripUrlQueryAndHash("/admin/signup?bootstrap=secret")).toBe("/admin/signup");
  });

  it("redacts email-shaped property values and keeps status enums", () => {
    expect(
      sanitizeAnalyticsProperties({
        $current_url: "https://jobs.ikr.one/onboarding?email=ada@example.com",
        $session_entry_url: "https://jobs.ikr.one/board?pipeline#tab",
        status: "shortlisted",
        contact: "ada@example.com",
      }),
    ).toEqual({
      $current_url: "https://jobs.ikr.one/onboarding",
      $session_entry_url: "https://jobs.ikr.one/board",
      status: "shortlisted",
      contact: "[redacted]",
    });
  });
});
