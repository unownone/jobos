import { beforeEach, describe, expect, it } from "vitest";
import { clearApiCache, peekCache, rememberCache } from "./api";

describe("metrics memory cache", () => {
  beforeEach(() => {
    clearApiCache();
  });

  it("stores a body and returns it on peek", () => {
    rememberCache("/api/metrics", { revision: 1, jobs: { total: 4 } });
    expect(peekCache<{ revision: number; jobs: { total: number } }>("/api/metrics")).toEqual({
      revision: 1,
      jobs: { total: 4 },
    });
  });

  it("replaces an older revision", () => {
    rememberCache("/api/metrics", { revision: 1, jobs: { total: 1 } });
    rememberCache("/api/metrics", { revision: 3, jobs: { total: 9 } });
    expect(peekCache<{ jobs: { total: number } }>("/api/metrics")?.jobs.total).toBe(9);
  });

  it("keeps the newer body when an older revision arrives", () => {
    rememberCache("/api/metrics", { revision: 5, jobs: { total: 5 } });
    const kept = rememberCache("/api/metrics", { revision: 2, jobs: { total: 2 } });
    expect((kept as { jobs: { total: number } }).jobs.total).toBe(5);
    expect(peekCache<{ jobs: { total: number } }>("/api/metrics")?.jobs.total).toBe(5);
  });
});
