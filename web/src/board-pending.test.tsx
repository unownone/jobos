import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { Board, Loops } from "./hub";
import { deferred } from "./test-deferred";

vi.mock("./api", () => ({
  api: vi.fn(),
  peekCache: vi.fn(() => undefined),
  rememberCache: vi.fn(),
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

const CANDIDATE_STATUS = {
  onboarded: true,
  resume_present: false,
  ready_for_agents: false,
};

const JOB = {
  id: "j1",
  company: "Acme",
  title: "Engineer",
  status: "discovered",
  url: "",
  apply_url: "",
};

function setupBoard() {
  return render(
    <MemoryRouter>
      <Board me={{ actor: "ada", role: "admin" }} />
    </MemoryRouter>,
  );
}

describe("board pending", () => {
  const jobLoads: ReturnType<typeof deferred<{ jobs?: typeof JOB[] }>>[] = [];

  beforeEach(() => {
    fetchApi.mockReset();
    jobLoads.length = 0;
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve(CANDIDATE_STATUS);
      if (path === "/api/metrics") return Promise.resolve({ jobs: { total: 0, stopped: 0, by_status: {} }, agents: { connections: 0, working: 0, grants: [] } });
      if (path === "/api/dashboard") return Promise.resolve({ connections: 0, working: 0, grants: [] });
      if (typeof path === "string" && path.startsWith("/api/jobs") && (!init || !init.method)) {
        const d = deferred<{ jobs?: typeof JOB[]; total?: number; matched?: number }>();
        jobLoads.push(d);
        return d.promise;
      }
      return Promise.resolve({});
    });
  });

  it("shows the expiry window and distinguishes estimates from employer deadlines", async () => {
    const rows = [-1, 24, 72].map(hours => ({
      ...JOB, id: String(hours), expires_at: new Date(Date.now() + hours * 3600000).toISOString(),
      expiry_source: hours === 24 ? "employer" : "created",
    }));
    fetchApi.mockImplementation(async path => {
      if (path === "/api/candidate/status") return CANDIDATE_STATUS;
      if (path === "/api/metrics") return {jobs: {total: rows.length}, agents: {}};
      if (path.startsWith("/api/jobs?")) return {jobs: rows, matched: rows.length};
      return {};
    });
    setupBoard();
    for (const state of ["Fresh", "Expiring", "Stale"]) expect(await screen.findByText(state)).toBeInTheDocument();
    expect(screen.getByText(/Employer deadline/)).toBeInTheDocument();
    expect(screen.getAllByText(/Estimated expiry/)).toHaveLength(2);
  });

  it("saves filters, changes status and links an existing person without replacing prior links", async () => {
    const user = userEvent.setup();
    const tags: unknown[] = [];
    fetchApi.mockImplementation(async (path, init) => {
      if (path === "/api/candidate/status") return CANDIDATE_STATUS;
      if (path === "/api/metrics") return {jobs: {total: 1}, agents: {}};
      if (path === "/api/job-tags") {
        if (init?.method === "POST") tags.push(JSON.parse(String(init.body)));
        return {tags};
      }
      if (path.startsWith("/api/jobs?")) return {jobs: [JOB], matched: 1, total: 1, next_statuses: {discovered: ["shortlisted"]}};
      if (path === "/api/people") return {people: [{name: "Pat", id: "p1", job_id: "j2"}]};
      return {};
    });
    setupBoard();
    await screen.findByText("Acme");
    await user.selectOptions(screen.getByLabelText("Filter by status"), "discovered");
    await user.click(screen.getByText("Create board"));
    await user.type(screen.getByLabelText("Board name"), "A-List");
    await user.click(screen.getByText("Save board"));
    await waitFor(() => expect(fetchApi.mock.calls.some(([path]) => path.includes("board=A-List"))).toBe(true));
    expect(tags).toEqual([{name: "A-List", value_type: "boolean", board: {status: "discovered"}}]);
    await user.click(screen.getByRole("button", {name: "Status view"}));
    await user.selectOptions(screen.getByLabelText("Status for Acme Engineer"), "shortlisted");
    await waitFor(() => expect(fetchApi).toHaveBeenCalledWith("/api/jobs/j1", {method: "PATCH", body: JSON.stringify({status: "shortlisted"})}));
    await user.click(screen.getByRole("button", {name: "Outreach view"}));
    await user.selectOptions(await screen.findByLabelText("Link existing contact"), "p1");
    await waitFor(() => expect(fetchApi).toHaveBeenCalledWith("/api/people/p1", {method: "PATCH", body: JSON.stringify({job_id: "j2", other_job_ids: ["j1"]})}));
  });

  it("keeps tag edits across a late detail response and distinguishes false from removal", async () => {
    const user = userEvent.setup();
    const detail = deferred<unknown>();
    const flags = ["pay_unconfirmed", "remote", "other"].map(name => ({ name, value_type: "boolean" }));
    const job = { ...JOB, tags: [{ ...flags[0], value: true }] };
    fetchApi.mockImplementation(async (path, init) => {
      if (path === "/api/candidate/status") return CANDIDATE_STATUS;
      if (path === "/api/metrics") return { jobs: { total: 1, by_status: {} }, agents: {} };
      if (path === "/api/job-tags") return { tags: flags };
      if (path === "/api/jobs/j1" && !init?.method) return detail.promise;
      if (path.startsWith("/api/jobs?")) return { jobs: [job], matched: 1, total: 1 };
      return {};
    });
    setupBoard();
    await user.click(await screen.findByText("Acme"));
    await user.click(await within(screen.getByRole("dialog")).findByText("pay_unconfirmed"));
    await user.click(within(screen.getByRole("dialog")).getByText("remote"));
    await user.selectOptions(screen.getByLabelText("remote value"), "false");
    await act(async () => detail.resolve({ job: { ...job, tags: [...job.tags, { ...flags[2], value: null }] } }));
    expect(screen.getByRole("checkbox", { name: /pay_unconfirmed/ })).not.toBeChecked();
    expect(screen.getByLabelText("remote value")).toHaveValue("false");
    expect(screen.getByRole("checkbox", { name: /other/ })).toBeChecked();
    await user.click(screen.getByRole("button", { name: "Save tags" }));
    expect(await screen.findByText("Tags saved")).toBeInTheDocument();
    expect(fetchApi).toHaveBeenCalledWith("/api/jobs/j1/tags", expect.objectContaining({
      method: "PUT", body: JSON.stringify({ tags: [{ ...flags[2], value: null }, { ...flags[1], value: false }] }),
    }));
  });

  it("assigns a typed tag and filters and sorts by it", async () => {
    const user = userEvent.setup();
    vi.stubGlobal("matchMedia", vi.fn(() => ({ matches: true })));
    const salary = { name: "salary", value_type: "int" };
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve(CANDIDATE_STATUS);
      if (path === "/api/metrics") return Promise.resolve({ jobs: { total: 1, by_status: { discovered: 1 } }, agents: {} });
      if (path === "/api/job-tags") return Promise.resolve({ tags: [salary] });
      if (path === "/api/jobs/j1" && !init?.method) return Promise.resolve({ job: JOB });
      if (typeof path === "string" && path.startsWith("/api/jobs?") && !init?.method) return Promise.resolve({ jobs: [JOB], matched: 1, total: 1 });
      return Promise.resolve({});
    });
    setupBoard();
    await user.click(await screen.findByText("Acme"));
    await user.click(await screen.findByRole("checkbox", { name: /salary/ }));
    await user.type(screen.getByLabelText("salary value"), "120000");
    await user.click(screen.getByRole("button", { name: "Save tags" }));
    await waitFor(() => expect(fetchApi).toHaveBeenCalledWith("/api/jobs/j1/tags", expect.objectContaining({ method: "PUT", body: JSON.stringify({ tags: [{ ...salary, value: 120000 }] }) })));
    await user.click(screen.getByRole("button", { name: "Close job details" }));
    await user.selectOptions(screen.getByLabelText("Filter by tag"), "salary");
    await user.selectOptions(screen.getByLabelText("Sort by tag value"), "salary");
    await waitFor(() => expect(fetchApi.mock.calls.some(([path]) => typeof path === "string" && path.includes("tag=salary") && path.includes("sort_tag=salary"))).toBe(true));
    vi.unstubAllGlobals();
  });

  it("scaffolds jobs while the first load is deferred", () => {
    setupBoard();
    const region = document.querySelector('[data-pending-region="jobs"]');
    expect(region).toHaveAttribute("aria-busy", "true");
    expect(within(region as HTMLElement).getByText("Loading jobs…")).toBeInTheDocument();
    expect(screen.queryByText("No jobs on the board yet")).toBeNull();
    expect(screen.getByRole("button", { name: "Refresh" })).toBeDisabled();
  });

  it("keeps empty copy during refresh and restores the button after", async () => {
    const user = userEvent.setup();
    setupBoard();
    await waitFor(() => expect(jobLoads.length).toBeGreaterThan(0));
    jobLoads[jobLoads.length - 1].resolve({ jobs: [] });
    await screen.findByText("No jobs on the board yet");
    const refresh = screen.getByRole("button", { name: "Refresh" });
    expect(refresh).toBeEnabled();
    await user.click(refresh);
    expect(screen.getByRole("button", { name: "Refreshing…" })).toBeDisabled();
    expect(screen.getByText("No jobs on the board yet")).toBeInTheDocument();
    await waitFor(() => expect(jobLoads.length).toBeGreaterThan(1));
    jobLoads[jobLoads.length - 1].resolve({ jobs: [] });
    await waitFor(() => expect(screen.getByRole("button", { name: "Refresh" })).toBeEnabled());
  });

  it("disables row actions while save is pending and surfaces save errors", async () => {
    const user = userEvent.setup();
    const patch = deferred<{ job: typeof JOB }>();
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve(CANDIDATE_STATUS);
      if (path === "/api/metrics") return Promise.resolve({ jobs: { total: 1, stopped: 0, by_status: { discovered: 1 } }, agents: { connections: 0, working: 0, grants: [] } });
      if (path === "/api/dashboard") return Promise.resolve({});
      if (typeof path === "string" && (path === "/api/jobs" || path.startsWith("/api/jobs?")) && (!init || !init.method)) {
        const d = deferred<{ jobs?: typeof JOB[] }>();
        jobLoads.push(d);
        return d.promise;
      }
      if (path === `/api/jobs/${JOB.id}` && init?.method === "PATCH") return patch.promise;
      return Promise.resolve({});
    });
    setupBoard();
    await waitFor(() => expect(jobLoads.length).toBeGreaterThan(0));
    jobLoads[jobLoads.length - 1].resolve({ jobs: [JOB] });
    await screen.findByText("Acme");
    await user.click(screen.getByText("Acme"));
    await user.click(screen.getByRole("button", { name: "Edit job" }));
    const save = screen.getByRole("button", { name: "Save" });
    await user.click(save);
    expect(screen.getByRole("button", { name: "Saving…" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Pause" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Resume" })).toBeDisabled();
    patch.reject(new Error("save failed"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Save" })).toBeEnabled());
    expect(document.getElementById("sideErr")).toHaveTextContent("save failed");
  });

  it("labels resume while POST is in flight and reloads the job", async () => {
    const user = userEvent.setup();
    const resumePost = deferred<unknown>();
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve(CANDIDATE_STATUS);
      if (path === "/api/metrics") return Promise.resolve({ jobs: { total: 1, stopped: 0, by_status: { discovered: 1 } }, agents: { connections: 0, working: 0, grants: [] } });
      if (path === "/api/dashboard") return Promise.resolve({});
      if (typeof path === "string" && (path === "/api/jobs" || path.startsWith("/api/jobs?")) && (!init || !init.method)) {
        const d = deferred<{ jobs?: typeof JOB[] }>();
        jobLoads.push(d);
        return d.promise;
      }
      if (path === `/api/jobs/${JOB.id}/resume` && init?.method === "POST") return resumePost.promise;
      return Promise.resolve({});
    });
    setupBoard();
    await waitFor(() => expect(jobLoads.length).toBeGreaterThan(0));
    jobLoads[jobLoads.length - 1].resolve({ jobs: [JOB] });
    await screen.findByText("Acme");
    await user.click(screen.getByText("Acme"));
    await user.click(screen.getByRole("button", { name: "Edit job" }));
    await user.click(screen.getByRole("button", { name: "Resume" }));
    expect(screen.getByRole("button", { name: "Resuming…" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Pause" })).toBeDisabled();
    resumePost.resolve({});
    await waitFor(() => expect(jobLoads.length).toBeGreaterThan(1));
    jobLoads[jobLoads.length - 1].resolve({ jobs: [JOB] });
    await waitFor(() => expect(screen.getByRole("button", { name: "Resume" })).toBeEnabled());
  });

  it("opens pause instantly and pauses on confirm", async () => {
    const user = userEvent.setup();
    const pausePost = deferred<unknown>();
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve(CANDIDATE_STATUS);
      if (path === "/api/metrics") return Promise.resolve({ jobs: { total: 1, stopped: 0, by_status: { discovered: 1 } }, agents: { connections: 0, working: 0, grants: [] } });
      if (path === "/api/dashboard") return Promise.resolve({});
      if (typeof path === "string" && (path === "/api/jobs" || path.startsWith("/api/jobs?")) && (!init || !init.method)) {
        const d = deferred<{ jobs?: typeof JOB[] }>();
        jobLoads.push(d);
        return d.promise;
      }
      if (path === `/api/jobs/${JOB.id}/pause` && init?.method === "POST") return pausePost.promise;
      return Promise.resolve({});
    });
    setupBoard();
    await waitFor(() => expect(jobLoads.length).toBeGreaterThan(0));
    jobLoads[jobLoads.length - 1].resolve({ jobs: [JOB] });
    await screen.findByText("Acme");
    await user.click(screen.getByText("Acme"));
    await user.click(screen.getByRole("button", { name: "Pause" }));
    expect(document.getElementById("laneReason")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Confirm pause" })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "Confirm pause" }));
    expect(screen.getByRole("button", { name: "Pausing…" })).toBeDisabled();
    pausePost.resolve({});
    await waitFor(() => expect(jobLoads.length).toBeGreaterThan(1));
    jobLoads[jobLoads.length - 1].resolve({ jobs: [JOB] });
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "Pausing…" })).toBeNull();
      expect(screen.getByRole("button", { name: "Resume" })).toBeEnabled();
    });
    expect(fetchApi.mock.calls.some((call) => call[0] === `/api/jobs/${JOB.id}/pause` && call[1]?.method === "POST")).toBe(true);
  });

  it("lists working agents and omits the shared token blob", async () => {
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve(CANDIDATE_STATUS);
      if (path === "/api/metrics") {
        return Promise.resolve({
          jobs: { total: 1, stopped: 0, by_status: { discovered: 1 } },
          agents: {
            connections: 1,
            working: 1,
            grants: [{
              id: "g1",
              name: "finder-one",
              live: true,
              shared: true,
              agents: [{ name: "finder-one", track: "discovery", working: true }],
              session: { track: "discovery", lanes: ["find"], loop: { id: "loop_1", lane: "find", status: "running", note: "searching Indeed", job_ids: ["j1"] } },
            }],
          },
        });
      }
      if (path === "/api/dashboard") {
        return Promise.resolve({
          connections: 1,
          working: 1,
          grants: [{
            id: "g1",
            name: "finder-one",
            live: true,
            shared: true,
            agents: [{ name: "finder-one", track: "discovery", working: true }],
            session: { track: "discovery", lanes: ["find"], loop: { id: "loop_1", lane: "find", status: "running", note: "searching Indeed", job_ids: ["j1"] } },
          }],
        });
      }
      if (typeof path === "string" && (path === "/api/jobs" || path.startsWith("/api/jobs?")) && (!init || !init.method)) {
        return Promise.resolve({ jobs: [JOB] });
      }
      return Promise.resolve({});
    });
    setupBoard();
    await screen.findByText("finder-one");
    expect(screen.queryByText("Shared token")).toBeNull();
    expect(screen.getByText("Working now")).toBeInTheDocument();
    expect(screen.getByText("find · running")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Acme · Engineer" })).toBeInTheDocument();
  });
});

const FIND_RECIPE = {
  id: "find",
  lane: "find",
  name: "Find",
  goal: "A shortlist with reproducible apply packets. No applications.",
  must: ["Never Easy Apply."],
  caps: { max_shortlist_per_cycle: 12 },
  shipped: true,
  nodes: [
    { id: "f-start", kind: "start", title: "Start", x: 0, y: 0, instruction: "Begin.", override: "", must: [], skill: null, ui: null, conditionKey: "", condition: "", outcome: "", optional: false, disabled: false },
    { id: "f-eval", kind: "ui", title: "evaluate_lane", x: 100, y: 0, instruction: "Call evaluate_lane.", override: "", must: [], skill: null, ui: { tool: "evaluate_lane", args: "find" }, conditionKey: "", condition: "", outcome: "", optional: false, disabled: false },
  ],
  edges: [{ id: "f-start:out:f-eval", from: "f-start", to: "f-eval", port: "out" }],
};

describe("loops page", () => {
  beforeEach(() => {
    fetchApi.mockReset();
    fetchApi.mockImplementation((path) => {
      if (path === "/api/candidate/status") return Promise.resolve({ onboarded: true });
      if (path === "/api/loops/recipes") {
        return Promise.resolve({
          recipes: [
            { id: "find", lane: "find", name: "Find", shipped: true, node_count: 2 },
            { id: "apply", lane: "apply", name: "Apply", shipped: true, node_count: 2 },
            { id: "outreach", lane: "outreach", name: "Outreach", shipped: true, node_count: 2 },
          ],
        });
      }
      if (typeof path === "string" && path.startsWith("/api/loops/recipes/")) {
        const lane = path.slice("/api/loops/recipes/".length);
        const recipe = lane === "apply"
          ? { ...FIND_RECIPE, id: "apply", lane: "apply", name: "Apply", goal: "Submit from the packet." }
          : lane === "outreach"
            ? { ...FIND_RECIPE, id: "outreach", lane: "outreach", name: "Outreach", goal: "A conversation." }
            : FIND_RECIPE;
        return Promise.resolve({ recipe });
      }
      if (typeof path === "string" && path.startsWith("/api/registry/skills")) {
        return Promise.resolve({ skills: [{ id: "s1", slug: "job-discovery", name: "job-discovery", tags: ["source"] }], total: 1 });
      }
      return Promise.resolve({});
    });
  });

  it("opens the loop editor as a Hub page", async () => {
    const user = userEvent.setup();
    render(
      <MemoryRouter>
        <Loops me={{ actor: "ada", role: "admin" }} />
      </MemoryRouter>,
    );
    expect(screen.getByTestId("loop-editor")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Knowledge base" })).toHaveAttribute("href", "/admin/skills");
    expect(screen.getByRole("link", { name: "Loops" })).toHaveAttribute("href", "/admin/loops");
    expect(screen.getByRole("button", { name: "Find" })).toBeInTheDocument();
    await screen.findByTestId("loop-graph");
    expect(screen.getAllByRole("button", { name: /evaluate_lane/i }).length).toBeGreaterThan(0);
    expect(screen.queryByRole("heading", { name: /^Steps/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Add step" })).toBeNull();
    expect(screen.getByRole("button", { name: "Download graph JSON" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save fork" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: "Copy recipe" })).toBeNull();

    await user.click(screen.getByRole("button", { name: "Expand" }));
    expect(screen.getByRole("dialog", { name: "Edit Find" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Add step" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Recipe" }));
    expect(screen.getByRole("button", { name: "Copy recipe" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Reset to shipped" }));
    expect(screen.getByRole("dialog", { name: "Reset to shipped?" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog", { name: "Reset to shipped?" })).toBeNull();
    await user.click(screen.getByRole("button", { name: "Leave" }));
    expect(screen.queryByRole("dialog", { name: "Edit Find" })).toBeNull();
  });

  it("zooms the canvas when two pointers pinch apart", async () => {
    render(
      <MemoryRouter>
        <Loops me={{ actor: "ada", role: "admin" }} />
      </MemoryRouter>,
    );
    const stage = await screen.findByTestId("loop-graph");
    const point = (type: string, pointerId: number, clientX: number) => {
      const event = new MouseEvent(type, { bubbles: true, cancelable: true, clientX, clientY: 40, button: 0 });
      Object.defineProperty(event, "pointerId", { configurable: true, value: pointerId });
      stage.dispatchEvent(event);
    };
    act(() => {
      point("pointerdown", 1, 10);
      point("pointerdown", 2, 110);
      point("pointermove", 2, 210);
    });
    expect(within(stage).getByText("200%")).toBeInTheDocument();
  });

  it("saves only the selected lane", async () => {
    const user = userEvent.setup();
    render(
      <MemoryRouter>
        <Loops me={{ actor: "ada", role: "admin" }} />
      </MemoryRouter>,
    );
    await screen.findByTestId("loop-graph");
    await user.click(screen.getByRole("button", { name: "Expand" }));
    await user.click(screen.getByRole("button", { name: "Apply" }));
    const goal = screen.getByDisplayValue("Submit from the packet.");
    await user.clear(goal);
    await user.type(goal, "Submit two jobs.");
    expect(screen.getByRole("button", { name: "Save fork" })).toBeEnabled();
    expect(screen.getAllByText("unsaved").length).toBeGreaterThan(0);

    await user.click(screen.getByRole("button", { name: "Find" }));
    expect(screen.getByRole("button", { name: "Save fork" })).toBeDisabled();
    expect(screen.queryByRole("dialog", { name: "Save this fork?" })).toBeNull();

    await user.click(screen.getByRole("button", { name: "Apply" }));
    expect(screen.getByDisplayValue("Submit two jobs.")).toBeInTheDocument();
    expect(screen.getAllByText("unsaved").length).toBeGreaterThan(0);
    expect(screen.getByRole("button", { name: "Save fork" })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "Save fork" }));
    expect(screen.getByRole("dialog", { name: "Save this fork?" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog", { name: "Save this fork?" })).toBeNull();
    expect(screen.getAllByText("unsaved").length).toBeGreaterThan(0);
  });

  it("keeps loop saves off for a non-admin", async () => {
    const user = userEvent.setup();
    render(
      <MemoryRouter>
        <Loops me={{ actor: "ada", role: "discovery" }} />
      </MemoryRouter>,
    );
    await screen.findByTestId("loop-graph");
    expect(screen.getByRole("button", { name: "Save fork" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Reset to shipped" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Import graph JSON" })).toBeDisabled();
    expect(screen.getByText(/Only an admin of this account can save a loop/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Expand" }));
    const goal = screen.getByDisplayValue(/shortlist/i);
    await user.clear(goal);
    await user.type(goal, "Changed by a finder.");
    expect(screen.getByRole("button", { name: "Save fork" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Reset to shipped" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Import graph JSON" })).toBeDisabled();
  });
});
