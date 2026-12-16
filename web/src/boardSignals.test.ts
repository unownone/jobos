import { expect, it, vi } from "vitest";
import { watchBoardSignals } from "./boardSignals";

const { auth, listen, stop } = vi.hoisted(() => ({
  auth: {currentUser: {uid:"one"}, authStateReady: vi.fn(async () => {})},
  listen: vi.fn(),
  stop: vi.fn(),
}));
vi.mock("./google", () => ({boardAuth: () => auth}));
vi.mock("firebase/firestore", () => ({
  getFirestore: () => ({}),
  doc: (_:unknown, collection:string, uid:string) => collection + "/" + uid,
  onSnapshot: listen,
}));

it("only listens to the current Hub identity and ignores stale revisions after reconnect", async () => {
  const config = {projectId:"demo",uid:"one",authDomain:"demo.firebaseapp.com",apiKey:"test"};
  const refresh = vi.fn();
  listen.mockReturnValue(stop);
  const mismatch = watchBoardSignals({...config,uid:"two"},refresh);
  await vi.waitFor(() => expect(auth.authStateReady).toHaveBeenCalled());
  expect(listen).not.toHaveBeenCalled();
  mismatch();
  const dispose = watchBoardSignals(config,refresh);
  await vi.waitFor(() => expect(listen).toHaveBeenCalledTimes(1));
  expect(listen.mock.calls[0][0]).toBe("jobosBoardSignals/one");
  const emit = (revision:number) => listen.mock.calls[0][1]({data:()=>({revision})});
  emit(3); emit(2); emit(3); emit(4);
  dispose();
  emit(5);
  expect(refresh).toHaveBeenCalledTimes(2);
  expect(stop).toHaveBeenCalledTimes(1);
});
