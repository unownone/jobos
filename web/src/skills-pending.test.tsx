import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { Skills } from "./hub";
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

const SKILL_LIST = {
  skills: [{ id: "s1", slug: "find", name: "find", status: "approved", tags: [] as string[] }],
  total: 1,
};

const MCP_LIST = {
  mcps: [{ id: "m1", slug: "exa", name: "exa" }],
  total: 1,
};

function setupSkills() {
  return render(
    <MemoryRouter>
      <Skills me={ME} />
    </MemoryRouter>,
  );
}

describe("skills pending", () => {
  const skillsLoads: ReturnType<typeof deferred<typeof SKILL_LIST>>[] = [];
  const mcpsLoads: ReturnType<typeof deferred<typeof MCP_LIST>>[] = [];

  beforeEach(() => {
    fetchApi.mockReset();
    skillsLoads.length = 0;
    mcpsLoads.length = 0;
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve({ onboarded: true });
      if (path.startsWith("/api/registry/skills?") && (!init || !init.method)) {
        const d = deferred<typeof SKILL_LIST>();
        skillsLoads.push(d);
        return d.promise;
      }
      if (path.startsWith("/api/registry/mcps?") && (!init || !init.method)) {
        const d = deferred<typeof MCP_LIST>();
        mcpsLoads.push(d);
        return d.promise;
      }
      return Promise.resolve({});
    });
  });

  it("scaffolds both lists before boot; Apply stays Apply", () => {
    setupSkills();
    const skillsRegion = document.querySelector('[data-pending-region="skills"]');
    const mcpsRegion = document.querySelector('[data-pending-region="mcps"]');
    expect(skillsRegion).toHaveAttribute("aria-busy", "true");
    expect(mcpsRegion).toHaveAttribute("aria-busy", "true");
    expect(within(skillsRegion as HTMLElement).getByText("Loading skills…")).toBeInTheDocument();
    expect(within(mcpsRegion as HTMLElement).getByText("Loading MCPs…")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Apply" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Seed" })).toBeDisabled();
    expect(screen.queryByText(/No skills match/)).toBeNull();
    expect(screen.queryByText(/No MCPs match/)).toBeNull();
  });

  it("labels Apply while reload is in flight and disables skills Next", async () => {
    const user = userEvent.setup();
    setupSkills();
    await waitFor(() => expect(skillsLoads.length).toBeGreaterThan(0));
    await waitFor(() => expect(mcpsLoads.length).toBeGreaterThan(0));
    skillsLoads[skillsLoads.length - 1].resolve(SKILL_LIST);
    mcpsLoads[mcpsLoads.length - 1].resolve(MCP_LIST);
    await screen.findByText("find");
    expect(screen.getByText("exa")).toBeInTheDocument();
    const apply = screen.getByRole("button", { name: "Apply" });
    expect(apply).toBeEnabled();
    await user.click(apply);
    expect(screen.getByRole("button", { name: "Applying…" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Seed" })).toBeDisabled();
    expect(screen.getByText("find")).toBeInTheDocument();
    const skillsRegion = document.querySelector('[data-pending-region="skills"]');
    const mcpsRegion = document.querySelector('[data-pending-region="mcps"]');
    expect(skillsRegion).toHaveAttribute("aria-busy", "true");
    expect(mcpsRegion).toHaveAttribute("aria-busy", "true");
    const nextButtons = screen.getAllByRole("button", { name: "Next" });
    expect(nextButtons[0]).toBeDisabled();
    await waitFor(() => expect(skillsLoads.length).toBeGreaterThan(1));
    await waitFor(() => expect(mcpsLoads.length).toBeGreaterThan(1));
    skillsLoads[skillsLoads.length - 1].resolve(SKILL_LIST);
    mcpsLoads[mcpsLoads.length - 1].resolve(MCP_LIST);
    await waitFor(() => expect(screen.getByRole("button", { name: "Apply" })).toBeEnabled());
  });

  it("scaffolds skill detail while open is deferred", async () => {
    const user = userEvent.setup();
    const openGate = deferred<{
      skill: { id: string; slug: string; name: string; body: string; status: string; tags: string[] };
      uses: unknown[];
    }>();
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve({ onboarded: true });
      if (path.startsWith("/api/registry/skills?") && (!init || !init.method)) {
        const d = deferred<typeof SKILL_LIST>();
        skillsLoads.push(d);
        return d.promise;
      }
      if (path.startsWith("/api/registry/mcps?") && (!init || !init.method)) {
        const d = deferred<typeof MCP_LIST>();
        mcpsLoads.push(d);
        return d.promise;
      }
      if (path === "/api/registry/skills/s1") return openGate.promise;
      return Promise.resolve({});
    });
    setupSkills();
    await waitFor(() => expect(skillsLoads.length).toBeGreaterThan(0));
    skillsLoads[skillsLoads.length - 1].resolve(SKILL_LIST);
    mcpsLoads[mcpsLoads.length - 1].resolve(MCP_LIST);
    await screen.findByText("find");
    await user.click(screen.getByRole("button", { name: /find/ }));
    expect(screen.getByRole("button", { name: /find/ })).toBeDisabled();
    const detailRegion = document.querySelector('[data-pending-region="skill-detail"]');
    expect(detailRegion).toHaveAttribute("aria-busy", "true");
    expect(within(detailRegion as HTMLElement).getByText("Loading skill…")).toBeInTheDocument();
    openGate.resolve({
      skill: { id: "s1", slug: "find", name: "find", body: "hello", status: "approved", tags: [] },
      uses: [],
    });
    await screen.findByText("hello");
    expect(within(detailRegion as HTMLElement).queryByText("Loading skill…")).toBeNull();
  });

  it("labels Save skill while PATCH is in flight and surfaces errors", async () => {
    const user = userEvent.setup();
    const patchGate = deferred<{ skill?: { slug: string } }>();
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve({ onboarded: true });
      if (path.startsWith("/api/registry/skills?") && (!init || !init.method)) {
        const d = deferred<typeof SKILL_LIST>();
        skillsLoads.push(d);
        return d.promise;
      }
      if (path.startsWith("/api/registry/mcps?") && (!init || !init.method)) {
        const d = deferred<typeof MCP_LIST>();
        mcpsLoads.push(d);
        return d.promise;
      }
      if (path === "/api/registry/skills/s1" && (!init || !init.method)) {
        return Promise.resolve({
          skill: { id: "s1", slug: "find", name: "find", body: "hello", status: "approved", tags: [] },
          uses: [],
        });
      }
      if (path === "/api/registry/skills/s1" && init?.method === "PATCH") return patchGate.promise;
      return Promise.resolve({});
    });
    setupSkills();
    await waitFor(() => expect(skillsLoads.length).toBeGreaterThan(0));
    skillsLoads[skillsLoads.length - 1].resolve(SKILL_LIST);
    mcpsLoads[mcpsLoads.length - 1].resolve(MCP_LIST);
    await screen.findByText("find");
    await user.click(screen.getByRole("button", { name: /find/ }));
    await screen.findByText("hello");
    await user.click(screen.getByRole("button", { name: "Edit" }));
    await user.click(screen.getByRole("button", { name: "Save skill" }));
    expect(screen.getByRole("button", { name: "Saving…" })).toBeDisabled();
    patchGate.reject(new Error("skill failed"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Save skill" })).toBeEnabled());
    expect(screen.getByText("skill failed")).toBeInTheDocument();
  });

  it("forks a starter instead of patching the shared catalog", async () => {
    const user = userEvent.setup();
    const calls: { path: string; method?: string; body?: string }[] = [];
    fetchApi.mockImplementation((path, init) => {
      calls.push({ path: String(path), method: init?.method, body: typeof init?.body === "string" ? init.body : undefined });
      if (path === "/api/candidate/status") return Promise.resolve({ onboarded: true });
      if (path.startsWith("/api/registry/skills?") && (!init || !init.method)) {
        return Promise.resolve({
          skills: [{ id: "s1", account_id: "shared", slug: "find", name: "find", status: "approved", tags: [] }],
          total: 1,
        });
      }
      if (path.startsWith("/api/registry/mcps?") && (!init || !init.method)) return Promise.resolve(MCP_LIST);
      if (path === "/api/registry/skills/s1" && (!init || !init.method)) {
        return Promise.resolve({
          skill: { id: "s1", account_id: "shared", slug: "find", name: "find", body: "hello", status: "approved", tags: [] },
          uses: [],
        });
      }
      if (path === "/api/registry/skills/s1/fork" && init?.method === "POST") {
        return Promise.resolve({ skill: { id: "s2", account_id: "acc_a", slug: "find", name: "find", scope: "local" } });
      }
      if (path === "/api/registry/skills/s2" && init?.method === "PATCH") {
        return Promise.resolve({ skill: { id: "s2", account_id: "acc_a", slug: "find", name: "find" } });
      }
      if (path === "/api/registry/skills/s2" && (!init || !init.method)) {
        return Promise.resolve({
          skill: { id: "s2", account_id: "acc_a", slug: "find", name: "find", body: "hello", status: "draft", tags: [] },
          uses: [],
        });
      }
      return Promise.resolve({});
    });
    setupSkills();
    await screen.findByText("find");
    await user.click(screen.getByRole("button", { name: /find/ }));
    await user.click(screen.getByRole("button", { name: "Edit" }));
    expect(screen.getByText(/This starter is read-only/)).toBeInTheDocument();
    const status = within(document.querySelector("form.registry-edit") as HTMLElement).getByLabelText("Status");
    expect(status).toHaveValue("draft");
    expect(status).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Save private copy" }));
    await waitFor(() => {
      expect(calls.some((call) => call.path === "/api/registry/skills/s1/fork" && call.method === "POST")).toBe(true);
      const patch = calls.find((call) => call.path === "/api/registry/skills/s2" && call.method === "PATCH");
      expect(patch?.body && JSON.parse(patch.body).status).toBe("draft");
      expect(calls.some((call) => call.path === "/api/registry/skills/s1" && call.method === "PATCH")).toBe(false);
    });
  });

  it("forks a blank-account starter once and retries the private copy", async () => {
    const user = userEvent.setup();
    let patches = 0;
    const calls: { path: string; method?: string }[] = [];
    fetchApi.mockImplementation((path, init) => {
      calls.push({ path: String(path), method: init?.method });
      if (path === "/api/candidate/status") return Promise.resolve({ onboarded: true });
      if (path.startsWith("/api/registry/skills?") && (!init || !init.method)) {
        return Promise.resolve({
          skills: [{ id: "s1", account_id: "", slug: "find", name: "find", status: "approved", tags: [] }],
          total: 1,
        });
      }
      if (path.startsWith("/api/registry/mcps?") && (!init || !init.method)) return Promise.resolve(MCP_LIST);
      if (path === "/api/registry/skills/s1" && (!init || !init.method)) {
        return Promise.resolve({
          skill: { id: "s1", account_id: "", slug: "find", name: "find", body: "hello", status: "approved", tags: [] },
          uses: [],
        });
      }
      if (path === "/api/registry/skills/s1/fork" && init?.method === "POST") {
        return Promise.resolve({ skill: { id: "s2", account_id: "acc_a", slug: "find", name: "find", scope: "local", status: "draft", tags: [] } });
      }
      if (path === "/api/registry/skills/s2" && init?.method === "PATCH") {
        patches += 1;
        if (patches === 1) return Promise.reject(new Error("patch failed"));
        return Promise.resolve({ skill: { id: "s2", account_id: "acc_a", slug: "find", name: "find" } });
      }
      if (path === "/api/registry/skills/s2" && (!init || !init.method)) {
        return Promise.resolve({
          skill: { id: "s2", account_id: "acc_a", slug: "find", name: "find", body: "hello", status: "draft", tags: [] },
          uses: [],
        });
      }
      return Promise.resolve({});
    });
    setupSkills();
    await screen.findByText("find");
    await user.click(screen.getByRole("button", { name: /find/ }));
    await user.click(screen.getByRole("button", { name: "Edit" }));
    await user.click(screen.getByRole("button", { name: "Save private copy" }));
    await screen.findByText("patch failed");
    await user.click(screen.getByRole("button", { name: "Save skill" }));
    await waitFor(() => {
      expect(calls.filter((call) => call.path === "/api/registry/skills/s1/fork" && call.method === "POST")).toHaveLength(1);
      expect(calls.filter((call) => call.path === "/api/registry/skills/s2" && call.method === "PATCH")).toHaveLength(2);
      expect(calls.some((call) => call.path === "/api/registry/skills/s1" && call.method === "PATCH")).toBe(false);
    });
  });

  it("labels Seed while POST is in flight and surfaces errors", async () => {
    const user = userEvent.setup();
    const seedGate = deferred<{ seeded?: number }>();
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve({ onboarded: true });
      if (path.startsWith("/api/registry/skills?") && (!init || !init.method)) {
        const d = deferred<typeof SKILL_LIST>();
        skillsLoads.push(d);
        return d.promise;
      }
      if (path.startsWith("/api/registry/mcps?") && (!init || !init.method)) {
        const d = deferred<typeof MCP_LIST>();
        mcpsLoads.push(d);
        return d.promise;
      }
      if (path === "/api/registry/seed" && init?.method === "POST") return seedGate.promise;
      return Promise.resolve({});
    });
    setupSkills();
    await waitFor(() => expect(skillsLoads.length).toBeGreaterThan(0));
    skillsLoads[skillsLoads.length - 1].resolve(SKILL_LIST);
    mcpsLoads[mcpsLoads.length - 1].resolve(MCP_LIST);
    await screen.findByText("find");
    await user.click(screen.getByRole("button", { name: "Seed" }));
    expect(screen.getByRole("button", { name: "Seeding…" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Apply" })).toBeDisabled();
    seedGate.reject(new Error("seed failed"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Seed" })).toBeEnabled());
    expect(screen.getByText("seed failed")).toBeInTheDocument();
  });
});
