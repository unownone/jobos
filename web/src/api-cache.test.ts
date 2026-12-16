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

it("discards a previous user's delayed response and csrf after Google login", async () => {
  const { api } = await import("./api");
  const { vi } = await import("vitest");
  clearApiCache();
  let resolve!: (response: Response) => void;
  const delayed = new Promise<Response>(done => {resolve = done;});
  const fetcher = vi.fn().mockReturnValueOnce(delayed)
    .mockResolvedValueOnce(Response.json({ csrf: "new" }))
    .mockResolvedValueOnce(Response.json({}));
  vi.stubGlobal("fetch", fetcher);
  try {
    const old = api("/api/jobs");
    await api("/api/auth/firebase", {method:"POST"});
    resolve(Response.json({jobs:["private"],csrf:"old"}));
    await expect(old).rejects.toMatchObject({name:"AbortError"});
    expect(peekCache("/api/jobs")).toBeUndefined();
    await api("/api/jobs",{method:"POST"});
    expect(fetcher.mock.calls[2][1].headers.get("X-CSRF")).toBe("new");
  } finally {
    vi.unstubAllGlobals();
    clearApiCache();
  }
});

it("accepts a lower local revision from a different Hub process", () => {
  rememberCache("/api/jobs", {revision_epoch:"a", revision:99});
  rememberCache("/api/jobs", {revision_epoch:"b", revision:1});
  expect(peekCache("/api/jobs")).toMatchObject({revision_epoch:"b"});
});
