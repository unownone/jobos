import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { Integrations, Users } from "./hub";
import { deferred } from "./test-deferred";

vi.mock("./api", () => ({
  API_ORIGIN: "",
  apiURL: (path: string) => path,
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

describe("connection guide", () => {
  beforeEach(() => {
    fetchApi.mockReset();
    stubClipboard();
  });

  function renderGuide() {
    return render(<MemoryRouter><Integrations me={ME} /></MemoryRouter>);
  }

  it("loads the canonical MCP URL without requesting invites", async () => {
    const status = deferred<{ mcp_url: string; connections: number }>();
    fetchApi.mockReturnValue(status.promise);
    renderGuide();
    expect(screen.getByText("Loading connection settings…")).toBeInTheDocument();
    status.resolve({ mcp_url: "https://hub.example/mcp", connections: 2 });
    await screen.findByText("https://hub.example/mcp");
    expect(screen.getByText(/2 live MCP connections/)).toBeInTheDocument();
    expect(fetchApi.mock.calls.every(([path]) => !path.startsWith("/api/invites"))).toBe(true);
    expect(screen.queryByRole("button", { name: /invite/i })).toBeNull();
  });

  it("copies configuration for the selected client and reports completion", async () => {
    const user = userEvent.setup();
    stubClipboard();
    const clipGate = deferred<void>();
    writeText.mockReturnValue(clipGate.promise);
    fetchApi.mockResolvedValue({ mcp_url: "https://hub.example/mcp" });
    renderGuide();
    await user.click(await screen.findByRole("button", { name: "Codex" }));
    expect(screen.getByRole("button", { name: "Codex" })).toHaveAttribute("aria-pressed", "true");
    await user.click(screen.getByRole("button", { name: "Copy configuration" }));
    expect(writeText).toHaveBeenCalledWith('codex mcp add jobos --url "https://hub.example/mcp"\ncodex mcp login jobos');
    expect(screen.getByRole("button", { name: "Copying…" })).toBeDisabled();
    clipGate.resolve();
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("configuration copied."));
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
