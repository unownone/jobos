import { Provider } from "react-redux";
import { makeStore } from "./store";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";
import { AdminSignup, Gate, Home, Login } from "./hub";
import { useSession } from "./session";
import { identifyUser, resetUser, resetUserIfIdentified } from "./analytics/posthog";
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

vi.mock("./analytics/posthog", () => ({
  captureJobStatusUpdated: vi.fn(),
  identifyUser: vi.fn(),
  resetUser: vi.fn(),
  resetUserIfIdentified: vi.fn(),
}));

const fetchApi = vi.mocked(api);
const session = vi.mocked(useSession);
const identify = vi.mocked(identifyUser);
const reset = vi.mocked(resetUser);
const resetIfIdentified = vi.mocked(resetUserIfIdentified);

describe("auth pending", () => {
  beforeEach(() => {
    fetchApi.mockReset();
    session.mockReset();
    identify.mockReset();
    reset.mockReset();
    resetIfIdentified.mockReset();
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

  it("identifies a signed-in session with the raw Firebase UID", async () => {
    session.mockReturnValue({ status: "in", me: { actor: "ada", firebaseUid: "jobos-509314:firebase-uid" } });
    render(
      <MemoryRouter>
        <Gate>{() => <p>secret board</p>}</Gate>
      </MemoryRouter>,
    );
    expect(screen.getByText("secret board")).toBeVisible();
    await waitFor(() => expect(identify).toHaveBeenCalledWith("jobos-509314:firebase-uid"));
    expect(resetIfIdentified).not.toHaveBeenCalled();
  });

  it("does not reset analytics on a signed-out gate load", async () => {
    session.mockReturnValue({ status: "out", me: null });
    render(
      <MemoryRouter>
        <Routes>
          <Route path="/" element={<Gate>{() => <p>secret board</p>}</Gate>} />
          <Route path="/login" element={<p>login page</p>} />
        </Routes>
      </MemoryRouter>,
    );
    await screen.findByText("login page");
    expect(identify).not.toHaveBeenCalled();
    expect(reset).not.toHaveBeenCalled();
    expect(resetIfIdentified).toHaveBeenCalledTimes(1);
  });

  it("grays sign out until the request settles, then returns the idle label", async () => {
    const user = userEvent.setup();
    const gate = deferred<unknown>();
    fetchApi.mockImplementation((path) => {
      if (path === "/api/auth/logout") return gate.promise;
      if (path === "/api/focus") return Promise.resolve({ jobs: [], first: 10, next: 5 });
      if (path === "/api/candidate") return Promise.resolve({ yaml: "name: Ada Lovelace\n" });
      return Promise.resolve({});
    });
    session.mockReturnValue({ status: "in", me: { actor: "ada", role: "admin" } });
    render(
      <MemoryRouter>
        <Provider store={makeStore()}><Home me={{ actor: "ada", role: "admin", user: { display_name: "Ada Lovelace" } }} /></Provider>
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
    expect(reset).toHaveBeenCalledTimes(1);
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
    expect(document.querySelector('img[src="/jobos.svg"]')?.closest("a")).toBeNull();
    expect(screen.getByRole("link", { name: "Resume AI" })).toHaveAttribute("href", "https://resumes.ikr.one/");
    expect(screen.getByRole("link", { name: "Prosume" })).toHaveAttribute("href", "https://resume.ikr.one/");
    expect(screen.getByRole("link", { name: "Hire a Cat" })).toHaveAttribute("href", "https://hire-a-cat.com/");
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
    <Route path="/home" element={<p>My focus</p>} />
  </Routes></MemoryRouter>);
  const button = await screen.findByRole("button",{name:"Continue with Google"});
  expect(document.querySelector('img[src="/jobos.svg"]')?.closest("a")).toBeNull();
  expect(screen.getByRole("link", { name: "ikr.one" })).toHaveAttribute("href", "https://ikr.one/");
  expect(screen.getByRole("link", { name: "Resume AI" })).toHaveAttribute("href", "https://resumes.ikr.one/");
  expect(screen.getByRole("link", { name: "Prosume" })).toHaveAttribute("href", "https://resume.ikr.one/");
  expect(screen.getByRole("link", { name: "Hire a Cat" })).toHaveAttribute("href", "https://hire-a-cat.com/");
  await waitFor(() => expect(button).toBeEnabled());
  expect(screen.queryByLabelText("Password")).toBeNull();
  expect(screen.getByText("Connect an existing account")).toBeVisible();
  await user.click(button);
  await user.click(await screen.findByText("Link existing account"));
  await user.type(screen.getByLabelText("Username or email"),"ada");
  await user.type(screen.getByLabelText("Password"),"secret");
  await user.click(screen.getByText("Link with Google"));
  await screen.findByText("My focus");
  expect(fetchApi).toHaveBeenCalledWith("/api/auth/firebase", {
    method:"POST",body:JSON.stringify({action:"link",idToken:"verified",username:"ada",password:"secret"}),
  });
});

it("confirms signup without requiring a username and opens onboarding", async () => {
  const user = userEvent.setup();
  const { ApiError } = await import("./api");
  fetchApi.mockReset().mockResolvedValueOnce({enabled:true, signupOpen:true})
    .mockRejectedValueOnce(new ApiError("unknown",409,{})).mockResolvedValueOnce({});
  render(<MemoryRouter><Routes>
    <Route path="/" element={<Login />} />
    <Route path="/onboarding" element={<p>Set up profile</p>} />
  </Routes></MemoryRouter>);
  await user.click(await screen.findByText("Create an account"));
  await user.click(screen.getByRole("button",{name:"Continue with Google"}));
  const confirm = await screen.findByText("Create new account");
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(fetchApi).toHaveBeenCalledTimes(2);
  await user.click(confirm);
  await screen.findByText("Set up profile");
  expect(fetchApi).toHaveBeenLastCalledWith("/api/auth/firebase", {
    method:"POST",body:JSON.stringify({action:"create",idToken:"verified"}),
  });
});

it("keeps account linking available when new signups are closed", async () => {
  const user = userEvent.setup();
  fetchApi.mockReset().mockResolvedValue({enabled:true,signupOpen:false});
  render(<MemoryRouter><Login /></MemoryRouter>);
  await user.click(await screen.findByText("Connect an existing account"));
  expect(screen.queryByText("Create an account")).toBeNull();
  expect(screen.getByLabelText("Username or email")).toBeVisible();
  expect(fetchApi).toHaveBeenCalledTimes(1);
});

it("routes a returning user with an incomplete profile to onboarding", async () => {
  const user = userEvent.setup();
  fetchApi.mockReset().mockResolvedValueOnce({enabled:true}).mockResolvedValueOnce({}).mockResolvedValueOnce({onboarded:false});
  render(<MemoryRouter><Routes>
    <Route path="/" element={<Login />} />
    <Route path="/onboarding" element={<p>Finish profile</p>} />
  </Routes></MemoryRouter>);
  const button = await screen.findByText("Continue with Google");
  await waitFor(() => expect(button).toBeEnabled());
  await user.click(button);
  await screen.findByText("Finish profile");
});

it("describes agent consent and only accepts local destinations", async () => {
  const {signInDestination} = await import("./SignIn");
  for (const path of ["//other.example", "/\\other.example","https://other.example","/..//other.example"]) {
    expect(signInDestination(path)).toBe("/home");
  }
  const target = "/oauth/authorize?client_id=example&state=123";
  expect(signInDestination(target)).toBe(target);
  fetchApi.mockReset().mockResolvedValue({enabled:true});
  render(<MemoryRouter initialEntries={["/login?next="+encodeURIComponent(target)]}><Login /></MemoryRouter>);
  expect(await screen.findByText("Connect to jobOS")).toBeVisible();
});

it("offers new account creation when an unknown user clicks Continue with Google and signup is open", async () => {
  const user = userEvent.setup();
  const { ApiError } = await import("./api");
  fetchApi.mockReset()
    .mockResolvedValueOnce({enabled:true, signupOpen:true})
    .mockRejectedValueOnce(new ApiError("unknown", 409, {}))
    .mockResolvedValueOnce({});
  render(<MemoryRouter><Routes>
    <Route path="/" element={<Login />} />
    <Route path="/onboarding" element={<p>Set up profile</p>} />
  </Routes></MemoryRouter>);
  const button = await screen.findByRole("button", { name: "Continue with Google" });
  await waitFor(() => expect(button).toBeEnabled());
  await user.click(button);
  const confirm = await screen.findByRole("button", { name: "Create new account" });
  expect(screen.queryByLabelText("Password")).toBeNull();
  await user.click(confirm);
  await screen.findByText("Set up profile");
  expect(fetchApi).toHaveBeenLastCalledWith("/api/auth/firebase", {
    method:"POST", body:JSON.stringify({action:"create", idToken:"verified"}),
  });
});

it("explains why account linking is shown when an unknown Google user signs in while signup is closed", async () => {
  const user = userEvent.setup();
  const { ApiError } = await import("./api");
  fetchApi.mockReset()
    .mockResolvedValueOnce({enabled:true, signupOpen:false})
    .mockRejectedValueOnce(new ApiError("unknown", 409, {}));
  render(<MemoryRouter><Login /></MemoryRouter>);
  const button = await screen.findByRole("button", { name: "Continue with Google" });
  await waitFor(() => expect(button).toBeEnabled());
  await user.click(button);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "No jobOS account is linked to this Google account, and new signups are closed. Sign in with your existing jobOS credentials to link it, or switch Google accounts.",
  );
  expect(screen.getByLabelText("Username or email")).toBeVisible();
  expect(screen.getByLabelText("Password")).toBeVisible();
});
