import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { Onboarding } from "./hub";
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

const CANDIDATE_YAML = `name: Ada Lovelace
email: ada@example.com
titles: Engineer
locations: Remote
revision: 1`;

if (!File.prototype.arrayBuffer) {
  Object.defineProperty(File.prototype, "arrayBuffer", {
    value() {
      return Promise.resolve(new TextEncoder().encode("pdf-bytes").buffer);
    },
    configurable: true,
  });
}

describe("onboarding pending", () => {
  beforeEach(() => {
    fetchApi.mockReset();
  });

  it("scaffolds the profile region while candidate yaml loads", () => {
    const gate = deferred<{ yaml?: string }>();
    fetchApi.mockReturnValue(gate.promise);
    render(
      <MemoryRouter>
        <Onboarding me={{ actor: "ada", role: "admin" }} />
      </MemoryRouter>,
    );
    const status = screen.getByRole("status");
    expect(status.querySelector(".sr-only")).toHaveTextContent("Loading profile…");
    expect(screen.queryByLabelText(/full name/i)).toBeNull();
    const region = document.querySelector('[data-pending-region="profile"]');
    expect(region).toHaveAttribute("aria-busy", "true");
  });

  it("validates save before starting a pending task", async () => {
    const user = userEvent.setup();
    const gate = deferred<{ yaml?: string }>();
    fetchApi.mockReturnValue(gate.promise);
    render(
      <MemoryRouter>
        <Onboarding me={{ actor: "ada", role: "admin" }} />
      </MemoryRouter>,
    );
    gate.resolve({
      yaml: `name: Ada Lovelace
email: ada@example.com`,
    });
    await screen.findByLabelText(/full name/i);
    const save = screen.getByRole("button", { name: "Save profile" });
    await user.click(save);
    expect(save).toHaveAccessibleName("Save profile");
    expect(save).toBeEnabled();
    expect(screen.getByText("Name, email, a title, and a target location are required")).toBeInTheDocument();
    expect(fetchApi.mock.calls.some((call) => call[0] === "/api/candidate" && call[1]?.method === "PUT")).toBe(false);
  });

  it("labels save while PUT is in flight and recovers on failure", async () => {
    const user = userEvent.setup();
    const load = deferred<{ yaml?: string }>();
    const put = deferred<unknown>();
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate" && !init?.method) return load.promise;
      if (path === "/api/candidate" && init?.method === "PUT") return put.promise;
      return Promise.resolve({});
    });
    render(
      <MemoryRouter>
        <Onboarding me={{ actor: "ada", role: "admin" }} />
      </MemoryRouter>,
    );
    load.resolve({ yaml: CANDIDATE_YAML });
    await user.click(await screen.findByRole("button", { name: "Update Email" }));
    await user.click(screen.getByRole("button", { name: "Save profile" }));
    expect(screen.getByRole("button", { name: "Saving…" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Update Full name" })).toBeDisabled();
    expect(screen.getByLabelText(/email/i)).toBeDisabled();
    put.reject(new Error("save failed"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Save profile" })).toBeEnabled());
    expect(screen.getByText("save failed")).toBeInTheDocument();
  });

  it("shows a saved PDF and refreshes the card after replacement", async () => {
    const user = userEvent.setup();
    let filename = "first.pdf";
    fetchApi.mockImplementation(async (path, init) => {
      if (path === "/api/candidate") return { yaml: CANDIDATE_YAML };
      if (init?.method === "PUT") filename = decodeURIComponent(new Headers(init.headers).get("X-Resume-Filename")!);
      return { present: true, filename, bytes: 4096, prosume_url: "https://review.example/review" };
    });
    render(<MemoryRouter><Onboarding me={{ actor: "ada", role: "admin" }} /></MemoryRouter>);
    expect(await screen.findByText("first.pdf")).toBeInTheDocument();
    expect(screen.getByText("View PDF")).toHaveAttribute("href", "/api/candidate/resume?inline=1");
    expect(screen.getByText("Download")).toHaveAttribute("download");
    expect(screen.getByText(/Scan in Pro-sume/)).toBeEnabled();
    await user.upload(document.querySelector<HTMLInputElement>("#resume")!, new File(["pdf"], "next résumé.pdf", { type: "application/pdf" }));
    expect(await screen.findByText("next résumé.pdf")).toBeInTheDocument();
  });

  it("validates upload, then uploads resume while pending", async () => {
    const user = userEvent.setup();
    const load = deferred<{ yaml?: string }>();
    const resumePut = deferred<unknown>();
    fetchApi.mockImplementation((path, init) => {
      if (path === "/api/candidate" && !init?.method) return load.promise;
      if (path === "/api/candidate" && init?.method === "PUT") {
        return Promise.resolve({});
      }
      if (path === "/api/candidate/resume" && init?.method === "PUT") return resumePut.promise;
      return Promise.resolve({});
    });
    render(
      <MemoryRouter initialEntries={["/"]}>
        <Routes>
          <Route path="/" element={<Onboarding me={{ actor: "ada", role: "admin" }} />} />
          <Route path="/home" element={<p>board page</p>} />
        </Routes>
      </MemoryRouter>,
    );
    load.resolve({ yaml: CANDIDATE_YAML });
    await screen.findByRole("heading", { name: "Ada Lovelace" });
    await screen.findByRole("button", { name: "Upload resume" });
    const upload = screen.getByRole("button", { name: "Upload resume" });
    await user.click(upload);
    expect(upload).toHaveAccessibleName("Upload resume");
    expect(screen.getByText("Choose a resume PDF")).toBeInTheDocument();
    const file = new File(["pdf-bytes"], "resume.pdf", { type: "application/pdf" });
    await user.upload(screen.getByLabelText(/resume pdf/i), file);
    await user.click(upload);
    expect(screen.getByRole("button", { name: "Uploading…" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Skip for now" })).toBeDisabled();
    resumePut.resolve({});
    await screen.findByText("board page");
    expect(fetchApi.mock.calls.some((call) => call[0] === "/api/candidate/resume")).toBe(true);
  });

  it("lets a saved profile change only two fields at a time", async () => {
    const user = userEvent.setup();
    const load = deferred<{ yaml?: string }>();
    fetchApi.mockImplementation((path) => {
      if (path === "/api/candidate") return load.promise;
      return Promise.resolve({});
    });
    render(
      <MemoryRouter>
        <Onboarding me={{ actor: "ada", role: "admin" }} />
      </MemoryRouter>,
    );
    load.resolve({ yaml: CANDIDATE_YAML });
    await user.click(await screen.findByRole("button", { name: "Update Full name" }));
    await user.click(screen.getByRole("button", { name: "Update Email" }));
    await user.click(screen.getByRole("button", { name: "Update Phone" }));
    expect(screen.getByText(/one or two fields at a time/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/full name/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/email/i)).toBeInTheDocument();
    expect(screen.queryByLabelText(/^phone$/i)).toBeNull();
  });

  it("shows a nested Hub profile as the saved sheet", async () => {
    fetchApi.mockResolvedValue({
      yaml: [
        "identity:",
        "  full_name: Grace Hopper",
        "  email: grace@navy.test",
        "target:",
        "  titles:",
        "    - Compiler Engineer",
        "  locations:",
        "    - Remote",
      ].join("\n"),
    });
    render(
      <MemoryRouter>
        <Onboarding me={{ actor: "ada", role: "admin" }} />
      </MemoryRouter>,
    );
    expect(await screen.findByRole("heading", { name: "Grace Hopper" })).toBeInTheDocument();
    expect(screen.getByText(/who agents treat as the candidate/i)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Restart guided flow" })).toBeNull();
  });
});

it("prefills a blank profile from sign-in without saving it", async () => {
  fetchApi.mockReset().mockResolvedValue({present:false});
  render(<MemoryRouter initialEntries={[{pathname:"/onboarding",state:{profileName:"Ada Lovelace"}}]}>
    <Onboarding me={{role:"admin",user:{email:"verified@example.com"}}}/>
  </MemoryRouter>);
  expect(await screen.findByDisplayValue("Ada Lovelace")).toBeVisible();
  expect(screen.getByDisplayValue("verified@example.com")).toBeVisible();
  expect(fetchApi.mock.calls.some(([,options])=> options?.method === "PUT")).toBe(false);
});
