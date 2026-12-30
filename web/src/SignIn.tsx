import { AppearanceMenu } from "./Appearance";
import { BuiltBy, PublicSites } from "./BuiltBy";
import { Label, Button, Input } from "@unownone/destiny";
import { useEffect, useState, type FormEvent } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { api, ApiError } from "./api";
import type { GoogleConfig } from "./google";
import { PendingButton, useKeyedPending } from "./pending";
import mascot from "./assets/brand/mascot.png";
import "./signin.css";

type Popup = Awaited<ReturnType<typeof import("./google").prepareGoogle>>;
type Identity = Awaited<ReturnType<Popup>>;
type Step = "welcome" | "signup" | "choose" | "link";

function GoogleMark() {
  return <svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24">
    <path fill="#4285F4" d="M22.56 12.25c0-.78-.07-1.53-.2-2.25H12v4.26h5.92a5.06 5.06 0 0 1-2.2 3.32v2.76h3.56c2.08-1.92 3.28-4.74 3.28-8.09Z"/>
    <path fill="#34A853" d="M12 23c2.97 0 5.46-.98 7.28-2.66l-3.56-2.76c-.98.66-2.23 1.05-3.72 1.05-2.86 0-5.29-1.93-6.16-4.53H2.16v2.84A11 11 0 0 0 12 23Z"/>
    <path fill="#FBBC05" d="M5.84 14.1a6.6 6.6 0 0 1 0-4.2V7.06H2.16a11 11 0 0 0 0 9.88l3.68-2.84Z"/>
    <path fill="#EA4335" d="M12 5.37c1.62 0 3.06.56 4.2 1.64l3.15-3.15A10.57 10.57 0 0 0 12 1a11 11 0 0 0-9.84 6.06L5.84 9.9C6.71 7.3 9.14 5.37 12 5.37Z"/>
  </svg>;
}

export function signInDestination(next: string | null) {
  if (!next || !next.startsWith("/") || next.startsWith("//") || /[\\\u0000-\u001f]/.test(next)) return "/home";
  const url = new URL(next, window.location.origin);
  if (url.origin !== window.location.origin || url.pathname.startsWith("//") || url.pathname === "/login") return "/home";
  return url.pathname + url.search + url.hash;
}

function signInError(err: unknown) {
  if (err instanceof ApiError) return err.message;
  switch ((err as {code?: string})?.code) {
    case "auth/popup-blocked": return "Allow pop-ups for this site, then try again.";
    case "auth/popup-closed-by-user": return "The Google window closed. Try again when you’re ready.";
    case "auth/network-request-failed": return "Check your connection and try again.";
    default: return "We couldn’t finish signing you in. Please try again.";
  }
}

export function SignIn({config}: {config: GoogleConfig}) {
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const destination = signInDestination(params.get("next"));
  const consent = destination.split("?")[0] === "/oauth/authorize";
  const canCreate = config.signupOpen !== false;
  const [popup, setPopup] = useState<Popup>();
  const [identity, setIdentity] = useState<Identity>();
  const [step, setStep] = useState<Step>("welcome");
  const [error, setError] = useState("");
  const [visible, setVisible] = useState(false);
  const busy = useKeyedPending();

  useEffect(() => {
    let active = true;
    import("./google").then(m => m.prepareGoogle(config))
      .then(fn => { if (active) setPopup(() => fn); })
      .catch(() => { if (active) setError("Google sign-in couldn’t load. Refresh the page to try again."); });
    return () => { active = false; };
  }, [config]);

  function move(to: Step) {
    setError("");
    setVisible(false);
    if (to === "welcome") setIdentity(undefined);
    setStep(to);
  }

  async function finish(action: string, google: Identity) {
    if (config.boardSync) await import("./google").then(m => m.persistBoardAuth()).catch(() => {});
    if (consent) {
      window.location.assign(destination);
      return;
    }
    const needsProfile = action === "create" || ((destination === "/board" || destination === "/home") &&
      await api<{onboarded?: boolean}>("/api/candidate/status").then(s => s.onboarded === false).catch(() => false));
    navigate(needsProfile ? "/onboarding" : destination, {
      replace: true, state: needsProfile ? {profileName: google.name} : undefined,
    });
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!popup || busy.any) return;
    const fields = new FormData(event.currentTarget);
    const action = step === "link" ? "link" : step === "choose" ? "create" : "login";
    setError("");
    void busy.run("google", async () => {
      try {
        const google = identity ?? await popup();
        setIdentity(google);
        await api("/api/auth/firebase", {method:"POST", body:JSON.stringify({
          action, idToken: google.idToken,
          username: fields.get("username") ?? undefined,
          password: fields.get("password") ?? undefined,
        })});
        await finish(action, google);
      } catch (err) {
        if (err instanceof ApiError && err.status === 409 && action === "login") {
          if (canCreate) {
            move("choose");
          } else {
            move("link");
            setError("No jobOS account is linked to this Google account, and new signups are closed. Sign in with your existing jobOS credentials to link it, or switch Google accounts.");
          }
          return;
        }
        if (err instanceof ApiError && err.status === 401) {
          if (action === "link") setIdentity(undefined);
          else move("welcome");
        }
        setError(signInError(err));
      }
    });
  }

  const linking = step === "link";
  const choosing = step === "choose";
  const welcome = step === "welcome";
  const title = linking ? "Connect your account" : choosing ? "Is this your first time?" :
    step === "signup" ? "Create your account" : consent ? "Connect to jobOS" : "Welcome to jobOS";
  const description = linking ? "Use your jobOS credentials once to keep your jobs, applications and agent connections." :
    choosing ? "Start fresh or connect the jobOS account you already use." :
    step === "signup" ? "Choose a Google account. You’ll confirm before we create anything." :
    consent ? "Sign in to review the access your agent is requesting." :
    "Sign in to pick up your job search.";
  return <main className="signin">
    <section className="signin-wrap" aria-labelledby="signin-title">
      <div className="signin-brand"><img src="/jobos.svg" alt=""/>job<span>OS</span></div>
      <AppearanceMenu />
      <form className="signin-card" onSubmit={submit}>
        <div className="signin-art" aria-hidden="true">
          <svg viewBox="0 0 400 96" preserveAspectRatio="none">
            <path d="M-2 65C51 65 87 71 93 48C100 21 62 27 76 53S139 59 168 50M232 48C282 25 308 63 346 57S380 30 402 32" />
            <circle cx="40" cy="65" r="3"/><circle cx="347" cy="57" r="3"/>
          </svg>
          <img src={mascot} alt=""/>
        </div>
        <h1 id="signin-title" aria-live="polite">{title}</h1>
        <p className="signin-description">{description}</p>
        {identity && <div className="signin-identity"><span>{identity.email}</span>
          <Button variant="ghost" size="sm" type="button" disabled={busy.any} onClick={() => move("welcome")}>Switch</Button>
        </div>}
        {linking && <div className="signin-fields">
          <Label>Username or email<Input name="username" required autoComplete="username" disabled={busy.any}/></Label>
          <div><Label htmlFor="jobos-password">Password</Label><span className="signin-password">
            <Input id="jobos-password" name="password" required type={visible ? "text" : "password"} autoComplete="current-password" disabled={busy.any}/>
            <Button type="button" onClick={() => setVisible(!visible)}>{visible ? "Hide" : "Show"}</Button>
          </span></div>
          {!identity && <small>Next, choose the Google account you’ll use to sign in.</small>}
        </div>}
        {error && <p className="signin-error" role="alert">{error}</p>}
        <PendingButton type="submit" className={linking || choosing ? "signin-primary" : "signin-google"}
          disabled={!popup} pending={busy.any} pendingLabel={choosing ? "Creating account…" : "Signing in…"}>
          {linking ? "Link with Google" : choosing ? "Create new account" : <><GoogleMark/>Continue with Google</>}
        </PendingButton>
        {welcome && canCreate && <p className="signin-new">New here? <Button type="button" disabled={busy.any} onClick={() => move("signup")}>Create an account</Button></p>}
        {!linking && <div className="signin-connect">
          <Button variant="link" type="button" disabled={busy.any} onClick={() => move("link")}>
            {choosing ? "Link existing account" : "Connect an existing account"}
          </Button>
          {welcome && <small>For accounts with a username and password</small>}
        </div>}
        {!welcome && <Button variant="ghost" className="signin-back" type="button" disabled={busy.any} onClick={() => move("welcome")}>Back to sign-in</Button>}
      </form>
      <p className="signin-about">jobOS is a job harness for discovery, applications, and outreach.</p>
      <BuiltBy className="signin-credit" />
      <PublicSites className="signin-credit" />
    </section>
  </main>;
}
