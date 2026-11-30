import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { Data, Memory } from "./hub";
import { deferred } from "./test-deferred";

vi.mock("./api", () => ({
  api: vi.fn(),
  ApiError: class ApiError extends Error {
    status: number;
    data: unknown;
    constructor(message: string, status: number, data: unknown) {
      super(message);
      this.status = status;
      this.data = data;
    }
  },
}));

const fetchApi = vi.mocked(api);

const ME = { actor: "ada", role: "admin" as const };

function setupMemory() {
  return render(
    <MemoryRouter>
      <Memory me={ME} />
    </MemoryRouter>,
  );
}

function setupData() {
  return render(
    <MemoryRouter>
      <Data me={ME} />
    </MemoryRouter>,
  );
}

describe("memory pending", () => {
  const graphLoads: ReturnType<typeof deferred<{ nodes?: { id: string; type: string; label: string; body?: string }[]; edges?: unknown[] }>>[] = [];

  beforeEach(() => {
    fetchApi.mockReset();
    graphLoads.length = 0;
    fetchApi.mockImplementation((path, init) => {
      if (typeof path === "string" && (path === "/api/memory/graph" || path.startsWith("/api/memory/graph?")) && (!init || !init.method)) {
        const d = deferred<{ nodes?: { id: string; type: string; label: string; body?: string }[]; edges?: unknown[] }>();
        graphLoads.push(d);
        return d.promise;
      }
      return Promise.resolve({});
    });
  });

  it("scaffolds while the graph load is deferred", () => {
    setupMemory();
    const region = document.querySelector('[data-pending-region="memory"]');
    expect(region).toHaveAttribute("aria-busy", "true");
    expect(within(region as HTMLElement).getByText("Loading memory…")).toBeInTheDocument();
    expect(screen.queryByRole("img", { name: "Hunt memory graph" })).toBeNull();
  });

  it("surfaces add errors and disables inputs while POST is pending", async () => {
    const user = userEvent.setup();
    const post = deferred<unknown>();
    fetchApi.mockImplementation((path, init) => {
      if (typeof path === "string" && (path === "/api/memory/graph" || path.startsWith("/api/memory/graph?")) && (!init || !init.method)) {
        const d = deferred<{ nodes?: { id: string; type: string; label: string; body?: string }[]; edges?: unknown[] }>();
        graphLoads.push(d);
        return d.promise;
      }
      if (path === "/api/memory/items" && init?.method === "POST") return post.promise;
      return Promise.resolve({});
    });
    setupMemory();
    await waitFor(() => expect(graphLoads.length).toBeGreaterThan(0));
    graphLoads[graphLoads.length - 1].resolve({
      nodes: [{ id: "memory:1", type: "memory", label: "Portal quirk", body: "captcha" }],
      edges: [],
    });
    await screen.findByText("Portal quirk");
    await user.click(screen.getByText("Portal quirk"));
    expect(screen.getByRole("button", { name: "Add fact" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Add fact" }));
    expect(screen.getByRole("button", { name: "Adding…" })).toBeDisabled();
    expect(screen.getByLabelText("Title")).toBeDisabled();
    expect(screen.getByLabelText("Body")).toBeDisabled();
    post.reject(new Error("store failed"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Add fact" })).toBeEnabled());
    expect(screen.getByText("store failed")).toBeInTheDocument();
    expect(screen.queryByText("Stored")).toBeNull();
  });

  it("labels delete while DELETE is in flight and closes the drawer on success", async () => {
    const user = userEvent.setup();
    const del = deferred<unknown>();
    fetchApi.mockImplementation((path, init) => {
      if (typeof path === "string" && (path === "/api/memory/graph" || path.startsWith("/api/memory/graph?")) && (!init || !init.method)) {
        const d = deferred<{ nodes?: { id: string; type: string; label: string; body?: string }[]; edges?: unknown[] }>();
        graphLoads.push(d);
        return d.promise;
      }
      if (path === "/api/memory/items/1" && init?.method === "DELETE") return del.promise;
      return Promise.resolve({});
    });
    setupMemory();
    await waitFor(() => expect(graphLoads.length).toBeGreaterThan(0));
    graphLoads[graphLoads.length - 1].resolve({
      nodes: [{ id: "memory:1", type: "memory", label: "Portal quirk", body: "captcha" }],
      edges: [],
    });
    await screen.findByText("Portal quirk");
    await user.click(screen.getByText("Portal quirk"));
    await user.click(document.getElementById("save-item")!);
    expect(screen.getByRole("button", { name: "Deleting…" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Add fact" })).toBeDisabled();
    del.resolve({});
    await waitFor(() => expect(graphLoads.length).toBeGreaterThan(1));
    graphLoads[graphLoads.length - 1].resolve({ nodes: [], edges: [] });
    await waitFor(() => expect(screen.queryByRole("button", { name: "Add fact" })).toBeNull());
  });
});

describe("data pending", () => {
  const jobsLoads: ReturnType<typeof deferred<{ jobs?: { company: string; title: string }[] }>>[] = [];
  const peopleLoads: ReturnType<typeof deferred<{ people?: { name: string; title: string }[] }>>[] = [];

  beforeEach(() => {
    fetchApi.mockReset();
    jobsLoads.length = 0;
    peopleLoads.length = 0;
    fetchApi.mockImplementation((path, init) => {
      if (typeof path === "string" && (path === "/api/jobs" || path.startsWith("/api/jobs?")) && (!init || !init.method)) {
        const d = deferred<{ jobs?: { company: string; title: string }[] }>();
        jobsLoads.push(d);
        return d.promise;
      }
      if (path === "/api/people" && (!init || !init.method)) {
        const d = deferred<{ people?: { name: string; title: string }[] }>();
        peopleLoads.push(d);
        return d.promise;
      }
      return Promise.resolve({});
    });
  });

  const tabNames = ["jobs", "people", "candidate", "skills", "mcps", "memory"] as const;

  it("scaffolds jobs on first paint and disables all tabs", () => {
    setupData();
    const region = document.querySelector('[data-pending-region="data"]');
    expect(region).toHaveAttribute("aria-busy", "true");
    expect(within(region as HTMLElement).getByText("Loading jobs…")).toBeInTheDocument();
    for (const name of tabNames) {
      expect(screen.getByRole("button", { name })).toBeDisabled();
    }
  });

  it("reloads when switching tabs", async () => {
    const user = userEvent.setup();
    setupData();
    await waitFor(() => expect(jobsLoads.length).toBeGreaterThan(0));
    jobsLoads[jobsLoads.length - 1].resolve({ jobs: [{ company: "Acme", title: "Engineer" }] });
    await screen.findByText("Acme Engineer");
    for (const name of tabNames) {
      expect(screen.getByRole("button", { name })).toBeEnabled();
    }
    await user.click(screen.getByRole("button", { name: "people" }));
    expect(screen.queryByText("Acme Engineer")).toBeNull();
    const region = document.querySelector('[data-pending-region="data"]');
    expect(region).toHaveAttribute("aria-busy", "true");
    expect(within(region as HTMLElement).getByText("Loading people…")).toBeInTheDocument();
    for (const name of tabNames) {
      expect(screen.getByRole("button", { name })).toBeDisabled();
    }
    await waitFor(() => expect(peopleLoads.length).toBeGreaterThan(0));
    peopleLoads[peopleLoads.length - 1].resolve({ people: [{ name: "Ada", title: "Engineer" }] });
    await screen.findByText("Ada Engineer");
    for (const name of tabNames) {
      expect(screen.getByRole("button", { name })).toBeEnabled();
    }
  });
});
