import { configureStore } from "@reduxjs/toolkit";
import { createApi, fakeBaseQuery } from "@reduxjs/toolkit/query/react";
import { api, ApiError } from "./api";
import type { SessionMe } from "./session";
import type { Overview } from "./Focus";

// Reuse the Hub client for cookies, CSRF, ETags and stale-response protection.
export const workspaceApi = createApi({
  reducerPath: "workspace",
  baseQuery: fakeBaseQuery<string>(),
  refetchOnFocus: true,
  tagTypes: ["Opportunities"],
  // If a pre-save poll is still running, refresh again once it settles.
  invalidationBehavior: "delayed",
  endpoints: build => ({
    session: build.query<SessionMe | null, void>({
      async queryFn(_, { signal }) {
        try {
          // Keep CSRF tokens and unrelated server fields out of Redux.
          const { user, actor, role, kind, boardSignal, account_id, user_id, firebaseUid } =
            await api<SessionMe>("/api/auth/me", { signal, cache: "no-store" });
          return { data: { user, actor, role, kind, boardSignal, account_id, user_id, firebaseUid } };
        } catch (error) {
          if (error instanceof ApiError && error.status === 401) return { data: null };
          return { error: "Could not check the session" };
        }
      },
    }),
    // Home and Jobs are different views of the same account's opportunities.
    opportunities: build.query<Overview, string>({
      providesTags: (_, __, owner) => [{ type: "Opportunities", id: owner }],
      async queryFn(_, { signal }) {
        try {
          const data = await api<Overview>("/api/focus", { signal });
          if (!Array.isArray(data.jobs)) return { error: "Could not read opportunities" };
          return { data };
        } catch (error) {
          return { error: error instanceof Error ? error.message : String(error) };
        }
      },
    }),
  }),
});

export function makeStore() {
  return configureStore({
    reducer: { workspace: workspaceApi.reducer },
    middleware: getDefault => getDefault().concat(workspaceApi.middleware),
    devTools: import.meta.env.DEV,
  });
}
