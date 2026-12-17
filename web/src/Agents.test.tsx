import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { AgentSnapshot, Agents } from "./Agents";

vi.mock("./api", () => ({ api: vi.fn() }));
const response = {
  controllers: [
    {
      id: "ctrl-a",
      name: "Night shift",
      live: true,
      working: true,
      track: "find",
      lanes: ["find"],
      capabilities: { browser: true },
      loops: [
        { id: "loop-1", lane: "find", status: "running", job_ids: ["job-7"] },
      ],
      uses: [
        { kind: "skill", name: "job-discovery" },
        { kind: "mcp", name: "Indeed" },
      ],
      workers: [
        {
          id: "worker-1",
          task: "Research role",
          status: "running",
          job_id: "job-7",
          run_id: "run-2",
        },
      ],
      audit: [
        {
          at: "2025-01-01T10:00:00Z",
          action: "started",
          actor: "operator",
          outcome: "ok",
        },
      ],
    },
  ],
};
beforeEach(() => {
  vi.mocked(api).mockReset();
  vi.mocked(api).mockResolvedValue(response);
});
describe("Agents", () => {
  it("groups workers beneath a selected controller and shows its operating detail", async () => {
    render(
      <MemoryRouter>
        <Agents />
      </MemoryRouter>,
    );
    fireEvent.click(await screen.findByRole("button", { name: /Night shift/ }));
    expect(await screen.findByText("Research role")).toBeInTheDocument();
    expect(screen.getByText("job-discovery")).toBeInTheDocument();
    expect(screen.getByText("Indeed")).toBeInTheDocument();
    expect(screen.getByText("Capabilities")).toBeInTheDocument();
    expect(screen.getByText("started")).toBeInTheDocument();
    expect(
      screen.getAllByRole("link", { name: /Job job-7/ })[0],
    ).toHaveAttribute("href", "/board?folder=job-7");
  });
  it("handles empty and null controller fields without inventing workers", async () => {
    vi.mocked(api).mockResolvedValue({
      controllers: [
        {
          id: "quiet",
          workers: null,
          loops: null,
          uses: null,
          audit: null,
          capabilities: null,
        },
      ],
    });
    render(
      <MemoryRouter>
        <Agents />
      </MemoryRouter>,
    );
    fireEvent.click(await screen.findByRole("button", { name: /quiet/ }));
    expect(await screen.findByText("No workers attached.")).toBeInTheDocument();
    expect(screen.queryByText(/Worker 1/)).not.toBeInTheDocument();
  });
  it("renders compact home snapshot counts", async () => {
    render(
      <MemoryRouter>
        <AgentSnapshot />
      </MemoryRouter>,
    );
    await waitFor(() =>
      expect(screen.getAllByText("1", { selector: "strong" })).toHaveLength(2),
    );
    expect(screen.getByText("attached to controllers")).toBeInTheDocument();
  });
});
