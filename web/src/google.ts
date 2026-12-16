import { initializeApp } from "firebase/app";
import {
  browserPopupRedirectResolver, browserSessionPersistence, GoogleAuthProvider,
  inMemoryPersistence, initializeAuth, setPersistence, signInWithPopup, signOut,
  type Auth,
} from "firebase/auth";

type Project = { apiKey: string; authDomain: string; projectId: string };
export type GoogleConfig = Project & { enabled: true; boardSync?: boolean; signupOpen?: boolean };
let auth: Auth | undefined;

export function boardAuth({apiKey, authDomain, projectId}: Project) {
  const app = initializeApp({ apiKey, authDomain, projectId }, "jobos");
  auth ??= initializeAuth(app, {
    persistence: [browserSessionPersistence, inMemoryPersistence],
    popupRedirectResolver: browserPopupRedirectResolver,
  });
  return auth;
}

export async function persistBoardAuth() {
  if (auth) await setPersistence(auth, browserSessionPersistence);
}

export async function endGoogleSession() {
  if (auth) await signOut(auth);
}

export async function prepareGoogle(config: GoogleConfig) {
  const login = boardAuth(config);
  await login.authStateReady();
  await signOut(login);
  await setPersistence(login, inMemoryPersistence);
  const provider = new GoogleAuthProvider();
  provider.setCustomParameters({ prompt: "select_account" });
  return async () => {
    const { user } = await signInWithPopup(login, provider);
    try {
      return { idToken: await user.getIdToken(), email: user.email, name: user.displayName };
    } finally {
      // Only the optional revision listener needs a Firebase session.
      if (!config.boardSync) await signOut(login);
    }
  };
}
