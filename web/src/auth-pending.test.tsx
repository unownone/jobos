import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { AdminSignup, Gate, Home, Login } from "./hub";
import { useSession } from "./session";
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

vi.mock("./session", () => ({
  useSession: vi.fn(),
}));

const fetchApi = vi.mocked(api);
const session = vi.mocked(useSession);

describe("auth pending", () => {
  beforeEach(() => {
    fetchApi.mockReset();
    session.mockReset();
  });

  it("scaffolds the gate while the session loads", () => {
    session.mockReturnValue({ status: "loading", me: null });
    render(
      <MemoryRouter>
        <Gate>{() => <p>secret board</p>}</Gate>
      </MemoryRouter>,
    );
    expect(screen.getByRole("status")).toHaveAttribute("aria-busy", "true");
    expect(screen.getByText("Checking session…")).toHaveClass("sr-only");
    expect(screen.queryByText("secret board")).toBeNull();
  });

  it("grays sign out until the request settles, then returns the idle label", async () => {
    const user = userEvent.setup();
    const gate = deferred<unknown>();
    fetchApi.mockImplementation((path) => {
      if (path === "/api/auth/logout") return gate.promise;
      if (path === "/api/candidate") return Promise.resolve({ yaml: "name: Ada Lovelace\n" });
      return Promise.resolve({});
    });
    session.mockReturnValue({ status: "in", me: { actor: "ada", role: "admin" } });
    render(
      <MemoryRouter>
        <Home me={{ actor: "ada", role: "admin" }} />
      </MemoryRouter>,
    );
    await user.click(await screen.findByRole("button", { name: /ada lovelace/i }));
    expect(screen.getByRole("menuitem", { name: "User data" })).toHaveAttribute("href", "/onboarding");
    expect(screen.getByRole("menuitem", { name: "Memories" })).toHaveAttribute("href", "/admin/memory");
    await user.click(screen.getByRole("menuitem", { name: "Sign out" }));
    const pending = screen.getByRole("menuitem", { name: "Signing out…" });
    expect(pending).toBeDisabled();
    expect(pending).toHaveClass("is-pending");
    gate.resolve({});
    await waitFor(() => expect(screen.getByRole("menuitem", { name: "Sign out" })).toBeEnabled());
  });

  it("grays both auth buttons while login is in flight and clears them on failure", async () => {
    const user = userEvent.setup();
    const gate = deferred<unknown>();
    fetchApi.mockResolvedValueOnce({enabled:false}).mockReturnValue(gate.promise);
    render(
      <MemoryRouter>
        <Login />
      </MemoryRouter>,
    );
    await user.type(await screen.findByLabelText(/username or email/i), "ada");
    await user.type(screen.getByLabelText(/^password$/i), "secret");
    await user.click(screen.getByRole("button", { name: "Log in" }));
    expect(screen.getByRole("button", { name: "Logging in…" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Create account" })).toBeDisabled();
    expect(screen.getByLabelText(/username or email/i)).toBeDisabled();
    gate.reject(new Error("bad credentials"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Log in" })).toBeEnabled());
    expect(screen.getByRole("button", { name: "Create account" })).toBeEnabled();
    expect(screen.getByText("bad credentials")).toBeInTheDocument();
  });

  it("labels the signup button while that request is in flight", async () => {
    const user = userEvent.setup();
    const gate = deferred<unknown>();
    fetchApi.mockResolvedValueOnce({enabled:false}).mockReturnValue(gate.promise);
    render(
      <MemoryRouter>
        <Routes>
          <Route path="/" element={<Login />} />
          <Route path="/onboarding" element={<p>onboarding</p>} />
        </Routes>
      </MemoryRouter>,
    );
    await user.type(await screen.findByLabelText(/username or email/i), "ada");
    await user.type(screen.getByLabelText(/^password$/i), "secret");
    await user.click(screen.getByRole("button", { name: "Create account" }));
    expect(screen.getByRole("button", { name: "Creating account…" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Log in" })).toBeDisabled();
    gate.resolve({});
    await screen.findByText("onboarding");
  });

  it("scaffolds admin signup while the session is loading", () => {
    fetchApi.mockReturnValue(deferred<unknown>().promise);
    session.mockReturnValue({ status: "loading", me: null });
    render(
      <MemoryRouter initialEntries={["/admin/signup"]}>
        <AdminSignup />
      </MemoryRouter>,
    );
    expect(screen.getByText("Checking session…")).toHaveClass("sr-only");
    expect(screen.queryByRole("button", { name: "Log in" })).toBeNull();
  });

  it("leaves the scaffold until health resolves, then redirects a bootstrapped hub", async () => {
    const gate = deferred<{ admin_bootstrapped?: boolean }>();
    fetchApi.mockReturnValue(gate.promise);
    session.mockReturnValue({ status: "out", me: null });
    render(
      <MemoryRouter initialEntries={["/admin/signup"]}>
        <Routes>
          <Route path="/admin/signup" element={<AdminSignup />} />
          <Route path="/login" element={<p>login page</p>} />
        </Routes>
      </MemoryRouter>,
    );
    expect(screen.getByText("Checking session…")).toHaveClass("sr-only");
    gate.resolve({ admin_bootstrapped: true });
    await screen.findByText("login page");
  });
});

vi.mock("./google", () => ({
  prepareGoogle: async () => async () => ({idToken: "verified", email: "ada@example.com"}),
}));

it("offers Google first and links an existing account only after explicit consent", async () => {
  const user = userEvent.setup();
  fetchApi.mockReset().mockImplementation(async (path, options) => {
    if (path === "/api/auth/firebase" && !options?.method) return {enabled:true};
    if (path === "/api/auth/firebase" && JSON.parse(String(options?.body)).action === "login") {
      const { ApiError } = await import("./api");
      throw new ApiError("unknown",409,{});
    }
    return {};
  });
  session.mockReturnValue({status:"out",me:null});
  render(<MemoryRouter><Routes>
    <Route path="/" element={<Login />} />
    <Route path="/board" element={<p>My board</p>} />
  </Routes></MemoryRouter>);
  const button = await screen.findByRole("button",{name:"Continue with Google"});
  await waitFor(() => expect(button).toBeEnabled());
  expect(screen.queryByLabelText("Password")).toBeNull();
  expect(screen.getByText(/instead \(Legacy\)/)).toBeVisible();
  await user.click(button);
  await user.click(await screen.findByText("Link existing account"));
  await user.type(screen.getByLabelText("Username or email"),"ada");
  await user.type(screen.getByLabelText("Password"),"secret");
  await user.click(screen.getByText("Link with Google"));
  await screen.findByText("My board");
  expect(fetchApi).toHaveBeenCalledWith("/api/auth/firebase", {
    method:"POST",body:JSON.stringify({action:"link",idToken:"verified",username:"ada",password:"secret"}),
  });
});
