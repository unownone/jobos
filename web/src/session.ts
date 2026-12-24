import { workspaceApi } from "./store";

export type SessionUser = {
  id?: string;
  display_name?: string;
  email?: string;
  track?: string;
  kind?: string;
};

export type SessionMe = {
  boardSignal?: import("./boardSignals").BoardSignal;
  account_id?: string;
  user_id?: string;
  actor?: string;
  role?: string;
  kind?: string;
  user?: SessionUser;
  firebaseUid?: string;
};

export type SessionState =
  | { status: "loading"; me: null }
  | { status: "in"; me: SessionMe }
  | { status: "out"; me: null };

export function useSession(): SessionState {
  const { data, isLoading } = workspaceApi.useSessionQuery(undefined, {
    refetchOnMountOrArgChange: 30,
  });
  if (isLoading) return { status: "loading", me: null };
  return data ? { status: "in", me: data } : { status: "out", me: null };
}
