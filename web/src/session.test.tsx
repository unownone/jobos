import { StrictMode } from "react";
import { Provider } from "react-redux";
import { MemoryRouter } from "react-router-dom";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { api, clearApiCache, onAuthTransition } from "./api";
import { makeStore, workspaceApi } from "./store";
import App from "./App";
import { deferred } from "./test-deferred";

afterEach(() => {
  vi.unstubAllGlobals();
  clearApiCache();
});

it("keeps a single account identity and workspace across navigation and background refresh", async () => {
  const store = makeStore();
  const pending = deferred<Response>();
  const fetcher = vi.fn(async (path: string) => {
    if (path === "/api/auth/me") return Response.json({
      actor: "handle", user: { id: "a", display_name: "Ada" }, csrf: "do-not-store",
    });
    if (path === "/api/candidate") return Response.json({ yaml: "name: Candidate Name" });
    if (path === "/api/focus") return Response.json({ jobs: [], first: 10, next: 5 });
    return Response.json({});
  });
  vi.stubGlobal("fetch", fetcher);
  const user = userEvent.setup();
  const view = render(<StrictMode><Provider store={store}>
    <MemoryRouter initialEntries={["/home"]}><App /></MemoryRouter>
  </Provider></StrictMode>);
  await screen.findByRole("heading", { name: "Today’s focus" });
  expect(screen.getByRole("button", { name: "Ada" })).toBeVisible();
  await user.click(screen.getByRole("link", { name: "Humans" }));
  await screen.findByRole("heading", { name: "Opportunity board" });
  expect(screen.getByRole("button", { name: "Ada" })).toBeVisible();
  const calls = fetcher.mock.calls.map(([path]) => path);
  expect(calls.filter(path => path === "/api/auth/me")).toHaveLength(1);
  expect(calls.filter(path => path === "/api/focus")).toHaveLength(1);
  expect(calls).not.toContain("/api/candidate");
  expect(JSON.stringify(store.getState())).not.toContain("do-not-store");

  fetcher.mockReturnValueOnce(pending.promise);
  act(() => { store.dispatch(workspaceApi.endpoints.session.initiate(undefined,
    { forceRefetch: true, subscribe: false })); });
  expect(screen.getByRole("button", { name: "Ada" })).toBeVisible();
  pending.resolve(Response.json({}, { status: 401 }));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Ada" })).toBeNull());
  view.unmount();
  store.dispatch(workspaceApi.util.resetApiState());
});

it("drops cached session and jobs on logout and rejects late results from the previous account", async () => {
  const store = makeStore();
  const stop = onAuthTransition(() => store.dispatch(workspaceApi.util.resetApiState()));
  const delayed = deferred<Response>();
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json({ actor: "old" }))
    .mockResolvedValueOnce(Response.json({ jobs: [{ id: "private" }] }))
    .mockReturnValueOnce(delayed.promise)
    .mockResolvedValueOnce(Response.json({}))
    .mockResolvedValueOnce(Response.json({ actor: "new" })));
  try {
    const { session, opportunities } = workspaceApi.endpoints;
    await store.dispatch(session.initiate());
    await store.dispatch(opportunities.initiate("old"));
    const stale = store.dispatch(session.initiate(undefined, { forceRefetch: true }));
    await api("/api/auth/logout", { method: "POST" });
    delayed.resolve(Response.json({ actor: "old" }));
    await stale;
    expect(session.select()(store.getState()).data).toBeUndefined();
    expect(opportunities.select("old")(store.getState()).data).toBeUndefined();
    expect(await store.dispatch(session.initiate()).unwrap()).toMatchObject({ actor: "new" });
  } finally {
    stop();
    store.dispatch(workspaceApi.util.resetApiState());
  }
});

it("reads the saved opportunities after an older poll finishes", async () => {
  const store = makeStore();
  const poll = deferred<Response>();
  const fetcher = vi.fn()
    .mockResolvedValueOnce(Response.json({ jobs: [], first: 10 }))
    .mockReturnValueOnce(poll.promise)
    .mockResolvedValueOnce(Response.json({ jobs: [], first: 20 }));
  vi.stubGlobal("fetch", fetcher);
  const query = workspaceApi.endpoints.opportunities;
  const subscription = store.dispatch(query.initiate("ada"));
  try {
    await subscription;
    const pending = subscription.refetch();
    store.dispatch(workspaceApi.util.invalidateTags([{ type: "Opportunities", id: "ada" }]));
    expect(fetcher).toHaveBeenCalledTimes(2);
    poll.resolve(Response.json({ jobs: [], first: 10 }));
    await pending;
    await waitFor(() => expect(query.select("ada")(store.getState()).data?.first).toBe(20));
    expect(fetcher).toHaveBeenCalledTimes(3);
  } finally {
    subscription.unsubscribe();
    store.dispatch(workspaceApi.util.resetApiState());
  }
});
