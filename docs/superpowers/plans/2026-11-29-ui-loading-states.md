# UI Loading States Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every core screen shows a scaffold while its first fetch is in flight, and every button that starts a task grays out and flips that pending state off when the task settles, including on failure.

**Architecture:** One `useKeyedPending` counter plus `PendingButton` and `Scaffold` in `web/src/pending.tsx`. Pages call `run(key, task)` around existing `api()` work. First paint of a data region is a shimmer scaffold (`aria-busy`). Later actions keep the current rows, gray the owning button, and set `aria-busy` on that region. Disabled and pending controls share one grayscale treatment in `web/src/styles.css`.

**Tech Stack:** React 18, Vite 5, TypeScript, Vitest 3, Testing Library, jsdom. No new runtime dependencies.

## Global Constraints

- Pending ellipsis character is `…` (U+2026), never three ASCII periods.
- `useKeyedPending().run` increments a per-key counter before the task and decrements it in `finally`, so a thrown error still clears that key, and two overlapping runs of the same key stay pending until both finish.
- A `PendingButton` with `pending` true is `disabled`, has class `is-pending`, has `aria-busy="true"`, and shows `pendingLabel`. Its `disabled` prop also disables it when some other key in the same cluster is pending; in that case the visible label stays the idle label.
- CSS grays every `button:disabled`, `button.is-pending`, and `.button.is-pending` with `opacity: 0.45`, `filter: grayscale(1)`, and `cursor: not-allowed`.
- First fetch of a data region renders `Scaffold` and does not render the empty-state copy. After that region has settled once (success or error), later tasks keep the current content and only flip button pending plus `aria-busy`.
- Synchronous validation returns before `run`, so a rejected form does not flash pending.
- Failures clear pending via `finally` and write `errMessage(err)` into the page's existing error or status line. Do not leave an unhandled rejection.
- Keep existing element ids: `logoutBtn`, `loginBtn`, `signupBtn`, `save`, `uploadResume`, `skipResume`, `refresh`, `saveBtn`, `pauseBtn`, `resumeBtn`, `laneConfirm`, `reload`, `seed`, `add-item`, `save-item`.
- Imports stay at the top of the module. Do not add product behavior, endpoints, or copy beyond the pending labels in this plan.
- `npm test` is `vitest run` from `web/`. `npm run typecheck` must still pass.

---

### Task 1: Pending primitives

**Files:**
- Create: `web/src/pending.tsx`
- Create: `web/src/test-deferred.ts`
- Create: `web/src/test-setup.ts`
- Create: `web/src/pending.test.tsx`
- Modify: `web/package.json`
- Modify: `web/vite.config.ts`
- Modify: `web/src/styles.css` (append only)
- Test: `web/src/pending.test.tsx`

**Interfaces:**
- Consumes: nothing
- Produces:
  - `useKeyedPending(): { pending: (key: string) => boolean; any: boolean; run: <T>(key: string, task: () => Promise<T>) => Promise<T> }`
  - `PendingButton` props: `ButtonHTMLAttributes<HTMLButtonElement>` plus `pending?: boolean` and `pendingLabel?: string`. Default `type` is `"button"`.
  - `Scaffold` props: `{ rows?: number; label?: string }`. Default `rows` 3, default `label` `"Loading"`. Root has `role="status"`, `aria-busy="true"`, class `scaffold`, a `.sr-only` label, and `rows` elements with class `scaffold-line`.
  - `deferred<T>()` from `web/src/test-deferred.ts` returns `{ promise, resolve, reject }`.

- [ ] **Step 1: Add the test runner**

In `web/`, install exactly:

```bash
npm install -D vitest@3.0.9 jsdom@26.0.0 @testing-library/react@16.2.0 @testing-library/jest-dom@6.6.3 @testing-library/user-event@14.6.1
```

In `web/package.json` scripts, add `"test": "vitest run"` beside the existing scripts.

Replace the first line of `web/vite.config.ts` so the config import is:

```ts
import { defineConfig } from "vitest/config";
```

Keep `import react from "@vitejs/plugin-react"` and the proxy. Add this property on the object passed to `defineConfig`:

```ts
test: {
  environment: "jsdom",
  setupFiles: "./src/test-setup.ts",
},
```

Create `web/src/test-setup.ts`:

```ts
import "@testing-library/jest-dom/vitest";

class EventSourceMock {
  url: string;
  init: unknown;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  constructor(url: string, init?: unknown) {
    this.url = url;
    this.init = init;
  }
  close() {}
}

globalThis.EventSource = EventSourceMock as unknown as typeof EventSource;
```

Create `web/src/test-deferred.ts`:

```ts
export function deferred<T = void>() {
  let resolve!: (value: T | PromiseLike<T>) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}
```

- [ ] **Step 2: Write the failing test**

Create `web/src/pending.test.tsx`:

```tsx
import { readFileSync } from "node:fs";
import { act, render, renderHook, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { PendingButton, Scaffold, useKeyedPending } from "./pending";

describe("useKeyedPending", () => {
  it("stays on until every overlapping run of that key finishes", async () => {
    const { result } = renderHook(() => useKeyedPending());
    let releaseFirst!: () => void;
    let releaseSecond!: () => void;
    const first = new Promise<void>((resolve) => {
      releaseFirst = resolve;
    });
    const second = new Promise<void>((resolve) => {
      releaseSecond = resolve;
    });
    let doneFirst!: Promise<unknown>;
    let doneSecond!: Promise<unknown>;
    act(() => {
      doneFirst = result.current.run("save", () => first);
      doneSecond = result.current.run("save", () => second);
    });
    expect(result.current.pending("save")).toBe(true);
    expect(result.current.pending("other")).toBe(false);
    await act(async () => {
      releaseFirst();
      await doneFirst;
    });
    expect(result.current.pending("save")).toBe(true);
    await act(async () => {
      releaseSecond();
      await doneSecond;
    });
    expect(result.current.pending("save")).toBe(false);
    expect(result.current.any).toBe(false);
  });

  it("clears the key when the task throws", async () => {
    const { result } = renderHook(() => useKeyedPending());
    let caught: unknown;
    await act(async () => {
      try {
        await result.current.run("save", async () => {
          throw new Error("nope");
        });
      } catch (err) {
        caught = err;
      }
    });
    expect(caught).toBeInstanceOf(Error);
    expect(result.current.pending("save")).toBe(false);
  });
});

describe("PendingButton", () => {
  it("shows the pending label and blocks clicks while pending", () => {
    const clicks: string[] = [];
    const { rerender } = render(
      <PendingButton type="submit" pending pendingLabel="Saving…" onClick={() => clicks.push("click")}>
        Save
      </PendingButton>,
    );
    const button = screen.getByRole("button", { name: "Saving…" });
    expect(button).toBeDisabled();
    expect(button).toHaveClass("is-pending");
    expect(button).toHaveAttribute("aria-busy", "true");
    expect(button).toHaveAttribute("type", "submit");
    button.click();
    expect(clicks).toEqual([]);
    rerender(
      <PendingButton type="submit" pending={false} pendingLabel="Saving…" onClick={() => clicks.push("click")}>
        Save
      </PendingButton>,
    );
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
  });

  it("keeps the idle label when disabled by a sibling task", () => {
    render(
      <PendingButton pending={false} disabled pendingLabel="Saving…">
        Save
      </PendingButton>,
    );
    const button = screen.getByRole("button", { name: "Save" });
    expect(button).toBeDisabled();
    expect(button).not.toHaveClass("is-pending");
    expect(button).not.toHaveAttribute("aria-busy");
  });
});

describe("Scaffold", () => {
  it("exposes a busy status with one line per row", () => {
    render(<Scaffold rows={4} label="Loading jobs…" />);
    const status = screen.getByRole("status");
    expect(status).toHaveAttribute("aria-busy", "true");
    expect(status).toHaveClass("scaffold");
    expect(screen.getByText("Loading jobs…")).toHaveClass("sr-only");
    expect(status.querySelectorAll(".scaffold-line")).toHaveLength(4);
  });
});

describe("pending stylesheet", () => {
  it("grays disabled and pending controls and respects reduced motion", () => {
    const css = readFileSync(new URL("./styles.css", import.meta.url), "utf8");
    expect(css).toMatch(/button:disabled[\s\S]*opacity:\s*0\.45/);
    expect(css).toMatch(/button\.is-pending/);
    expect(css).toMatch(/\.button\.is-pending/);
    expect(css).toMatch(/grayscale\(1\)/);
    expect(css).toMatch(/@media \(prefers-reduced-motion:\s*reduce\)/);
  });
});
```

- [ ] **Step 3: Run the test to verify it fails**

Run: `npm test -- src/pending.test.tsx` from `web/`.

Expected: FAIL because `./pending` does not exist.

- [ ] **Step 4: Write the implementation**

Create `web/src/pending.tsx`:

```tsx
import { useCallback, useRef, useState, type ButtonHTMLAttributes, type ReactNode } from "react";

export function useKeyedPending() {
  const counts = useRef(new Map<string, number>());
  const [active, setActive] = useState<ReadonlySet<string>>(() => new Set());

  const publish = useCallback(() => {
    const next = new Set<string>();
    for (const [key, count] of counts.current) {
      if (count > 0) next.add(key);
    }
    setActive(next);
  }, []);

  const run = useCallback(<T,>(key: string, task: () => Promise<T>): Promise<T> => {
    counts.current.set(key, (counts.current.get(key) ?? 0) + 1);
    publish();
    return Promise.resolve()
      .then(task)
      .finally(() => {
        const left = (counts.current.get(key) ?? 1) - 1;
        if (left <= 0) counts.current.delete(key);
        else counts.current.set(key, left);
        publish();
      });
  }, [publish]);

  const pending = useCallback((key: string) => active.has(key), [active]);

  return { pending, any: active.size > 0, run };
}

type PendingButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  pending?: boolean;
  pendingLabel?: string;
};

export function PendingButton({
  pending = false,
  pendingLabel,
  disabled,
  children,
  className,
  type = "button",
  ...rest
}: PendingButtonProps) {
  const classes = [className, pending ? "is-pending" : ""].filter(Boolean).join(" ");
  return (
    <button
      {...rest}
      type={type}
      className={classes || undefined}
      disabled={Boolean(disabled) || pending}
      aria-busy={pending ? true : undefined}
    >
      {pending && pendingLabel ? pendingLabel : children}
    </button>
  );
}

export function Scaffold({ rows = 3, label = "Loading" }: { rows?: number; label?: string }) {
  const lines: ReactNode[] = [];
  for (let index = 0; index < rows; index += 1) {
    lines.push(<span key={index} className="scaffold-line" />);
  }
  return (
    <div className="scaffold" role="status" aria-busy="true">
      <span className="sr-only">{label}</span>
      {lines}
    </div>
  );
}
```

Append this section to the end of `web/src/styles.css`:

```css
button:disabled,
button.is-pending,
.button.is-pending {
  opacity: 0.45;
  filter: grayscale(1);
  cursor: not-allowed;
}

.button.is-pending {
  display: inline-flex;
  align-items: center;
  pointer-events: none;
}

.scaffold {
  display: grid;
  gap: 0.55rem;
  padding: 0.35rem 0;
}

.scaffold-line {
  display: block;
  height: 0.85rem;
  border-radius: 2px;
  background: linear-gradient(
    90deg,
    color-mix(in srgb, var(--panel-2) 82%, var(--line)) 0%,
    color-mix(in srgb, var(--accent) 28%, var(--panel)) 50%,
    color-mix(in srgb, var(--panel-2) 82%, var(--line)) 100%
  );
  background-size: 200% 100%;
  animation: scaffold-shimmer 1.15s ease-in-out infinite;
}

.scaffold-line:nth-child(3n) { width: 72%; }
.scaffold-line:nth-child(3n + 1) { width: 100%; }
.scaffold-line:nth-child(3n + 2) { width: 84%; }

@keyframes scaffold-shimmer {
  0% { background-position: 100% 0; }
  100% { background-position: -100% 0; }
}

@media (prefers-reduced-motion: reduce) {
  .scaffold-line { animation: none; }
}
```

The `.sr-only` class already exists. Do not duplicate it.

- [ ] **Step 5: Run the tests**

Run from `web/`: `npm test -- src/pending.test.tsx` then `npm run typecheck`.

Expected: pending tests PASS, typecheck exits 0.

- [ ] **Step 6: Commit**

```bash
git add web/package.json web/package-lock.json web/vite.config.ts web/src/pending.tsx web/src/pending.test.tsx web/src/test-deferred.ts web/src/test-setup.ts web/src/styles.css
git commit -m "feat(web): add pending controls and scaffolds"
```

Do not commit `.superpowers/`.

---

### Task 2: Public session chrome

**Files:**
- Modify: `web/src/public.tsx`
- Create: `web/src/public-pending.test.tsx`
- Test: `web/src/public-pending.test.tsx`

**Interfaces:**
- Consumes: `Scaffold` is not required here. Use a `<span className="button is-pending" aria-busy="true" aria-disabled="true">Checking session…</span>` while `useSession().status === "loading"`.
- Produces: `Landing` and `Start` render that span in the primary nav, and `Landing` also renders it in place of the hero account link, until the session resolves. Resolved sessions keep today's links: signed in goes to `/board` with "Open board"; signed out nav says "Log in"; signed out hero says "Log in or create an account".

- [ ] **Step 1: Write the failing test**

Create `web/src/public-pending.test.tsx`:

```tsx
import type { ReactNode } from "react";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Landing, Start } from "./public";
import { useSession } from "./session";

vi.mock("./session", () => ({
  useSession: vi.fn(),
}));

const session = vi.mocked(useSession);

function show(ui: ReactNode) {
  return render(<MemoryRouter>{ui}</MemoryRouter>);
}

describe("public session chrome", () => {
  beforeEach(() => {
    session.mockReset();
  });

  it("holds the account actions on a pending control while the session loads", () => {
    session.mockReturnValue({ status: "loading", me: null });
    show(<Landing />);
    const pending = screen.getAllByText("Checking session…");
    expect(pending).toHaveLength(2);
    for (const node of pending) {
      expect(node).toHaveClass("is-pending");
      expect(node).toHaveAttribute("aria-busy", "true");
      expect(node).toHaveAttribute("aria-disabled", "true");
    }
    expect(screen.queryByRole("link", { name: "Log in" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Log in or create an account" })).toBeNull();
  });

  it("uses one pending control on the start page", () => {
    session.mockReturnValue({ status: "loading", me: null });
    show(<Start />);
    expect(screen.getAllByText("Checking session…")).toHaveLength(1);
  });

  it("links to the board once the session is in", () => {
    session.mockReturnValue({ status: "in", me: { actor: "ada" } });
    show(<Landing />);
    const links = screen.getAllByRole("link", { name: "Open board" });
    expect(links).toHaveLength(2);
    for (const link of links) expect(link).toHaveAttribute("href", "/board");
  });

  it("links signed-out visitors to login", () => {
    session.mockReturnValue({ status: "out", me: null });
    show(<Landing />);
    expect(screen.getByRole("link", { name: "Log in" })).toHaveAttribute("href", "/login");
    expect(screen.getByRole("link", { name: "Log in or create an account" })).toHaveAttribute("href", "/login");
  });
});
```

- [ ] **Step 2: Run the test to verify it fails**

Run from `web/`: `npm test -- src/public-pending.test.tsx`

Expected: FAIL because the loading landing still renders login links.

- [ ] **Step 3: Implement**

In `web/src/public.tsx`, add a helper next to `PublicChrome` (function declarations stay below the imports; add no inline import):

```tsx
function AccountLink({ href, children }: { href: string; children: ReactNode }) {
  const session = useSession();
  if (session.status === "loading") {
    return (
      <span className="button is-pending" aria-busy="true" aria-disabled="true">
        Checking session…
      </span>
    );
  }
  return (
    <Link className="button" to={href}>
      {children}
    </Link>
  );
}
```

`PublicChrome` currently computes `signedIn`, `accountHref`, and `accountLabel` and renders `<Link className="button" to={accountHref}>{accountLabel}</Link>`. Replace that link with `<AccountLink href={accountHref}>{accountLabel}</AccountLink>`.

In `Landing`, replace the hero account link (the one whose label is `signedIn ? "Open board" : "Log in or create an account"`) with:

```tsx
<AccountLink href={signedIn ? "/board" : "/login"}>
  {signedIn ? "Open board" : "Log in or create an account"}
</AccountLink>
```

Leave the "Get started" link alone. `Landing` still calls `useSession()` for the hero href. That is the existing call. `AccountLink` calls it again. Both read the same hook. Do not invent a session cache.

- [ ] **Step 4: Run the test**

Run from `web/`: `npm test -- src/public-pending.test.tsx`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/public.tsx web/src/public-pending.test.tsx
git commit -m "feat(web): hold public account links while the session loads"
```

---

### Task 3: Gate, logout, login, admin signup

**Files:**
- Modify: `web/src/hub.tsx` (`Gate`, `Logout`, `Login`, `AdminSignup` only)
- Create: `web/src/auth-pending.test.tsx`
- Test: `web/src/auth-pending.test.tsx`

**Interfaces:**
- Consumes: `PendingButton`, `Scaffold`, `useKeyedPending` from `./pending`. Add that import at the top of `hub.tsx`.
- Produces: the behaviors in the tests below.

Pending labels: logout `Signing out…`, login `Logging in…`, signup `Creating account…`.

- [ ] **Step 1: Write the failing test**

Create `web/src/auth-pending.test.tsx`:

```tsx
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

  it("grays log out until the request settles, then returns the idle label", async () => {
    const user = userEvent.setup();
    const gate = deferred<unknown>();
    fetchApi.mockReturnValue(gate.promise);
    session.mockReturnValue({ status: "in", me: { actor: "ada", role: "admin" } });
    render(
      <MemoryRouter>
        <Home me={{ actor: "ada", role: "admin" }} />
      </MemoryRouter>,
    );
    await user.click(screen.getByRole("button", { name: "Log out" }));
    const pending = screen.getByRole("button", { name: "Signing out…" });
    expect(pending).toBeDisabled();
    expect(pending).toHaveClass("is-pending");
    gate.resolve({});
    await waitFor(() => expect(screen.getByRole("button", { name: "Log out" })).toBeEnabled());
  });

  it("grays both auth buttons while login is in flight and clears them on failure", async () => {
    const user = userEvent.setup();
    const gate = deferred<unknown>();
    fetchApi.mockReturnValue(gate.promise);
    render(
      <MemoryRouter>
        <Login />
      </MemoryRouter>,
    );
    await user.type(screen.getByLabelText(/username or email/i), "ada");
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
    fetchApi.mockReturnValue(gate.promise);
    render(
      <MemoryRouter>
        <Routes>
          <Route path="/" element={<Login />} />
          <Route path="/onboarding" element={<p>onboarding</p>} />
        </Routes>
      </MemoryRouter>,
    );
    await user.type(screen.getByLabelText(/username or email/i), "ada");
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
```

`errMessage` returns `Error.message`, so the login failure assertion `"bad credentials"` matches.

- [ ] **Step 2: Run the test to verify it fails**

Run from `web/`: `npm test -- src/auth-pending.test.tsx`

Expected: FAIL because logout stays "Log out" and the gate is a plain paragraph without `role="status"`.

- [ ] **Step 3: Implement**

`Gate` when `session.status === "loading"`:

```tsx
return <Scaffold rows={4} label="Checking session…" />;
```

`Logout`:

```tsx
function Logout() {
  const navigate = useNavigate();
  const busy = useKeyedPending();
  async function out() {
    await busy.run("logout", async () => {
      try {
        await api("/api/auth/logout", { method: "POST" });
      } catch {
        // A missing session still leaves the login page.
      }
      navigate("/login");
    });
  }
  return (
    <PendingButton id="logoutBtn" data-hub-logout pending={busy.pending("logout")} pendingLabel="Signing out…" onClick={out}>
      Log out
    </PendingButton>
  );
}
```

`Login`: create `const busy = useKeyedPending()` in the component. In `submit`, after reading which button submitted, call `await busy.run(signup ? "signup" : "login", async () => { ...existing try/catch... })`. Do not set pending around the `preventDefault` line.

Buttons:

```tsx
<PendingButton id="loginBtn" type="submit" pending={busy.pending("login")} disabled={busy.any} pendingLabel="Logging in…">
  Log in
</PendingButton>
<PendingButton id="signupBtn" type="submit" pending={busy.pending("signup")} disabled={busy.any} pendingLabel="Creating account…">
  Create account
</PendingButton>
```

Both inputs get `disabled={busy.any}`.

`AdminSignup` loading branch (`session.status === "loading" || boot === null`):

```tsx
return <Scaffold rows={4} label="Checking session…" />;
```

Leave the redirects as they are.

- [ ] **Step 4: Run the tests**

Run from `web/`: `npm test -- src/auth-pending.test.tsx src/pending.test.tsx`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/hub.tsx web/src/auth-pending.test.tsx
git commit -m "feat(web): show pending state on session, login, and logout"
```

---

### Task 4: Onboarding

**Files:**
- Modify: `web/src/hub.tsx` (`Onboarding` only)
- Create: `web/src/onboarding-pending.test.tsx`
- Test: `web/src/onboarding-pending.test.tsx`

**Interfaces:**
- Consumes: `PendingButton`, `Scaffold`, `useKeyedPending`.
- Produces: until `/api/candidate` settles, the form shows `<Scaffold rows={5} label="Loading profile…" />` inside `data-pending-region="profile"` with `aria-busy="true"`, and does not render the Full name field. After load, save and upload use the labels below. `Home` has no request; leave it unchanged.

Labels: save `Saving…`, upload `Uploading…`.

Cluster: while `busy.any`, disable stepper buttons, Back, Continue, Save, Upload resume, and Skip for now. Only the button whose key is pending changes its label.

Validation (`Name, email, a title, and a target location are required`, and upload without a file) returns before `run`.

- [ ] **Step 1: Write the failing test**

Create `web/src/onboarding-pending.test.tsx`. Mock `./api` the same way as Task 3. Do not mock `./session`. Render:

```tsx
<MemoryRouter>
  <Onboarding me={{ actor: "ada", role: "admin" }} />
</MemoryRouter>
```

Tests:

1. Deferred `api` means `getByRole("status")` has text `Loading profile…` in `.sr-only`, and `queryByLabelText(/full name/i)` is null. The region `[data-pending-region="profile"]` has `aria-busy="true"`.
2. Resolve `api` with yaml that has a name and email and nothing else (`name: Ada Lovelace` and `email: ada@example.com`). Non-empty yaml loads the existing profile editor, so `Save profile` is on screen and titles and locations are still empty. Click `Save profile`. The button stays named `Save profile` and enabled (validation did not start a task). The error text `Name, email, a title, and a target location are required` is shown. Do not call PUT. A blank `{ yaml: "" }` stays on step 1, which has Continue and no Save. Do not add a Save button to step 1. That would be new product behavior.
3. Resolve candidate yaml:

```text
name: Ada Lovelace
email: ada@example.com
titles: Engineer
locations: Remote
revision: 1
```

`editAll` becomes true, so Save profile is on screen. Fill nothing else. Click Save profile. While the PUT is deferred, the button is `Saving…` and disabled, and `getByRole("button", { name: "Identity" })` is disabled. Reject the PUT with `new Error("save failed")`. The button returns to `Save profile` and is enabled. `save failed` is visible.

4. After a successful PUT (resolve `{}`), the upload button is visible. Click `Upload resume` with no file. It stays `Upload resume` and the error is `Choose a resume PDF`. Then stub `File` via the file input: use `userEvent.upload` on `#resume` with a pdf `File`. Click upload while PUT `/api/candidate/resume` is deferred. Button name is `Uploading…` and disabled. Skip for now is disabled. Resolve the PUT. `waitFor` the button to be gone or the router to still be the form; resolving navigates to `/board` only if a route exists. Wrap the render in `Routes` with `/board` rendering `<p>board page</p>` and the onboarding route at `/`. Assert `board page` appears and the upload promise was the resume call (`fetchApi.mock.calls.some((call) => call[0] === "/api/candidate/resume")`).

`fromYaml` maps `name` to `full_name`. The other keys match the yaml lines above.

- [ ] **Step 2: Run the test to verify it fails**

Run from `web/`: `npm test -- src/onboarding-pending.test.tsx`

Expected: FAIL because the Full name field is present during load.

- [ ] **Step 3: Implement**

Inside `Onboarding`, `const busy = useKeyedPending()`.

The profile `useEffect` stays. Wrap the returned form body so that when `!loaded` the step fields, resume block, and action row are replaced by:

```tsx
<div data-pending-region="profile" aria-busy="true">
  <Scaffold rows={5} label="Loading profile…" />
</div>
```

When `loaded`, that wrapper is `data-pending-region="profile"` and `aria-busy={busy.any ? true : undefined}`.

`save`: keep the validation `return` before any `run`. Then `await busy.run("save", async () => { try { ...existing body... } catch (err) { setError(errMessage(err)); } })`.

`upload`: keep the missing-file `return` before `run`. Then `await busy.run("upload", async () => { try { ... } catch (err) { setError(errMessage(err)); } })`.

Replace `save`, `uploadResume`, Back, Continue, stepper, restart, and skip buttons with `PendingButton`. Save uses `pending={busy.pending("save")}` and `disabled={busy.any}`. Upload uses `pending={busy.pending("upload")}` and `disabled={busy.any}`. The others use `disabled={busy.any}` and keep their labels. Stepper buttons currently contain two spans; `PendingButton` children can be those spans. There are two Save profile buttons (the dirty banner and the action row) that are mutually exclusive. Both get the same pending props and `id="save"`.

- [ ] **Step 4: Run the tests**

Run from `web/`: `npm test -- src/onboarding-pending.test.tsx src/auth-pending.test.tsx`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/hub.tsx web/src/onboarding-pending.test.tsx
git commit -m "feat(web): scaffold onboarding and pending save or upload"
```

---

### Task 5: Board

**Files:**
- Modify: `web/src/hub.tsx` (`Board` only)
- Create: `web/src/board-pending.test.tsx`
- Test: `web/src/board-pending.test.tsx`

**Interfaces:**
- Consumes: `PendingButton`, `Scaffold`, `useKeyedPending`.
- Produces: the board behaviors below. Sort, filter, and pager stay instant. `Pause` still only opens the reason field (`setPausing(true)`); it is not a network task. `Confirm pause` is the network task.

Labels: refresh `Refreshing…`, save `Saving…`, confirm pause `Pausing…`, resume `Resuming…`.

- [ ] **Step 1: Write the failing test**

Mock `./api` and `./session` like Task 3. `Board` calls `useSession` only through `Shell`? It does not. It receives `me`. Do not mock session unless `Shell` calls `useSession`. `Shell` uses `useLocation` only. Do not mock session.

`Board` calls `/api/candidate/status` and `/api/jobs`, and constructs `EventSource` (stubbed in `test-setup.ts`).

Implement `fetchApi.mockImplementation((path: string) => { ... })` so `/api/candidate/status` resolves `{ onboarded: true, resume_present: false, ready_for_agents: false }` and `/api/jobs` returns a deferred on the first call.

Tests:

1. While jobs are deferred, `[data-pending-region="jobs"]` is `aria-busy` and contains the scaffold label `Loading jobs…`. Text `No jobs on the board yet` is absent. The Refresh button is disabled.
2. Resolve jobs as `{ jobs: [] }`. Empty copy `No jobs on the board yet` appears. Click Refresh. A second deferred jobs call is in flight. The button is `Refreshing…` and disabled. Empty copy stays visible (do not swap back to the first-load scaffold). Resolve `{ jobs: [] }`. Button returns to `Refresh` and is enabled.
3. Resolve the first load as one job `{ id: "j1", company: "Acme", title: "Engineer", status: "discovered", url: "", apply_url: "" }`. Click the row (the cell text `Acme`). Click Save while `PATCH /api/jobs/j1` is deferred. Button `Saving…` is disabled. `Pause` and `Resume` are disabled. Reject with `new Error("save failed")`. `save failed` is shown in `#sideErr`. Save is enabled again.
4. With the same job open, click Resume while `POST /api/jobs/j1/resume` is deferred. Button is `Resuming…`. Save and Pause are disabled. Resolve `{ job: { id: "j1" } }` and let the follow-up `load()` jobs call resolve the same job. Resume returns to `Resume`.
5. Click Pause (instant). The reason input `#laneReason` appears and Confirm pause is enabled. Click Confirm pause while `POST /api/jobs/j1/pause` is deferred. Button is `Pausing…`. Resolve `{}` and the reload. Button is enabled or the pause row closes because `setPausing(false)` runs after success. Assert the POST path was called and no unhandled error remains: if the row closes, `queryByRole("button", { name: "Pausing…" })` is null and `getByRole("button", { name: "Resume" })` is enabled.

`load()` after save/pause/resume calls `/api/jobs` again. The mock must return a fresh resolved promise for those, not the already-consumed first deferred. Use a queue of job responses.

- [ ] **Step 2: Run the test to verify it fails**

Run from `web/`: `npm test -- src/board-pending.test.tsx`

Expected: FAIL because the empty copy (or a plain "Loading jobs…" paragraph without the region) shows instead of the scaffold contract.

- [ ] **Step 3: Implement**

`const busy = useKeyedPending()` in `Board`.

`load` stays the fetch. Initial effect and Refresh call it inside `busy.run("jobs", ...)`. Track `const [booted, setBooted] = useState(false)` and set it true in a `finally` around the initial `load()` (including the candidate-required path, which already sets `loaded`). Do not set `booted` false again.

Refresh:

```tsx
<PendingButton id="refresh" className="quiet" pending={busy.pending("jobs") && booted} disabled={!booted || busy.pending("save") || busy.pending("pause") || busy.pending("resume")} pendingLabel="Refreshing…" onClick={() => { void busy.run("jobs", () => load().catch((err) => setError(errMessage(err)))); }}>
  Refresh
</PendingButton>
```

Initial load uses the same `"jobs"` key, so Refresh is disabled via `!booted` and does not say `Refreshing…` yet.

When `!booted && !needsCandidate`, keep the toolbar so Refresh is visible and disabled, and replace the metric strip and the table/empty block with:

```tsx
<div data-pending-region="jobs" aria-busy="true">
  <Scaffold rows={6} label="Loading jobs…" />
</div>
```

When `booted`, put `data-pending-region="jobs"` and `aria-busy={busy.pending("jobs") || busy.pending("save") || busy.pending("pause") || busy.pending("resume") ? true : undefined}` on the existing results wrapper (the empty section or `.board-split`). Keep rendering rows.

`save`, `confirmPause`, and `resume` each `await busy.run("save" | "pause" | "resume", async () => { try { ...existing... } catch (err) { setSide(errMessage(err)); } })`. `confirmPause` and `resume` today have no catch; add that catch. They currently have no `setSide` on success except save. Leave success copy as it is.

Editor buttons:

```tsx
<PendingButton id="saveBtn" type="submit" pending={busy.pending("save")} disabled={busy.pending("pause") || busy.pending("resume")} pendingLabel="Saving…">Save</PendingButton>
<PendingButton id="pauseBtn" className="quiet" disabled={busy.pending("save") || busy.pending("pause") || busy.pending("resume")} onClick={() => setPausing(true)}>Pause</PendingButton>
<PendingButton id="resumeBtn" className="quiet" pending={busy.pending("resume")} disabled={busy.pending("save") || busy.pending("pause")} pendingLabel="Resuming…" onClick={() => { void resume(); }}>Resume</PendingButton>
<PendingButton id="laneConfirm" pending={busy.pending("pause")} disabled={busy.pending("save") || busy.pending("resume")} pendingLabel="Pausing…" onClick={() => { void confirmPause(); }}>Confirm pause</PendingButton>
```

`resume` and `confirmPause` must be functions that perform the `run`, so the onClick does not double-wrap.

- [ ] **Step 4: Run the tests**

Run from `web/`: `npm test -- src/board-pending.test.tsx`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/hub.tsx web/src/board-pending.test.tsx
git commit -m "feat(web): scaffold the board and pending row actions"
```

---

### Task 6: Invites, agents, and join

**Files:**
- Modify: `web/src/hub.tsx` (`Invites`, `Users`, `Join` only)
- Create: `web/src/invites-pending.test.tsx`
- Test: `web/src/invites-pending.test.tsx`

**Interfaces:**
- Consumes: `PendingButton`, `Scaffold`, `useKeyedPending`.
- Produces: the tests below.

Labels: create `Creating…`, copy `Copying…`, revoke `Revoking…`, redeem `Redeeming…`. Copy config on Join uses `Copying…` as well (same word for every copy button).

`Invites` today has no `loaded` flag. Add `booted`, set true in `finally` of the initial `load()`.

- [ ] **Step 1: Write the failing test**

Mock `./api`. Stub clipboard in `beforeEach`:

```ts
Object.assign(navigator, { clipboard: { writeText: vi.fn().mockResolvedValue(undefined) } });
```

`Invites` calls `/api/candidate/status`, `/api/invites`, and `/api/agent/status`.

Tests:

1. While `/api/invites` is deferred, `[data-pending-region="invites"]` shows scaffold label `Loading invites…`. `No invites yet` and `No MCP connections yet` are absent. Create MCP invite is disabled.
2. Resolve invites `{ invites: [] }`, agent status `{ connections: 0, working: 0, grants: [] }`, candidate status `{ onboarded: true }`. Empty copy appears. Click Create MCP invite. Button is `Creating…` and disabled. Resolve POST `{ prompt: "paste me", join_url: "https://hub.example/join/1" }` and the reload. Button returns to `Create MCP invite`.
3. With one invite `{ id: "inv1", redemptions: 0, max_redemptions: 1 }` shown, click Revoke. That button is `Revoking…` and disabled. Create is disabled. Reject DELETE-equivalent POST with `new Error("revoke failed")`. Button text returns to `Revoke` and `revoke failed` is visible. The existing `revoke` has no try/catch; the test requires the error line.
4. After a created invite is on screen, click Copy prompt while `navigator.clipboard.writeText` returns a deferred. Button is `Copying…` and disabled. Resolve. Button is `Copy prompt` and note `Prompt copied.` is visible.
5. `Users`: while `/api/agents` is deferred, `[data-pending-region="agents"]` scaffolds with label `Loading agents…` and the table has no rows. Resolve `{ users: [{ id: "a1", display_name: "Ada", track: "discovery", kind: "owner" }] }`. Text `Ada` appears and the scaffold is gone.
6. `Join`: `window.history.pushState({}, "", "/join/inv1?s=secret")` then render a route `/join/:id`. Click Redeem invite. Button is `Redeeming…` and disabled. The name input is disabled. Resolve `{ api_key: "jh_test", mcp_clients: [{ id: "cursor", label: "Cursor", config: "{}" }], mcp_url: "https://hub.example/mcp" }`. Button is `Redeem invite` and enabled. Click `Copy Cursor`. While clipboard is deferred the button is `Copying…`.

Join reads `window.location.search`, not the router search. The pushState is required.

A redeem click with an empty secret (no `?s=`) does not pending: set the URL to `/join/inv1` and assert the button stays `Redeem invite` and the missing-secret error appears. Restore the URL afterward.

- [ ] **Step 2: Run the test to verify it fails**

Run from `web/`: `npm test -- src/invites-pending.test.tsx`

Expected: FAIL on the missing scaffold.

- [ ] **Step 3: Implement**

`Invites`: `booted` plus `busy`. Initial effect:

```tsx
busy.run("load", () => load())
  .catch((err) => { ...existing candidate / error handling... })
  .finally(() => setBooted(true));
```

`run` already returns a promise that rejects, and its `finally` clears the key before the caller's `finally`. That order is fine.

When `!booted && !needsCandidate`, render the scaffold region instead of the form and tables. When `booted`, keep the form. Create button:

`useKeyedPending` has no key-prefix query. Do not extend it. Track the in-flight revoke id locally so Create and the other rows can gray out together:

```tsx
<PendingButton type="submit" pending={busy.pending("create")} disabled={!booted || revoking !== null || busy.pending("copy")} pendingLabel="Creating…">
  Create MCP invite
</PendingButton>
```

`create` wraps its existing try/catch in `busy.run("create", ...)`.

Each revoke button uses the local id, not a shared `"revoke"` key:

```tsx
<PendingButton className="quiet" pending={revoking === inv.id} disabled={busy.pending("create") || (revoking !== null && revoking !== inv.id)} pendingLabel="Revoking…" onClick={() => { void revoke(inv.id); }}>
  Revoke
</PendingButton>
```

`const [revoking, setRevoking] = useState<string | null>(null)`. The `run` key is `revoke:${id}` so the counter still clears on throw, and `setRevoking(null)` lives in `finally`. Structure:

```tsx
async function revoke(id: string) {
  setRevoking(id);
  try {
    await busy.run(`revoke:${id}`, async () => {
      try {
        await api(`/api/invites/${id}/revoke`, { method: "POST", body: "{}" });
        await load();
      } catch (err) {
        setError(errMessage(err));
      }
    });
  } finally {
    setRevoking(null);
  }
}
```

Copy prompt:

```tsx
<PendingButton pending={busy.pending("copy")} disabled={busy.pending("create")} pendingLabel="Copying…" onClick={() => { void copyPrompt(); }}>
  Copy prompt
</PendingButton>
```

`copyPrompt` body moves inside `busy.run("copy", ...)`.

`Users`: `loaded` state, false until the effect's `finally`. Region `data-pending-region="agents"`. While `!loaded`, `Scaffold` label `Loading agents…` and do not render the empty table body as if it were the answer. After load, render the table (zero rows is fine; this page has no empty copy today).

`Join`: `busy`. `submit` returns before `run` when `!secret`. Otherwise `run("redeem", ...)` around the existing try/catch. Button:

```tsx
<PendingButton type="submit" pending={busy.pending("redeem")} disabled={!secret} pendingLabel="Redeeming…">
  Redeem invite
</PendingButton>
```

Inputs `disabled={busy.pending("redeem")}`. Each copy button `pending={busy.pending(`copy:${item.id}`)}` `pendingLabel="Copying…"`. `copyConfig` runs that key. Leave Redeem enabled during copy. The invite is already redeemed.

- [ ] **Step 4: Run the tests**

Run from `web/`: `npm test -- src/invites-pending.test.tsx`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/hub.tsx web/src/invites-pending.test.tsx
git commit -m "feat(web): pending invites, agents, and join"
```

---

### Task 7: Skills registry

**Files:**
- Modify: `web/src/hub.tsx` (`Skills` only)
- Create: `web/src/skills-pending.test.tsx`
- Test: `web/src/skills-pending.test.tsx`

**Interfaces:**
- Consumes: `PendingButton`, `Scaffold`, `useKeyedPending`.
- Produces: first paint scaffolds skill and MCP lists. Later reloads keep the lists, gray the buttons, and set `aria-busy` on `[data-pending-region="skills"]` and `[data-pending-region="mcps"]`. Opening a row scaffolds `[data-pending-region="skill-detail"]` until that request settles, then shows the detail again.

Labels: Apply `Applying…` only after boot, while a user-triggered skills or mcps reload is in flight. Seed `Seeding…`. MCP Search `Searching…`. Save skill `Saving…`.

- [ ] **Step 1: Write the failing test**

Mock `./api`. Candidate status resolves `{ onboarded: true }`. Skills and mcps list calls start deferred.

Tests:

1. Before either list resolves, both regions show scaffolds labeled `Loading skills…` and `Loading MCPs…`. Apply and Seed are disabled. Apply's accessible name is `Apply`, not `Applying…`. Text `No skills match` is absent.
2. Resolve skills `{ skills: [{ id: "s1", slug: "find", name: "find", status: "approved", tags: [] }], total: 1 }` and mcps `{ mcps: [{ id: "m1", slug: "exa", name: "exa" }], total: 1 }`. Names `find` and `exa` are visible. Click Apply. Lists stay visible (`find` still on screen). Apply becomes `Applying…` and disabled. Seed is disabled. Regions are `aria-busy`. Resolve the reloads. Apply is `Apply` and enabled.
3. Click the `find` row while `GET /api/registry/skills/s1` is deferred. The detail region shows scaffold label `Loading skill…`. The row button is disabled. Resolve `{ skill: { id: "s1", slug: "find", name: "find", body: "hello", status: "approved", tags: [] }, uses: [] }`. Body text `hello` is visible and the scaffold label is gone.
4. Click Edit, then Save skill, while PATCH is deferred. Button is `Saving…` and disabled. Reject with `new Error("skill failed")`. Button is `Save skill` and enabled. `skill failed` is visible.
5. Click Seed while POST `/api/registry/seed` is deferred. Button is `Seeding…`. Apply is disabled. Reject with `new Error("seed failed")`. Seed is enabled. `seed failed` is visible.

Page-size changes and pager clicks already call `loadSkills` / `loadMcps`. Those go through the same `"skills"` and `"mcps"` keys, so Prev/Next/Search disable while that key is pending. Add one assertion on test 2: during Apply, the skills `Next` button is disabled.

- [ ] **Step 2: Run the test to verify it fails**

Run from `web/`: `npm test -- src/skills-pending.test.tsx`

Expected: FAIL because lists render the empty copy immediately.

- [ ] **Step 3: Implement**

`const busy = useKeyedPending()` and `const [booted, setBooted] = useState(false)` and `const [opening, setOpening] = useState<string | null>(null)`.

`loadSkills` body runs inside `busy.run("skills", ...)`. `loadMcps` inside `busy.run("mcps", ...)`. `loadAll` stays `Promise.all` of those two, so each key flips itself. The initial effect's `.finally` sets `booted` true.

When `!booted`, the `<ul id="skills">` and `<ul id="mcps">` are replaced by scaffolds. Empty copy (`No skills match`, `No MCPs match`) renders only when `booted &&` the list is empty.

When `booted`, the list panes have `data-pending-region` and `aria-busy` true while their key is pending. Do not remove the rows.

Apply:

```tsx
<PendingButton
  id="reload"
  pending={booted && (busy.pending("skills") || busy.pending("mcps")) && !busy.pending("seed")}
  disabled={!booted || busy.pending("seed")}
  pendingLabel="Applying…"
  onClick={() => {
    loadSkills({ page: 0 }).catch((err) => setError(errMessage(err)));
    loadMcps({ page: 0 }).catch((err) => setError(errMessage(err)));
  }}
>
  Apply
</PendingButton>
```

`pending` must be false during seed even if seed calls `loadAll`, otherwise Apply would say `Applying…` while Seed says `Seeding…`. The expression above does that.

Seed button `pending={busy.pending("seed")}` `disabled={busy.pending("skills") || busy.pending("mcps")}` `pendingLabel="Seeding…"`. `seed()` wraps its try/catch in `run("seed", ...)`. Its inner `loadAll` will also set skills/mcps keys. That disables Apply. Good.

Search button `pending={booted && busy.pending("mcps")}` `pendingLabel="Searching…"`. Pager buttons add `disabled={busy.pending("skills")}` or `mcps` on top of their page-bound checks.

`openSkill`:

```tsx
async function openSkill(id: string) {
  setOpening(id);
  try {
    await busy.run("open-skill", async () => {
      try {
        // existing body, including setEditing(false) and the GET
      } catch (err) {
        setError(errMessage(err));
      }
    });
  } finally {
    setOpening(null);
  }
}
```

Same pattern for `openMcp` with key `"open-mcp"`. The onClick that currently has `.catch` should call the function and not add a second catch.

Row button `disabled={opening !== null}` and `pending={opening === skill.id}` with `pendingLabel` omitted so the row text stays, but the button is `is-pending` only when `pending` is true. `PendingButton` with `pending` and no `pendingLabel` keeps `children`. Use that.

Detail pane: when `busy.pending("open-skill") || busy.pending("open-mcp")`, render `<div data-pending-region="skill-detail" aria-busy="true"><Scaffold rows={5} label="Loading skill…" /></div>` instead of the stale detail or the "Select a skill" line. When idle, render the existing detail.

`saveSkill` runs under `"save-skill"`. Submit button `pending={busy.pending("save-skill")}` `pendingLabel="Saving…"`. Edit/Cancel `disabled={busy.pending("save-skill")}`.

- [ ] **Step 4: Run the tests**

Run from `web/`: `npm test -- src/skills-pending.test.tsx`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/hub.tsx web/src/skills-pending.test.tsx
git commit -m "feat(web): scaffold the skill registry and pending edits"
```

---

### Task 8: Memory graph and data tabs

**Files:**
- Modify: `web/src/hub.tsx` (`Memory` and `Data` only)
- Create: `web/src/memory-data-pending.test.tsx`
- Test: `web/src/memory-data-pending.test.tsx`

**Interfaces:**
- Consumes: `PendingButton`, `Scaffold`, `useKeyedPending`.
- Produces: memory graph and data table loading behavior below.

Labels: add `Adding…`, delete `Deleting…`. Data tabs keep their names (`jobs`, `people`, `candidate`, `skills`, `mcps`, `memory`). They gray out while the active tab's fetch is in flight. There is no separate pending label on tabs.

The memory search input is local. Do not pending it. Disable it only until the first graph load settles.

- [ ] **Step 1: Write the failing test**

Mock `./api`.

Memory tests:

1. While `GET /api/memory/graph` is deferred, `[data-pending-region="memory"]` shows scaffold label `Loading memory…`. The svg `Hunt memory graph` is absent.
2. Resolve `{ nodes: [{ id: "memory:1", type: "memory", label: "Portal quirk", body: "captcha" }], edges: [] }`. The svg appears. Click the node (the svg text `Portal quirk`, or the `<g>`). The drawer shows Add fact. Click Add fact while POST `/api/memory/items` is deferred. Button is `Adding…` and disabled. Title and body inputs are disabled. Reject with `new Error("store failed")`. Button is `Add fact` and enabled. `store failed` is visible. `Stored` is not.
3. With a memory node selected and the graph settled, click Delete (`#save-item`) while DELETE is deferred. Button is `Deleting…` and disabled. Add fact is disabled. Resolve `{}` and the reload `{ nodes: [], edges: [] }`. The drawer closes (`queryByRole("button", { name: "Add fact" })` is null) because `setSelected(null)` runs on success.

Data tests:

1. First paint on the default jobs tab, while `/api/jobs` is deferred, `[data-pending-region="data"]` scaffolds with label `Loading jobs…`. Every tab button (`jobs`, `people`, `candidate`, `skills`, `mcps`, `memory`) is disabled.
2. Resolve `{ jobs: [{ company: "Acme", title: "Engineer" }] }`. Cell text `Acme Engineer` is visible. Tab buttons are enabled. Click `people`. The cell disappears immediately, the region is busy, the scaffold label is `Loading people…`, and tabs are disabled again. Resolve `{ people: [{ name: "Ada", title: "Engineer" }] }`. Text `Ada Engineer` is visible and tabs are enabled.

Data's effect depends on `tab`. Clicking people changes the search param. `MemoryRouter` with `Routes` is enough if `Data` is rendered directly: `useSearchParams` needs a router, which `MemoryRouter` provides. Rendering `<Data me={{ actor: "ada" }} />` inside `MemoryRouter` works.

- [ ] **Step 2: Run the test to verify it fails**

Run from `web/`: `npm test -- src/memory-data-pending.test.tsx`

Expected: FAIL because the svg is rendered before the graph returns.

- [ ] **Step 3: Implement**

`Memory`: `booted` flag, true in the initial `load().finally`. `busy`. While `!booted`, render the scaffold region instead of the svg. Search input `disabled={!booted}`.

`addFact` validates nothing today. Wrap the body in `busy.run("add", ...)` with try/catch `setError`. Do not `setStatus("Stored")` on failure.

```tsx
<PendingButton id="add-item" type="submit" pending={busy.pending("add")} disabled={busy.pending("delete")} pendingLabel="Adding…">
  Add fact
</PendingButton>
<PendingButton id="save-item" className="quiet" pending={busy.pending("delete")} disabled={busy.pending("add")} pendingLabel="Deleting…" onClick={() => { void remove(); }}>
  Delete
</PendingButton>
```

`remove` uses `run("delete", ...)` and try/catch. Drawer inputs `disabled={busy.pending("add") || busy.pending("delete")}`.

`Data`: `const [loading, setLoading] = useState(true)`. At the start of `run`, if `!gone` then `setLoading(true)` and `setRows([])`. In `finally`, if `!gone` then `setLoading(false)`. The `catch` still sets the error.

Tab buttons:

```tsx
<PendingButton key={name} data-tab={name} className={tab === name ? undefined : "quiet"} disabled={loading} onClick={() => pick(name)}>
  {name}
</PendingButton>
```

Region:

```tsx
<div data-pending-region="data" aria-busy={loading ? true : undefined}>
  {loading ? <Scaffold rows={4} label={`Loading ${tab}…`} /> : (
    <table id="table"><tbody>{rows.map(...)}</tbody></table>
  )}
</div>
```

Keep `#stats` and the error paragraph outside the swap so an error from the last attempt remains visible. The scaffold label for tab `jobs` is exactly `Loading jobs…`. For `people` it is `Loading people…`. Build it as `` `Loading ${tab}…` `` so each tab name is the one already in the button list.

- [ ] **Step 4: Run the full web suite and typecheck**

Run from `web/`: `npm test` then `npm run typecheck`.

Expected: all tests PASS, typecheck exits 0.

- [ ] **Step 5: Commit**

```bash
git add web/src/hub.tsx web/src/memory-data-pending.test.tsx
git commit -m "feat(web): scaffold memory and data while their fetches run"
```

---

## Self-review

- Spec coverage: public session, gate, logout, login, signup, admin signup, onboarding load/save/upload, board load/refresh/save/pause/resume, invites create/copy/revoke, agents list, join redeem/copy, skills lists/apply/seed/open/save, memory graph/add/delete, data tabs. Home and instant controls (sort, local graph search, pager page math) are named as non-tasks.
- Placeholder scan: every task has a failing test, an implementation, a command, and a commit. Task 6 uses a local `revoking` id because `useKeyedPending` has no key-prefix query, and it does not extend the hook.
- Type consistency: `run`, `pending`, `any`, `PendingButton`, and `Scaffold` match Task 1. Pending labels match the tests that look them up by accessible name.
