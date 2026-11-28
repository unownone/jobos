import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { Invites, Join, Users } from "./hub";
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

let writeText = vi.fn().mockResolvedValue(undefined);

function stubClipboard() {
  writeText = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    writable: true,
    value: { writeText },
  });
}

describe("invites pending", () => {
  beforeEach(() => {
    fetchApi.mockReset();
    stubClipboard();
  });

  it("scaffolds invites while the first load is deferred", () => {
    const inviteGate = deferred<{ invites?: { id: string }[] }>();
    fetchApi.mockImplementation((path) => {
      if (path === "/api/candidate/status") return Promise.resolve({ onboarded: true });
      if (path === "/api/invites") return inviteGate.promise;
      if (path === "/api/agent/status") return Promise.resolve({ connections: 0, working: 0, grants: [] });
      return Promise.resolve({});
    });
    render(
      <MemoryRouter>
        <Invites me={ME} />
      </MemoryRouter>,
    );
    const region = document.querySelector('[data-pending-region="invites"]');
    expect(region).toHaveAttribute("aria-busy", "true");
    expect(within(region as HTMLElement).getByText("Loading invites…")).toBeInTheDocument();
    expect(screen.queryByText("No invites yet.")).toBeNull();
    expect(screen.queryByText("No MCP connections yet")).toBeNull();
    expect(screen.getByRole("button", { name: "Create MCP invite" })).toBeDisabled();
  });

  it("labels create while the invite POST is in flight", async () => {
    const user = userEvent.setup();
    const createGate = deferred<{ prompt: string; join_url: string }>();
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve({ onboarded: true });
      if (path === "/api/invites" && (!init || !init.method)) return Promise.resolve({ invites: [] });
      if (path === "/api/invites" && init?.method === "POST") return createGate.promise;
      if (path === "/api/agent/status") return Promise.resolve({ connections: 0, working: 0, grants: [] });
      return Promise.resolve({});
    });
    render(
      <MemoryRouter>
        <Invites me={ME} />
      </MemoryRouter>,
    );
    await screen.findByText("No invites yet.");
    await user.click(screen.getByRole("button", { name: "Create MCP invite" }));
    expect(screen.getByRole("button", { name: "Creating…" })).toBeDisabled();
    createGate.resolve({ prompt: "paste me", join_url: "https://hub.example/join/1" });
    await waitFor(() => expect(screen.getByRole("button", { name: "Create MCP invite" })).toBeEnabled());
  });

  it("labels revoke while in flight and surfaces revoke errors", async () => {
    const user = userEvent.setup();
    const revokeGate = deferred<unknown>();
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve({ onboarded: true });
      if (path === "/api/invites" && (!init || !init.method)) {
        return Promise.resolve({ invites: [{ id: "inv1", redemptions: 0, max_redemptions: 1 }] });
      }
      if (path === "/api/invites/inv1/revoke") return revokeGate.promise;
      if (path === "/api/agent/status") return Promise.resolve({ connections: 0, working: 0, grants: [] });
      return Promise.resolve({});
    });
    render(
      <MemoryRouter>
        <Invites me={ME} />
      </MemoryRouter>,
    );
    await screen.findByText("inv1");
    await user.click(screen.getByRole("button", { name: "Revoke" }));
    expect(screen.getByRole("button", { name: "Revoking…" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Create MCP invite" })).toBeDisabled();
    revokeGate.reject(new Error("revoke failed"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Revoke" })).toBeEnabled());
    expect(screen.getByText("revoke failed")).toBeInTheDocument();
  });

  it("labels copy prompt while clipboard is deferred", async () => {
    const user = userEvent.setup();
    const clipGate = deferred<void>();
    stubClipboard();
    writeText.mockImplementation(() => clipGate.promise);
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate/status") return Promise.resolve({ onboarded: true });
      if (path === "/api/invites" && (!init || !init.method)) return Promise.resolve({ invites: [] });
      if (path === "/api/invites" && init?.method === "POST") {
        return Promise.resolve({ prompt: "paste me", join_url: "https://hub.example/join/1" });
      }
      if (path === "/api/agent/status") return Promise.resolve({ connections: 0, working: 0, grants: [] });
      return Promise.resolve({});
    });
    render(
      <MemoryRouter>
        <Invites me={ME} />
      </MemoryRouter>,
    );
    await screen.findByText("No invites yet.");
    await user.click(screen.getByRole("button", { name: "Create MCP invite" }));
    await screen.findByDisplayValue("paste me");
    await user.click(screen.getByRole("button", { name: "Copy prompt" }));
    expect(screen.getByRole("button", { name: "Copying…" })).toBeDisabled();
    clipGate.resolve();
    await waitFor(() => expect(screen.getByRole("button", { name: "Copy prompt" })).toBeEnabled());
    expect(screen.getByText("Prompt copied.")).toBeInTheDocument();
  });
});

describe("users pending", () => {
  beforeEach(() => {
    fetchApi.mockReset();
  });

  it("scaffolds agents while the first load is deferred", async () => {
    const agentsGate = deferred<{ users?: { id: string; display_name: string; track: string; kind: string }[] }>();
    fetchApi.mockImplementation((path) => {
      if (path === "/api/agents") return agentsGate.promise;
      return Promise.resolve({});
    });
    render(
      <MemoryRouter>
        <Users me={ME} />
      </MemoryRouter>,
    );
    const region = document.querySelector('[data-pending-region="agents"]');
    expect(region).toHaveAttribute("aria-busy", "true");
    expect(within(region as HTMLElement).getByText("Loading agents…")).toBeInTheDocument();
    expect(screen.queryByText("Ada")).toBeNull();
    agentsGate.resolve({
      users: [{ id: "a1", display_name: "Ada", track: "discovery", kind: "owner" }],
    });
    await screen.findByText("Ada");
    expect(within(region as HTMLElement).queryByText("Loading agents…")).toBeNull();
  });
});

describe("join pending", () => {
  const prevHref = window.location.href;

  beforeEach(() => {
    fetchApi.mockReset();
    stubClipboard();
    window.history.pushState({}, "", "/join/inv1?s=secret");
  });

  afterEach(() => {
    window.history.pushState({}, "", prevHref);
  });

  function renderJoin() {
    return render(
      <MemoryRouter initialEntries={["/join/inv1"]}>
        <Routes>
          <Route path="/join/:id" element={<Join />} />
        </Routes>
      </MemoryRouter>,
    );
  }

  it("labels redeem while join is in flight and copy while clipboard defers", async () => {
    const user = userEvent.setup();
    const joinGate = deferred<{
      api_key: string;
      mcp_clients: { id: string; label: string; config: string }[];
      mcp_url: string;
    }>();
    const clipGate = deferred<void>();
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/auth/join" && init?.method === "POST") return joinGate.promise;
      return Promise.resolve({});
    });
    renderJoin();
    await user.click(screen.getByRole("button", { name: "Redeem invite" }));
    expect(screen.getByRole("button", { name: "Redeeming…" })).toBeDisabled();
    expect(screen.getByPlaceholderText("bot name")).toBeDisabled();
    joinGate.resolve({
      api_key: "jh_test",
      mcp_clients: [{ id: "cursor", label: "Cursor", config: "{}" }],
      mcp_url: "https://hub.example/mcp",
    });
    await waitFor(() => expect(screen.getByRole("button", { name: "Redeem invite" })).toBeEnabled());
    stubClipboard();
    writeText.mockImplementation(() => clipGate.promise);
    await user.click(screen.getByRole("button", { name: "Copy Cursor" }));
    expect(screen.getByRole("button", { name: "Copying…" })).toBeDisabled();
  });

  it("does not pending redeem when the secret is missing", async () => {
    const user = userEvent.setup();
    window.history.pushState({}, "", "/join/inv1");
    fetchApi.mockResolvedValue({});
    renderJoin();
    await user.click(screen.getByRole("button", { name: "Redeem invite" }));
    expect(screen.getByRole("button", { name: "Redeem invite" })).toHaveAccessibleName("Redeem invite");
    expect(screen.getByText(/missing the secret/i)).toBeInTheDocument();
    expect(fetchApi).not.toHaveBeenCalled();
  });
});