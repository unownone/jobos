export type BoardSignal = {uid: string; projectId: string; authDomain: string; apiKey: string};

export async function closeBoardAuth() {
  await import("./google").then(m => m.endGoogleSession()).catch(() => {});
}

// Firestore is only a hint to re-read the authenticated Hub APIs. The SSE
// stream and reconciliation timer continue even if the SDK is unavailable.
export function watchBoardSignals(signal: BoardSignal | undefined, refresh: () => void) {
  let stopped = false;
  let unsubscribe: (() => void) | undefined;
  async function start(config: BoardSignal) {
    const { boardAuth } = await import("./google");
    if (stopped) return;
    const auth = boardAuth(config);
    await auth.authStateReady();
    if (stopped || auth.currentUser?.uid !== config.uid) return;
    const { getFirestore, doc, onSnapshot } = await import("firebase/firestore");
    if (stopped || auth.currentUser?.uid !== config.uid) return;
    const ref = doc(getFirestore(auth.app), "jobosBoardSignals", config.uid);
    let last = 0;
    unsubscribe = onSnapshot(ref, snapshot => {
      const value = snapshot.data()?.revision;
      if (!stopped && auth.currentUser?.uid === config.uid && Number.isSafeInteger(value) && value > last) {
        last = value;
        refresh();
      }
    }, () => { /* SSE remains active. */ });
  }
  if (signal) void start(signal).catch(() => {});
  return () => { stopped = true; unsubscribe?.(); };
}
