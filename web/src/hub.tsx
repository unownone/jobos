import { ExpiryAlerts } from "./ExpiryAlerts";
import { SignIn } from "./SignIn";
import type { GoogleConfig } from "./google";
import { openReview } from "./prosume";
import {Discovery, ReviewHistory} from "./Discovery";
import { Contacts, usePeople } from "./Outreach";
import { useEffect, useMemo, useRef, useState, type AnimationEvent, type ChangeEvent, type FormEvent, type MouseEvent as ReactMouseEvent, type ReactNode, type RefObject } from "react";
import { createPortal } from "react-dom";
import { Link, Navigate, useLocation, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { ApiError, api, peekCache } from "./api";
import {
  HINTS,
  LABELS,
  STEP1,
  STEP2,
  STEP3,
  STEP_META,
  allTimezones,
  emptyProfile,
  fromYaml,
  systemTimezone,
  toYaml,
  type ProfileKey,
  type ProfileValues,
} from "./profile";
import { LoopEditor } from "./loops/LoopEditor";
import { PendingButton, Scaffold, useKeyedPending } from "./pending";
import { useSession, type SessionMe } from "./session";
import { watchBoardSignals, closeBoardAuth } from "./boardSignals";

/** Writable statuses offered in the job editor (common lane transitions). */
const STATUSES = ["discovered", "shortlisted", "apply_ready", "applied", "outreach_ready", "rejected", "closed_withdrawn", "closed_expired"];
/** Full server status set for board filtering (see server/internal/httpapi/domain.go). */
const FILTER_STATUSES = [
  "discovered", "enriching", "shortlisted", "skipped", "apply_ready", "applying", "applied",
  "apply_blocked", "outreach_ready", "outreaching", "waiting", "chatting", "interview", "offer",
  "rejected", "expired", "closed_expired", "closed_rejected", "closed_withdrawn",
];
const KINDS = {
  worker: ["working_note", "reminder", "fact"],
  track: ["portal_quirk", "blocker", "tool_failure", "company_note", "process_note", "person_hint", "search_coverage"],
  common: ["process_note", "tool_failure", "catalog_note", "candidate_constraint", "hub_note"],
};

type JobRejection = { by?: string; company_remarks?: string; user_remarks?: string };
type BoardRules = { q?: string; tag?: string; status?: string; stopped?: boolean };
type TagDefinition = { board?: BoardRules; name: string; value_type: "int" | "string" | "boolean" };
type JobTag = TagDefinition & { value: number | string | boolean | null };
type JobRow = {
  expires_at?: string;
  expiry_source?: string;
  freshness?: "fresh" | "expiring" | "stale";
  tags?: JobTag[];
  id: string;
  company?: string;
  title?: string;
  notes?: string;
  status?: string;
  stopped?: boolean;
  url?: string;
  apply_url?: string;
  location?: string;
  remote?: string;
  stop_reason?: string;
  updated_at?: string;
  rejection?: JobRejection | null;
};
type JobDraft = {
  deadline: string;
  verifiedOpen: boolean;
  company: string;
  title: string;
  notes: string;
  status: string;
  url: string;
  apply_url: string;
  rejection_by: string;
  company_remarks: string;
  user_remarks: string;
};
type BoardSortKey = "company" | "title" | "status" | "updated" | "expires_at";

function jobLink(job: Pick<JobRow, "url" | "apply_url">): string {
  return (job.apply_url || job.url || "").trim();
}

/** Short board label for a posting URL — origin name, not the full path. */
/** Common multi-part public suffixes so fallback labels skip "co"/"com". */
const MULTI_PART_SUFFIXES = [
  "co.uk",
  "org.uk",
  "ac.uk",
  "gov.uk",
  "com.au",
  "net.au",
  "org.au",
  "co.in",
  "com.br",
  "co.jp",
  "co.za",
  "com.sg",
  "com.mx",
  "co.nz",
  "com.cn",
];

function registrableName(host: string): string {
  const parts = host.split(".").filter(Boolean);
  for (const suffix of MULTI_PART_SUFFIXES) {
    const n = suffix.split(".").length;
    if (parts.length <= n) continue;
    if (parts.slice(-n).join(".") !== suffix) continue;
    const base = parts[parts.length - n - 1];
    return base.charAt(0).toUpperCase() + base.slice(1);
  }
  if (parts.length >= 2) {
    const base = parts[parts.length - 2];
    return base.charAt(0).toUpperCase() + base.slice(1);
  }
  return host || "Link";
}

function jobOriginLabel(raw: string): string {
  const href = raw.trim();
  if (!href) return "";
  let host = "";
  try {
    host = new URL(href.includes("://") ? href : `https://${href}`).hostname.toLowerCase();
  } catch {
    return "Link";
  }
  host = host.replace(/^www\./, "");
  const known: [RegExp, string][] = [
    [/(^|\.)linkedin\.com$/, "LinkedIn"],
    [/(^|\.)wellfound\.com$/, "Wellfound"],
    [/(^|\.)angel\.co$/, "Wellfound"],
    [/(^|\.)greenhouse\.io$/, "Greenhouse"],
    [/(^|\.)boards\.greenhouse\.io$/, "Greenhouse"],
    [/(^|\.)lever\.co$/, "Lever"],
    [/(^|\.)jobs\.lever\.co$/, "Lever"],
    [/(^|\.)ashbyhq\.com$/, "Ashby"],
    [/(^|\.)workday\.com$/, "Workday"],
    [/(^|\.)myworkdayjobs\.com$/, "Workday"],
    [/(^|\.)indeed\.(com|co\.uk|ca|com\.au)$/, "Indeed"],
    [/(^|\.)glassdoor\.(com|co\.uk|ca|com\.au)$/, "Glassdoor"],
    [/(^|\.)remoteok\.com$/, "RemoteOK"],
    [/(^|\.)ycombinator\.com$/, "YC"],
    [/(^|\.)workatastartup\.com$/, "Work at a Startup"],
    [/(^|\.)hiring\.cafe$/, "Hiring.cafe"],
    [/(^|\.)hiringcafe\.com$/, "Hiring.cafe"],
  ];
  for (const [pattern, label] of known) {
    if (pattern.test(host)) return label;
  }
  return registrableName(host);
}

function jobStatusKey(job: JobRow): string {
  return job.stopped ? "stopped" : (job.status || "discovered");
}
function draftFromJob(job: JobRow): JobDraft {
  const rejection = job.rejection && typeof job.rejection === "object" ? job.rejection : {};
  return {
    deadline: "",
    verifiedOpen: false,
    company: job.company || "",
    title: job.title || "",
    notes: job.notes || "",
    status: job.status || "discovered",
    url: job.url || "",
    apply_url: job.apply_url || "",
    rejection_by: rejection.by || "",
    company_remarks: rejection.company_remarks || "",
    user_remarks: rejection.user_remarks || "",
  };
}

function statusChoices(current: string): string[] {
  if (STATUSES.includes(current)) return [...STATUSES];
  return [current, ...STATUSES];
}

/** Absolute http(s) URL, or null when the value should not be opened. */
function safeHttpUrl(raw: string): string | null {
  const value = raw.trim();
  if (!value) return null;
  try {
    const url = new URL(value.includes("://") ? value : `https://${value}`);
    if (url.protocol !== "http:" && url.protocol !== "https:") return null;
    return url.href;
  } catch {
    return null;
  }
}

function ExternalIcon() {
  return (
    <svg className="ext-icon" viewBox="0 0 16 16" width="14" height="14" aria-hidden="true" focusable="false">
      <path fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" d="M6.2 3.6H3.6v8.8h8.8V9.8" />
      <path fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" d="M8.4 3.6h4v4" />
      <path fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" d="M12.1 3.9 7.2 8.8" />
    </svg>
  );
}

function PencilIcon() {
  return (
    <svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true" focusable="false">
      <path fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" d="M9.1 3.1 12.9 6.9 5.6 14.2 2 15l.8-3.6L9.1 3.1z" />
      <path fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" d="m8.1 4.1 3.8 3.8" />
    </svg>
  );
}

function CloseIcon() {
  return (
    <svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true" focusable="false">
      <path fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" d="M4 4l8 8M12 4 4 12" />
    </svg>
  );
}

function JobExternalLink({
  href,
  compact,
  onClick,
}: {
  href: string;
  compact?: boolean;
  onClick?: (event: ReactMouseEvent<HTMLAnchorElement>) => void;
}) {
  const safe = safeHttpUrl(href);
  const label = jobOriginLabel(href);
  if (!safe) return <span className="muted">{href.trim() || "—"}</span>;
  if (compact) {
    return (
      <a
        className="job-url-link ext-link"
        href={safe}
        target="_blank"
        rel="noreferrer noopener"
        title={`${href.trim()} — opens in a new tab`}
        onClick={onClick}
      >
        <span className="ext-link-label">{label}</span>
        <ExternalIcon />
        <span className="sr-only"> (opens in a new tab)</span>
      </a>
    );
  }
  return (
    <a className="ext-link job-link-card" href={safe} target="_blank" rel="noreferrer noopener" title="Opens in a new tab" onClick={onClick}>
      <span className="job-link-copy">
        <span className="ext-link-label">{label}</span>
        <span className="job-link-url">{href.trim()}</span>
      </span>
      <ExternalIcon />
      <span className="sr-only"> (opens in a new tab)</span>
    </a>
  );
}

function OpenUrlButton({ href, label }: { href: string; label: string }) {
  const safe = safeHttpUrl(href);
  if (!safe) {
    return (
      <span className="icon-btn is-disabled" title="Enter an http(s) URL to open it">
        <ExternalIcon />
      </span>
    );
  }
  return (
    <a className="icon-btn" href={safe} target="_blank" rel="noreferrer noopener" aria-label={`Open ${label} in a new tab`} title="Opens in a new tab">
      <ExternalIcon />
    </a>
  );
}

function ReadText({ value }: { value: string }) {
  const text = value.trim();
  if (!text) return <span className="muted">—</span>;
  return <span className="job-read-text">{text}</span>;
}
type MemoryScope = keyof typeof KINDS;
type MemoryItem = { id: string; pod: string; kind: string; title: string; body: string; company?: string; job_id?: string; person_id?: string };
type GraphNode = { id: string; type: "memory" | "job" | "person"; label: string; company?: string; kind?: string; body?: string; status?: string; title?: string; pod?: string };
type GraphEdge = { from: string; to: string; kind: string };
type InviteRow = {
  id: string;
  track: string;
  mode?: string;
  revoked_at?: string | null;
  redemptions?: number;
  max_redemptions?: number;
  allow_multiple_owners?: boolean;
  expires_at?: string;
};
type McpClientSnippet = {
  id: string;
  label: string;
  format?: string;
  filename?: string;
  config: string;
  instruction?: string;
};
type FreshInvite = {
  join_url: string;
  token?: string;
  prompt?: string;
  mcp_url?: string;
  mcp_clients?: McpClientSnippet[];
  auth_hint?: string;
};
type AgentRow = { id: string; display_name?: string; track?: string; kind?: string };
type AgentNamed = { session?: AgentSessionView; parent?: string; stale?: boolean; audit?: {action:string; outcome:string; at:string}[]; name?: string; track?: string; last_seen?: string; last_work_at?: string; working?: boolean };
type AgentLoopView = { id?: string; lane?: string; status?: string; note?: string; job_ids?: string[] };
type AgentSessionView = {
  id?: string;
  label?: string;
  lanes?: string[];
  status?: string;
  track?: string;
  agent_name?: string;
  loop?: AgentLoopView;
};
type AgentGrant = {
  id: string;
  name?: string;
  client_name?: string;
  live?: boolean;
  last_used_at?: string;
  agents?: AgentNamed[];
  session?: AgentSessionView;
};
type HubMetrics = {
  revision_epoch?: string;
  generated_at?: string;
  revision?: number;
  jobs?: { total?: number; stopped?: number; by_status?: Record<string, number> };
  agents?: { connections?: number; working?: number; grants?: AgentGrant[] };
};
type AgentDeskRow = {
  agent: AgentNamed;
  key: string;
  name: string;
  track: string;
  lanes: string;
  live: boolean;
  working: boolean;
  loopLane: string;
  loopStatus: string;
  note: string;
  jobIds: string[];
};

function agentDeskRows(grants: AgentGrant[]): AgentDeskRow[] {
  const rows: AgentDeskRow[] = [];
  for (const grant of grants) {

    const named: AgentNamed[] = grant.agents && grant.agents.length
      ? grant.agents
      : [{ name: grant.name || grant.client_name || grant.id, track: grant.session?.track }];
    for (const agent of named) {
      const session = agent.session || grant.session;
      const loop = session?.loop;
      rows.push({
        agent,
        key: `${grant.id}:${session?.id || agent.name || "anon"}`,
        name: agent.name || (agent.session ? "Awaiting identity" : "") || session?.agent_name || grant.name || grant.client_name || grant.id,
        track: agent.track || session?.track || "—",
        lanes: (session?.lanes || []).join(", ") || "—",
        live: !!grant.live && !agent.stale,
        working: !!agent.working,
        loopLane: loop?.lane || "",
        loopStatus: loop?.status || "",
        note: (loop?.note || "").trim(),
        jobIds: loop?.job_ids || [],
      });
    }
  }
  return rows;
}

function ListingExpiry({job}: {job: JobRow}) {
  if (!job.expires_at) return null;
  const date = new Date(job.expires_at);
  const left = date.getTime() - Date.now();
  const state = job.status === "closed_expired" ? "Closed" : job.status === "expired" || left <= 0 ? "Stale" : left <= 48*3600000 ? "Expiring" : "Fresh";
  const source = job.expiry_source === "employer" ? "Employer deadline" : "Estimated expiry";
  return <small className="listing-expiry">
    <b data-state={state}>{state}</b> {source} · <time dateTime={job.expires_at}>{date.toLocaleString(undefined,{month:"short",day:"numeric",year:"numeric",hour:"numeric",minute:"2-digit",timeZoneName:"short"})}</time>
  </small>;
}

function AgentAudit({row}: {row: AgentDeskRow}) {
  const {audit, parent, last_seen, session} = row.agent;
  if (!last_seen) return null;
  return <details className="agent-audit">
    <summary>{audit?.[0]?.action || "Activity"} · {new Date(last_seen).toLocaleTimeString()}</summary>
    <small>Session {session?.id}{parent && <> · Parent {parent}</>}</small>
    {audit?.map((entry,i) => <div key={i}>{new Date(entry.at).toLocaleTimeString()} · {entry.action} · {entry.outcome}</div>)}
  </details>;
}

function loopWorkLabel(row: AgentDeskRow): string {
  if (row.agent.stale) return "Stale";
  if (!row.loopLane) return row.live ? "Idle" : "Offline";
  const status = row.loopStatus || "running";
  return `${row.loopLane} · ${status}`;
}

type SkillRow = {
  id: string;
  account_id?: string;
  slug?: string;
  name?: string;
  tags?: string[];
  status?: string;
  scope?: string;
  body?: string;
  role?: string;
  origin?: string;
  version?: number;
  use_count?: number;
  last_used_at?: string;
  updated_at?: string;
};
type SkillUseRow = {
  agent_user_id?: string;
  agent_label?: string;
  load_count?: number;
  last_used_at?: string;
};
type McpRow = {
  id: string;
  account_id?: string;
  slug?: string;
  name?: string;
  kind?: string;
  status?: string;
  source?: string;
  install?: string;
  notes?: string;
  auth?: string;
};
type CandidateStatus = {
  onboarded?: boolean;
  resume_present?: boolean;
  ready_for_agents?: boolean;
  missing?: string;
  present?: boolean;
};

function loginPath(next: string | null | undefined) {
  const path = next && next.startsWith("/") && !next.startsWith("//") ? next : "/board";
  return `/login?next=${encodeURIComponent(path)}`;
}

function errMessage(err: unknown): string {
  if (err instanceof ApiError) return err.message;
  if (err instanceof Error) return err.message;
  return String(err);
}

function isCandidateRequired(err: unknown): boolean {
  if (!(err instanceof ApiError) || err.status !== 409) return false;
  const data = err.data;
  if (!data || typeof data !== "object") return false;
  const detail = (data as { detail?: unknown }).detail;
  if (detail && typeof detail === "object" && (detail as { code?: string }).code === "candidate_required") {
    return true;
  }
  return err.message.includes("candidate_required") || err.message.includes("Onboard the candidate");
}

export function Gate({ children }: { children: (me: SessionMe) => ReactNode }) {
  const session = useSession();
  const location = useLocation();
  if (session.status === "loading") {
    return (
      <div className="page-loading">
        <Scaffold rows={4} label="Checking session…" />
      </div>
    );
  }
  if (session.status === "out") {
    const next = `${location.pathname}${location.search || ""}`;
    return <Navigate to={loginPath(next)} replace />;
  }
  return children(session.me);
}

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
      await closeBoardAuth();
      navigate("/login");
    });
  }
  return (
    <PendingButton id="logoutBtn" data-hub-logout role="menuitem" pending={busy.pending("logout")} pendingLabel="Signing out…" onClick={out}>
      Sign out
    </PendingButton>
  );
}

function profileComplete(values: ProfileValues): boolean {
  return Boolean(values.full_name.trim() && values.email.trim() && values.titles.trim() && values.locations.trim());
}

const PROFILE_GROUPS = [
  { title: "Identity", keys: STEP1 },
  { title: "Targets", keys: STEP2 },
  { title: "Proof", keys: STEP3 },
] as const;

function ProfileMenu({ me }: { me: SessionMe }) {
  const location = useLocation();
  const rootRef = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const [fullName, setFullName] = useState("");
  const username = (me.actor || me.user?.display_name || "account").trim();
  const label = fullName || username;

  useEffect(() => {
    let gone = false;
    api<{ yaml?: string }>("/api/candidate")
      .then((data) => {
        if (gone) return;
        setFullName(fromYaml(data.yaml || "").full_name.trim());
      })
      .catch(() => {});
    return () => {
      gone = true;
    };
  }, []);

  useEffect(() => {
    if (!open) return;
    function onPointer(event: MouseEvent) {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    }
    function onKey(event: KeyboardEvent) {
      if (event.key === "Escape") setOpen(false);
    }
    document.addEventListener("mousedown", onPointer);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onPointer);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  const items = [
    { to: "/onboarding", label: "User data" },
    { to: "/admin/memory", label: "Memories" },
  ] as const;

  return (
    <div className="profile-menu" ref={rootRef}>
      <button
        type="button"
        className="profile-trigger"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls="profile-menu"
        onClick={() => setOpen((value) => !value)}
      >
        <span className="profile-name">{label}</span>
        <span className="profile-caret" aria-hidden="true" />
      </button>
      {open ? (
        <div id="profile-menu" className="profile-dropdown" role="menu">
          {items.map((item) => {
            const active = location.pathname === item.to;
            return (
              <Link
                key={item.to}
                role="menuitem"
                to={item.to}
                aria-current={active ? "page" : undefined}
                onClick={() => setOpen(false)}
              >
                {item.label}
              </Link>
            );
          })}
          <Logout />
        </div>
      ) : null}
    </div>
  );
}

function Shell({ me, narrow, wide, children }: { me?: SessionMe; narrow?: boolean; wide?: boolean; children: ReactNode }) {
  const location = useLocation();
  const links = me
    ? ([
        { to: "/board", label: "Board" },
        { to: "/admin/skills", label: "Knowledge base" },
        { to: "/admin/loops", label: "Loops" },
        { to: "/admin", label: "MCP", exact: true },
      ] as const)
    : ([] as const);
  return (
    <div className={wide ? "shell shell-wide" : "shell"}>
      <header className="top">
        <Link to={me ? "/board" : "/"} className="brand-lockup">
          <h1>job<span className="accent">OS</span></h1>
        </Link>
        <nav aria-label="Hub">
          {links.map((link) => {
            const active = "exact" in link && link.exact
              ? location.pathname === link.to
              : location.pathname === link.to || location.pathname.startsWith(`${link.to}/`);
            return (
              <Link key={link.to} to={link.to} className={active ? "nav-active" : undefined} aria-current={active ? "page" : undefined}>
                {link.label}
              </Link>
            );
          })}
        </nav>
        {me ? <ProfileMenu me={me} /> : <Link className="nav-login" to="/login">Log in</Link>}
      </header>
      <div className={narrow ? "stage stage-narrow" : "stage"}>
        {children}
      </div>
    </div>
  );
}

function CandidateGateBanner({ status }: { status: CandidateStatus | null }) {
  if (!status || status.onboarded) return null;
  return (
    <div className="banner warn" role="status">
      <strong>Candidate profile required.</strong>
      <span> Finish user data before the board, MCP, the knowledge base, or agents will work.</span>
      {" "}
      <Link className="text-link" to="/onboarding">Open user data</Link>
      {status.missing ? <p className="muted small">Still missing: {status.missing}</p> : null}
    </div>
  );
}

export function Login() {
  const [config, setConfig] = useState<GoogleConfig | { enabled: false }>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    api<GoogleConfig | { enabled: false }>("/api/auth/firebase")
      .then(setConfig).catch(() => setFailed(true));
  }, []);
  if (failed) return <Shell narrow><p role="alert">Sign-in is unavailable. Reload to try again.</p></Shell>;
  if (!config) return <Scaffold rows={4} label="Loading sign-in…" />;
  if (!config.enabled) return <PasswordLogin />;
  return <SignIn config={config} />;
}

function PasswordLogin() {

  const navigate = useNavigate();
  const [params] = useSearchParams();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [error, setError] = useState("");
  const busy = useKeyedPending();

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    const signup = (event.nativeEvent as SubmitEvent).submitter instanceof HTMLElement
      && (event.nativeEvent as SubmitEvent).submitter?.id === "signupBtn";
    await busy.run(signup ? "signup" : "login", async () => {
      try {
        const path = signup ? "/api/auth/signup" : "/api/auth/login";
        await api(path, { method: "POST", body: JSON.stringify({ username, password }) });
        const next = params.get("next") || "/board";
        const safe = next.startsWith("/") && !next.startsWith("//") ? next : "/board";
        if (!signup && safe.startsWith("/oauth/")) {
          window.location.assign(safe);
          return;
        }
        navigate(signup ? "/onboarding" : safe);
      } catch (err) {
        setError(errMessage(err));
      }
    });
  }

  return (
    <Shell narrow>
      <form className="stack card-panel" onSubmit={submit}>
        <h2>Log in</h2>
        <p className="muted">Same account for the board, MCP, and agent keys.</p>
        <label>
          Username or email
          <input id="username" placeholder="you@company.com" value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" disabled={busy.any} />
        </label>
        <label>
          Password
          <input id="password" placeholder="password" type={showPassword ? "text" : "password"} value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" disabled={busy.any} />
        </label>
        <button type="button" className="quiet" onClick={() => setShowPassword((value) => !value)}>
          {showPassword ? "Hide password" : "Show password"}
        </button>
        <p className="muted">Password reset is not offered. The Hub operator resets passwords.</p>
        <p id="err" className="error">{error}</p>
        <div className="row">
          <PendingButton id="loginBtn" type="submit" pending={busy.pending("login")} disabled={busy.any} pendingLabel="Logging in…">
            Log in
          </PendingButton>
          <PendingButton id="signupBtn" type="submit" pending={busy.pending("signup")} disabled={busy.any} pendingLabel="Creating account…">
            Create account
          </PendingButton>
        </div>
      </form>
    </Shell>
  );
}

export function AdminSignup() {
  const session = useSession();
  const [boot, setBoot] = useState<boolean | null>(null);
  useEffect(() => {
    api<{ admin_bootstrapped?: boolean }>("/api/auth/setup").then((health) => setBoot(Boolean(health.admin_bootstrapped))).catch(() => setBoot(true));
  }, []);
  if (session.status === "loading" || boot === null) {
    return (
      <div className="page-loading">
        <Scaffold rows={4} label="Checking session…" />
      </div>
    );
  }
  if (session.status === "in") return <Navigate to="/onboarding" replace />;
  if (boot) return <Navigate to="/login" replace />;
  return <Login />;
}

function Field({
  id,
  labelKey,
  value,
  onChange,
  area,
  hint,
  placeholder,
  disabled,
}: {
  id: string;
  labelKey: ProfileKey;
  value: string;
  onChange: (key: ProfileKey, value: string) => void;
  area?: boolean;
  hint?: string;
  placeholder?: string;
  disabled?: boolean;
}) {
  const label = LABELS[labelKey as Exclude<ProfileKey, "revision">] || labelKey;
  const common = {
    id,
    value: value || "",
    placeholder,
    disabled,
    onChange: (e: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => onChange(labelKey, e.target.value),
  };
  return (
    <label className="field">
      <span className="field-label">{label}</span>
      {area ? <textarea {...common} /> : <input {...common} />}
      {hint ? <span className="field-hint">{hint}</span> : null}
    </label>
  );
}

function TimezoneField({ value, onChange, disabled }: { value: string; onChange: (value: string) => void; disabled?: boolean }) {
  const zones = useMemo(() => allTimezones(), []);
  const [query, setQuery] = useState("");
  const selected = value || systemTimezone();
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return zones;
    return zones.filter((zone) => zone.toLowerCase().includes(q));
  }, [zones, query]);

  return (
    <label className="field">
      <span className="field-label">Timezone</span>
      <input
        type="search"
        value={query}
        placeholder="Search timezones…"
        onChange={(e) => setQuery(e.target.value)}
        aria-label="Search timezones"
        disabled={disabled}
      />
      <select
        id="timezone"
        value={selected}
        onChange={(e) => onChange(e.target.value)}
        disabled={disabled}
      >
        {!filtered.some((zone) => zone === selected) ? (
          <option value={selected}>{selected === systemTimezone() ? `${selected} (system)` : selected}</option>
        ) : null}
        {filtered.map((zone) => (
          <option key={zone} value={zone}>
            {zone === systemTimezone() ? `${zone} (system)` : zone}
          </option>
        ))}
      </select>
      <span className="field-hint">{HINTS.timezone} Selected: {selected}.</span>
    </label>
  );
}

export function Onboarding({ me }: { me: SessionMe }) {
  const { state } = useLocation();
  const navigate = useNavigate();
  const busy = useKeyedPending();
  const [values, setValues] = useState<ProfileValues>(() => {
    const base = emptyProfile();
    base.timezone = systemTimezone();
    base.email = me.user?.email || "";
    if (typeof state?.profileName === "string") base.full_name = state.profileName;
    return base;
  });
  const [savedSnapshot, setSavedSnapshot] = useState(() => JSON.stringify(emptyProfile()));
  const [step, setStep] = useState(1);
  const [editAll, setEditAll] = useState(false);
  const [openFields, setOpenFields] = useState<ProfileKey[]>([]);
  const [offerResume, setOfferResume] = useState(false);
  const [error, setError] = useState("");
  const [note, setNote] = useState("");
  const [loaded, setLoaded] = useState(false);
  const [sourceYaml, setSourceYaml] = useState("");
  const dirty = JSON.stringify(values) !== savedSnapshot;
  const savedValues = useMemo(() => {
    try {
      return JSON.parse(savedSnapshot) as ProfileValues;
    } catch {
      return emptyProfile();
    }
  }, [savedSnapshot]);
  type SavedResume = { filename: string; bytes: number; uploaded_at?: string; prosume_url?: string };
  const [resume, setResume] = useState<SavedResume | null>(null);
  const [checking, setChecking] = useState(true);
  const [resumeError, setResumeError] = useState(false);

  async function refreshResume() {
    setChecking(true);
    setResumeError(false);
    try {
      const info = await api<SavedResume & { present: boolean }>("/api/candidate/resume?metadata=1");
      setResume(info.present ? info : null);
    } catch {
      setResumeError(true);
    } finally {
      setChecking(false);
    }
  }
  useEffect(() => { void refreshResume(); }, []);
  useEffect(() => {
    if (loaded && resume && window.location.hash === "#step4") document.getElementById("step4")?.scrollIntoView?.();
  }, [loaded, resume]);

  const onboarded = loaded && profileComplete(savedValues);

  useEffect(() => {
    api<{ yaml?: string }>("/api/candidate").then((data) => {
      if (data.yaml) {
        const next = fromYaml(data.yaml);
        if (!next.timezone) next.timezone = systemTimezone();
        setValues(next);
        setSavedSnapshot(JSON.stringify(next));
        setSourceYaml(data.yaml);
        setEditAll(!profileComplete(next));
        setStep(1);
      } else {
        setSavedSnapshot(JSON.stringify(values));
      }
      setLoaded(true);
    }).catch((err) => {
      setError(errMessage(err));
      setLoaded(true);
    });
  }, []);

  function set(id: ProfileKey, value: string) {
    setValues((prev) => ({ ...prev, [id]: value }));
  }

  function goStep(n: number) {
    if (n === 4 && dirty) {
      setError("Save your edits before opening Resume.");
      return;
    }
    if (editAll || n <= step || (n === 4 && !dirty)) {
      setError("");
      setStep(n);
    }
  }

  function advance(from: number) {
    if (from === 1 && (!values.full_name.trim() || !values.email.trim())) {
      setError("Full name and email are required");
      return;
    }
    if (from === 2 && (!values.titles.trim() || !values.locations.trim())) {
      setError("A title and a target location are required");
      return;
    }
    setError("");
    setStep(from + 1);
  }

  function openField(id: ProfileKey) {
    if (openFields.includes(id)) return;
    if (openFields.length >= 2) {
      setError("Update one or two fields at a time. Close or save one before opening another.");
      return;
    }
    setError("");
    setOpenFields((current) => [...current, id]);
  }

  function closeField(id: ProfileKey) {
    const saved = savedValues[id] || "";
    setValues((prev) => ({ ...prev, [id]: saved }));
    setOpenFields((current) => current.filter((key) => key !== id));
    setError("");
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    if (!values.full_name.trim() || !values.email.trim() || !values.titles.trim() || !values.locations.trim()) {
      setError("Name, email, a title, and a target location are required");
      return;
    }
    const already = profileComplete(savedValues);
    await busy.run("save", async () => {
      const nextValues = {
        ...values,
        timezone: values.timezone || systemTimezone(),
        revision: String(Number(values.revision || "0") + 1),
      };
      try {
        const body = toYaml(nextValues, sourceYaml);
        await api("/api/candidate", { method: "PUT", body, headers: { "Content-Type": "text/yaml" } });
        setValues(nextValues);
        setSavedSnapshot(JSON.stringify(nextValues));
        setSourceYaml(body);
        setOpenFields([]);
        setNote(already
          ? "Saved. Change one or two fields whenever something is out of date."
          : "Profile saved. Upload a resume PDF so outreach can attach it.");
        setOfferResume(true);
        setStep(4);
        setEditAll(false);
      } catch (err) {
        setError(errMessage(err));
      }
    });
  }

  async function upload() {
    setError("");
    const input = document.getElementById("resume") as HTMLInputElement | null;
    const file = input?.files?.[0];
    if (!file) {
      setError("Choose a resume PDF");
      return;
    }
    await busy.run("upload", async () => {
      try {
        const bytes = await file.arrayBuffer();
        await api("/api/candidate/resume", { method: "PUT", body: bytes, headers: { "Content-Type": "application/pdf", "X-Resume-Filename": encodeURIComponent(file.name) } });
        if (resume) await refreshResume();
        else navigate("/board");
      } catch (err) {
        setError(errMessage(err));
      }
    });
  }

  function renderStepFields(which: number, ids: readonly ProfileKey[]) {
    return (
      <div id={`step${which}`} className="step-panel">
        {ids.map((id) => {
          if (id === "timezone") {
            return <TimezoneField key={id} value={values.timezone} onChange={(v) => set("timezone", v)} disabled={busy.any} />;
          }
          const htmlId = id === "locations" ? "locations_t" : id;
          const hintKey = id as Exclude<ProfileKey, "revision">;
          return (
            <Field
              key={id}
              id={htmlId}
              labelKey={id}
              value={values[id] || ""}
              onChange={set}
              area={id === "must_haves" || id === "deal_breakers" || id === "highlights"}
              hint={HINTS[hintKey]}
              placeholder={HINTS[hintKey]}
              disabled={busy.any}
            />
          );
        })}
      </div>
    );
  }

  const reviewing = step === 4;
  const rev = values.revision && values.revision !== "0"
    ? `Saved · revision ${values.revision}`
    : "Draft — not saved yet";

  function renderProfileField(id: Exclude<ProfileKey, "revision">) {
    const label = LABELS[id];
    const open = openFields.includes(id);
    if (open) {
      const htmlId = id === "locations" ? "locations_t" : id;
      return (
        <div key={id} className="profile-field is-open">
          {id === "timezone" ? (
            <TimezoneField value={values.timezone} onChange={(v) => set("timezone", v)} disabled={busy.any} />
          ) : (
            <Field
              id={htmlId}
              labelKey={id}
              value={values[id] || ""}
              onChange={set}
              area={id === "must_haves" || id === "deal_breakers" || id === "highlights"}
              hint={HINTS[id]}
              placeholder={HINTS[id]}
              disabled={busy.any}
            />
          )}
          <button type="button" className="quiet" disabled={busy.any} onClick={() => closeField(id)}>Close</button>
        </div>
      );
    }
    const shown = (values[id] || "").trim();
    return (
      <div key={id} className="profile-field">
        <div>
          <span className="field-label">{label}</span>
          <p className={shown ? undefined : "muted"}>{shown || "Not set"}</p>
        </div>
        <button type="button" className="quiet" disabled={busy.any} onClick={() => openField(id)}>
          Update {label}
        </button>
      </div>
    );
  }

  function resumeBlock() {
    if (checking) return <p role="status">Checking saved resume…</p>;
    if (resumeError) return <p role="alert">Could not load your resume. <button type="button" onClick={refreshResume}>Retry</button></p>;
    if (resume) {
      const url = resume.prosume_url;
      return (
        <section id="step4" className="saved-resume" aria-label="Saved resume">
          <div className="row">
            <strong className="accent">PDF</strong>
            <div className="resume-name">
              <strong>{resume.filename}</strong>
              <div className="muted">{Math.ceil(resume.bytes / 1024)} KB
                {resume.uploaded_at && " · Uploaded " + new Date(resume.uploaded_at).toLocaleDateString()}
              </div>
            </div>
          </div>
          <div className="row">
            <a href="/api/candidate/resume?inline=1" target="_blank" rel="noopener">View PDF</a>
            <a href="/api/candidate/resume" download>Download</a>
            <input hidden id="resume" type="file" accept="application/pdf" onChange={async e => {
              const input = e.currentTarget;
              if (input.files?.length) await upload();
              input.value = "";
            }} />
            {me.role === "admin" && <button type="button" className="quiet" disabled={busy.any} onClick={() => document.getElementById("resume")?.click()}>
              {busy.pending("upload") ? "Replacing…" : "Replace"}
            </button>}
          </div>
          {url && <div className="resume-scan">
            <button type="button" disabled={busy.any} onClick={() => busy.run("scan", async () => {
              setError("");
              try { await openReview(url, resume.filename); }
              catch (err) { setError(errMessage(err)); }
            })}>{busy.pending("scan") ? "Opening Pro-sume…" : "✦ Scan in Pro-sume ↗"}</button>
            <p>Get your JevScore and see where to improve.</p>
            <small className="muted">Pro-sume opens in a new tab and saves the text extracted from this PDF.</small>
          </div>}
        </section>
      );
    }
    return (
      <div id="step4" className="step-panel resume-panel">
        <p>Resume PDF lives in Hub object storage. Outreach emails attach it. LinkedIn DMs cannot.</p>
        <label className="field">
          <span className="field-label">Resume PDF</span>
          <input id="resume" type="file" accept="application/pdf" disabled={busy.any} />
        </label>
        <div className="row">
          <PendingButton
            id="uploadResume"
            type="button"
            pending={busy.pending("upload")}
            disabled={busy.any}
            pendingLabel="Uploading…"
            onClick={upload}
          >
            Upload resume
          </PendingButton>
          <PendingButton id="skipResume" type="button" className="quiet" disabled={busy.any} onClick={() => navigate("/board")}>
            Skip for now
          </PendingButton>
        </div>
      </div>
    );
  }

  return (
    <Shell me={me} narrow>
      <form id="formPanel" className={onboarded ? "user-data card-panel" : "stack wide card-panel"} onSubmit={save}>
        <div
          data-pending-region="profile"
          aria-busy={!loaded ? true : busy.any ? true : undefined}
        >
          {!loaded ? (
            <Scaffold rows={5} label="Loading profile…" />
          ) : onboarded ? (
            <>
              <header className="who-card">
                <p className="eyebrow">User data</p>
                <h2>{values.full_name}</h2>
                <p className="who-meta">
                  {[
                    values.preferred_name && values.preferred_name !== values.full_name ? values.preferred_name : "",
                    values.headline,
                    values.email,
                    values.location || values.locations,
                  ].filter(Boolean).join(" · ")}
                </p>
                <p id="revLine" className="status">{rev}</p>
                <p className="muted">This is who agents treat as the candidate. Open one or two fields, change them, then save.</p>
              </header>
              {note ? <p id="ok" className="live">{note}</p> : null}
              {error ? <p id="err" className="error">{error}</p> : null}
              {openFields.length ? (
                <div className="row actions">
                  <PendingButton
                    id="save"
                    type="submit"
                    pending={busy.pending("save")}
                    disabled={busy.any}
                    pendingLabel="Saving…"
                  >
                    Save profile
                  </PendingButton>
                </div>
              ) : null}
              {resumeBlock()}
              <div className="profile-sections">
                {PROFILE_GROUPS.map((group) => (
                  <section key={group.title} className="profile-section" aria-label={group.title}>
                    <h3>{group.title}</h3>
                    {group.keys.map((id) => renderProfileField(id))}
                  </section>
                ))}
              </div>
            </>
          ) : (
            <>
              <div className="onboard-head">
                <h2>User data</h2>
                <p id="revLine" className="status">{rev}</p>
                <p className="muted">Agents refuse to invent a profile. Fill what is true; skip what you do not know.</p>
              </div>

              <ol className="stepper" aria-label="Onboarding steps">
                {STEP_META.map((item) => (
                  <li key={item.n} className={step === item.n ? "active" : step > item.n ? "done" : ""}>
                    <PendingButton type="button" disabled={busy.any} onClick={() => goStep(item.n)}>
                      <span className="step-n">{item.n}</span>
                      <span>
                        <strong>{item.title}</strong>
                        <em>{item.blurb}</em>
                      </span>
                    </PendingButton>
                  </li>
                ))}
              </ol>

              {editAll && !reviewing ? (
                <p className="banner info">
                  This profile is still missing a required field. Fill the gaps, then save.
                  {" "}
                  <PendingButton type="button" className="quiet" disabled={busy.any} onClick={() => { setEditAll(false); setStep(1); }}>
                    Restart guided flow
                  </PendingButton>
                </p>
              ) : null}

              {(editAll || step === 1) && !reviewing ? renderStepFields(1, STEP1) : null}
              {(editAll || step === 2) && !reviewing ? renderStepFields(2, STEP2) : null}
              {(editAll || step === 3) && !reviewing ? renderStepFields(3, STEP3) : null}

              {(reviewing || offerResume) && !dirty ? resumeBlock() : null}
              {reviewing && dirty ? (
                <div className="banner warn">
                  <p>You have unsaved edits. Save the profile before uploading a resume or opening the board.</p>
                  <PendingButton
                    id="save"
                    type="submit"
                    pending={busy.pending("save")}
                    disabled={busy.any}
                    pendingLabel="Saving…"
                  >
                    Save profile
                  </PendingButton>
                </div>
              ) : null}

              <p id="ok" className="live">{note}</p>
              <p id="err" className="error">{error}</p>

              <div className="row actions">
                {!reviewing && step > 1 && !editAll ? (
                  <PendingButton type="button" className="quiet" disabled={busy.any} id={`back${step - 1}`} onClick={() => setStep(step - 1)}>Back</PendingButton>
                ) : null}
                {!reviewing && !editAll && step === 1 ? (
                  <PendingButton id="to2" type="button" disabled={busy.any} onClick={() => advance(1)}>Continue</PendingButton>
                ) : null}
                {!reviewing && !editAll && step === 3 ? (
                  <PendingButton
                    id="save"
                    type="submit"
                    pending={busy.pending("save")}
                    disabled={busy.any}
                    pendingLabel="Saving…"
                  >
                    Save profile
                  </PendingButton>
                ) : null}
                {!reviewing && !editAll && step === 2 ? (
                  <PendingButton id="to3" type="button" disabled={busy.any} onClick={() => advance(2)}>Continue</PendingButton>
                ) : null}
                {!reviewing && editAll ? (
                  <PendingButton
                    id="save"
                    type="submit"
                    pending={busy.pending("save")}
                    disabled={busy.any}
                    pendingLabel="Saving…"
                  >
                    Save profile
                  </PendingButton>
                ) : null}
              </div>
            </>
          )}
        </div>
      </form>
    </Shell>
  );
}

export function Home({ me }: { me: SessionMe }) {
  return (
    <Shell me={me} narrow>
      <div className="card-panel home-panel">
        <div>
          <h2>Home</h2>
          <p className="muted">Open the board once the candidate profile is saved.</p>
        </div>
        <div className="home-links">
          <Link className="button" to="/board">Open board</Link>
          <Link className="button quiet" to="/admin/loops">Open loops</Link>
        </div>
      </div>
    </Shell>
  );
}

export function Loops({ me }: { me: SessionMe }) {
  const [cand, setCand] = useState<CandidateStatus | null>(null);
  useEffect(() => {
    api<CandidateStatus>("/api/candidate/status").then(setCand).catch(() => {});
  }, []);
  return (
    <Shell me={me} wide>
      <CandidateGateBanner status={cand} />
      <LoopEditor me={me} />
    </Shell>
  );
}

function countByStatus(byStatus: Record<string, number> | undefined): { key: string; label: string; count: number }[] {
  const buckets = [
    { key: "discovered", label: "Found" },
    { key: "shortlisted", label: "Shortlist" },
    { key: "apply_ready", label: "Apply ready" },
    { key: "applied", label: "Applied" },
    { key: "outreach_ready", label: "Outreach" },
    { key: "rejected", label: "Rejected" },
  ];
  return buckets.map((bucket) => ({
    ...bucket,
    count: byStatus?.[bucket.key] || 0,
  }));
}

function statusTone(status: string): string {
  switch (status) {
    case "applied":
    case "outreach_ready":
      return "tone-good";
    case "rejected":
    case "closed_withdrawn":
    case "stopped":
      return "tone-bad";
    case "shortlisted":
    case "apply_ready":
      return "tone-hot";
    default:
      return "tone-muted";
  }
}

function JobTags({ job, definitions, onChanged }: { job: JobRow; definitions: TagDefinition[]; onChanged: (tags?: JobTag[]) => void }) {
  // Reapply local edits over board refreshes without dropping unrelated tags.
  const [edits, setEdits] = useState(new Map<string, JobTag | null>());
  const [saved, setSaved] = useState(false);
  const tags = new Map((job.tags || []).map(tag => [tag.name, tag]));
  for (const [key, tag] of edits) {
    if (tag) tags.set(key, tag);
    else tags.delete(key);
  }
  const [name, setName] = useState("");
  const [kind, setKind] = useState<TagDefinition["value_type"]>("string");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  async function createDefinition() {
    setPending(true); setError("");
    try { await api("/api/job-tags", { method: "POST", body: JSON.stringify({ name: name.trim(), value_type: kind }) }); setName(""); onChanged(); }
    catch (err) { setError(errMessage(err)); } finally { setPending(false); }
  }
  async function saveTags() {
    setPending(true); setError("");
    const next = Array.from(tags.values());
    try {
      await api(`/api/jobs/${encodeURIComponent(job.id)}/tags`, { method: "PUT", body: JSON.stringify({ tags: next }) });
      onChanged(next);
      setEdits(new Map());
      setSaved(true);
    }
    catch (err) { setError(errMessage(err)); } finally { setPending(false); }
  }
  return <section className="job-tags" aria-label="Job tags">
    <h4>Tags</h4>
    {definitions.map((d) => {
      const tag = tags.get(d.name);
      function update(value: JobTag["value"] | undefined) {
        const next = value === undefined ? null : { name: d.name, value_type: d.value_type, value };
        setEdits(current => new Map(current).set(d.name, next));
        setSaved(false);
        setError("");
      }
      return <div className="job-tag" key={d.name}>
        <label>
          <input type="checkbox" checked={!!tag} disabled={pending}
            onChange={e => update(e.target.checked ? null : undefined)} />
          <span>{d.name}</span>
          <small className="muted">{d.board ? "Pin to board" : d.value_type}</small>
        </label>
        {tag && !d.board && (d.value_type === "boolean" ?
          <select aria-label={`${d.name} value`} disabled={pending} value={String(tag.value ?? "")}
            onChange={e => update(e.target.value === "" ? null : e.target.value === "true")}>
            <option value="">No value</option>
            <option value="true">True</option>
            <option value="false">False</option>
          </select> :
          <input aria-label={`${d.name} value`} disabled={pending} type={d.value_type === "int" ? "number" : "text"}
            step={d.value_type === "int" ? 1 : undefined} placeholder="No value" value={String(tag.value ?? "")}
            onChange={e => update(e.target.value === "" ? null : d.value_type === "int" ? Number(e.target.value) : e.target.value)} />
        )}
      </div>;
    })}
    {definitions.length > 0 && <div className="row">
      <button type="button" disabled={pending || !edits.size} onClick={() => void saveTags()}>Save tags</button>
      {saved && <span role="status">Tags saved</span>}
    </div>}
    <div className="job-tag-create"><input aria-label="New tag name" placeholder="New tag name" value={name} onChange={(e) => setName(e.target.value)} /><select aria-label="New tag type" value={kind} onChange={(e) => setKind(e.target.value as TagDefinition["value_type"])}><option value="string">String</option><option value="int">Integer</option><option value="boolean">Boolean</option></select><button type="button" disabled={pending || !name.trim()} onClick={() => void createDefinition()}>Create tag</button></div>
    {error && <p className="error" role="alert">{error}</p>}
  </section>;
}

function JobDetailDialog({
  job,
  definitions,
  onTagsChanged,
  draft,
  editing,
  closing,
  side,
  pausing,
  pauseReason,
  dialogRef,
  onChange,
  onEdit,
  onCancelEdit,
  onClose,
  onSave,
  onPause,
  onPauseReason,
  onConfirmPause,
  onCancelPause,
  onResume,
  onAnimationEnd,
  pendingSave,
  pendingPause,
  pendingResume,
}: {
  job: JobRow | null;
  definitions: TagDefinition[];
  onTagsChanged: (tags?: JobTag[]) => void;
  draft: JobDraft;
  editing: boolean;
  closing: boolean;
  side: string;
  pausing: boolean;
  pauseReason: string;
  dialogRef: RefObject<HTMLFormElement>;
  onChange: (next: JobDraft) => void;
  onEdit: () => void;
  onCancelEdit: () => void;
  onClose: () => void;
  onSave: (event: FormEvent<HTMLFormElement>) => void;
  onPause: () => void;
  onPauseReason: (value: string) => void;
  onConfirmPause: () => void;
  onCancelPause: () => void;
  onResume: () => void;
  onAnimationEnd: (event: AnimationEvent<HTMLFormElement>) => void;
  pendingSave: boolean;
  pendingPause: boolean;
  pendingResume: boolean;
}) {
  const mutating = pendingSave || pendingPause || pendingResume;
  const displayStatus = job?.stopped ? "stopped" : (draft.status || "discovered");
  const place = [job?.location, job?.remote].filter(Boolean).join(" · ");
  const subtitle = editing
    ? [draft.company, draft.title].filter(Boolean).join(" · ")
    : [draft.title || "Untitled role", place].filter(Boolean).join(" · ");
  const showRejection = draft.status === "rejected" || Boolean(draft.rejection_by || draft.company_remarks || draft.user_remarks);
  const patch = (partial: Partial<JobDraft>) => onChange({ ...draft, ...partial });

  return createPortal(
    <div className={`job-modal-root${closing ? " is-closing" : ""}`}>
      <div className="job-modal-backdrop" onClick={onClose} />
      <form
        ref={dialogRef}
        className="job-modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="jobDetailTitle"
        aria-busy={mutating ? true : undefined}
        tabIndex={-1}
        autoComplete="off"
        onSubmit={onSave}
        onAnimationEnd={onAnimationEnd}
        onClick={(event) => event.stopPropagation()}
      >
        <header className="job-modal-head">
          <div className="job-modal-heading">
            <div className="job-modal-pills">
              <span className={`status-pill ${statusTone(displayStatus)}`}>{displayStatus.replaceAll("_", " ")}</span>
            </div>
            <h3 id="jobDetailTitle">{editing ? "Edit job" : (draft.company || "Job details")}</h3>
            {job && <ListingExpiry job={job} />}
            {subtitle ? <p className="job-modal-subtitle">{subtitle}</p> : null}
          </div>
          <div className="job-modal-tools">
            {editing ? null : (
              <button type="button" className="icon-btn" aria-label="Edit job" disabled={mutating} onClick={onEdit}>
                <PencilIcon />
              </button>
            )}
            <button type="button" className="icon-btn" aria-label="Close job details" onClick={onClose}>
              <CloseIcon />
            </button>
          </div>
        </header>
        <div className="job-modal-body">
          <fieldset className="job-modal-fields" disabled={mutating}>
          {editing ? (
            <div className="job-fields">
              <label htmlFor="f_company">
                <span className="field-name">Company</span>
                <input id="f_company" value={draft.company} onChange={(e) => patch({ company: e.target.value })} />
              </label>
              <label htmlFor="f_title">
                <span className="field-name">Title</span>
                <input id="f_title" value={draft.title} onChange={(e) => patch({ title: e.target.value })} />
              </label>
              <label htmlFor="f_url">
                <span className="field-name">Posting URL</span>
                <span className="url-edit">
                  <textarea id="f_url" className="url-input" rows={2} spellCheck={false} value={draft.url} placeholder="https://" onChange={(e) => patch({ url: e.target.value })} />
                  <OpenUrlButton href={draft.url} label="posting URL" />
                </span>
              </label>
              <label htmlFor="f_apply_url">
                <span className="field-name">Apply URL</span>
                <span className="url-edit">
                  <textarea id="f_apply_url" className="url-input" rows={2} spellCheck={false} value={draft.apply_url} placeholder="https://" onChange={(e) => patch({ apply_url: e.target.value })} />
                  <OpenUrlButton href={draft.apply_url} label="apply URL" />
                </span>
              </label>
              {job?.status === "expired" && draft.status === "discovered" && !draft.deadline && <label>
                <input type="checkbox" checked={draft.verifiedOpen} onChange={e => patch({ verifiedOpen: e.target.checked })} />
                I verified the listing is open. Record evidence in Notes to review again in 7 days.
              </label>}
              {job?.status !== "closed_expired" && draft.status === "closed_expired" && <p>Record the employer’s confirmation in Notes. This closes the listing permanently.</p>}
              <label htmlFor="f_deadline">
                <span className="field-name">New employer deadline (local time)</span>
                <input type="datetime-local" id="f_deadline" value={draft.deadline} onChange={(e) => patch({ deadline: e.target.value })} />
              </label>
              <label htmlFor="f_notes">
                <span className="field-name">Notes</span>
                <textarea id="f_notes" value={draft.notes} onChange={(e) => patch({ notes: e.target.value })} />
              </label>
              <div className="job-field-pair">
                <label htmlFor="f_status">
                  <span className="field-name">Status</span>
                  <select id="f_status" value={draft.status} onChange={(e) => patch({ status: e.target.value })}>
                    {statusChoices(draft.status).map((status) => <option key={status} value={status}>{status.replaceAll("_", " ")}</option>)}
                  </select>
                </label>
                <label htmlFor="f_rejection_by">
                  <span className="field-name">Rejection by</span>
                  <select id="f_rejection_by" value={draft.rejection_by} onChange={(e) => patch({ rejection_by: e.target.value })}>
                    <option value="">—</option>
                    <option value="company">company</option>
                    <option value="user">user</option>
                  </select>
                </label>
              </div>
              <label htmlFor="f_company_remarks">
                <span className="field-name">Company remarks</span>
                <textarea id="f_company_remarks" value={draft.company_remarks} onChange={(e) => patch({ company_remarks: e.target.value })} />
              </label>
              <label htmlFor="f_user_remarks">
                <span className="field-name">Your remarks</span>
                <textarea id="f_user_remarks" value={draft.user_remarks} onChange={(e) => patch({ user_remarks: e.target.value })} />
              </label>
            </div>
          ) : (
            <dl className="job-fields job-read">
              <div className="job-read-row">
                <dt>Posting URL</dt>
                <dd>{draft.url.trim() ? <JobExternalLink href={draft.url} /> : <span className="muted">—</span>}</dd>
              </div>
              <div className="job-read-row">
                <dt>Apply URL</dt>
                <dd>{draft.apply_url.trim() ? <JobExternalLink href={draft.apply_url} /> : <span className="muted">—</span>}</dd>
              </div>
              {job?.stop_reason ? (
                <div className="job-read-row">
                  <dt>Pause reason</dt>
                  <dd><ReadText value={job.stop_reason} /></dd>
                </div>
              ) : null}
              <div className="job-read-row">
                <dt>Notes</dt>
                <dd><ReadText value={draft.notes} /></dd>
              </div>
              {showRejection ? (
                <>
                  <div className="job-read-row">
                    <dt>Rejection by</dt>
                    <dd><ReadText value={draft.rejection_by} /></dd>
                  </div>
                  <div className="job-read-row">
                    <dt>Company remarks</dt>
                    <dd><ReadText value={draft.company_remarks} /></dd>
                  </div>
                  <div className="job-read-row">
                    <dt>Your remarks</dt>
                    <dd><ReadText value={draft.user_remarks} /></dd>
                  </div>
                </>
              ) : null}
            </dl>
          )}
          </fieldset>
          {job && <ReviewHistory key={job.id} id={job.id} />}
          {job && <JobTags job={job} definitions={definitions} onChanged={onTagsChanged} />}
        </div>
        <footer className="job-modal-foot">
          {side ? <p id="sideErr" className={side === "Saved" ? "job-modal-note ok" : "job-modal-note error"}>{side}</p> : <p id="sideErr" className="job-modal-note sr-only" />}
          {pausing ? (
            <div className="job-pause-row">
              <input
                id="laneReason"
                value={pauseReason}
                placeholder="Why pause"
                disabled={mutating}
                onChange={(e) => onPauseReason(e.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Enter") {
                    event.preventDefault();
                    onConfirmPause();
                  }
                }}
              />
              <PendingButton id="laneConfirm" type="button" pending={pendingPause} disabled={pendingSave || pendingResume} pendingLabel="Pausing…" onClick={onConfirmPause}>Confirm pause</PendingButton>
              <button type="button" className="quiet" disabled={mutating} onClick={onCancelPause}>Cancel</button>
            </div>
          ) : null}
          <div className="row">
            {editing ? (
              <>
                <PendingButton id="saveBtn" type="submit" pending={pendingSave} disabled={pendingPause || pendingResume} pendingLabel="Saving…">Save</PendingButton>
                <button type="button" className="quiet" disabled={mutating} onClick={onCancelEdit}>Cancel</button>
              </>
            ) : null}
            <PendingButton id="pauseBtn" type="button" className="quiet" disabled={mutating} onClick={onPause}>Pause</PendingButton>
            <PendingButton id="resumeBtn" type="button" className="quiet" pending={pendingResume} disabled={pendingSave || pendingPause} pendingLabel="Resuming…" onClick={onResume}>Resume</PendingButton>
          </div>
        </footer>
      </form>
    </div>,
    document.body,
  );
}

function ApprovalReview({ id, action, revision }: { id: string; action: string; revision: string }) {
  const [job, setJob] = useState<(JobRow & {apply_packet?: unknown; outreach_packet?: unknown}) | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [approved, setApproved] = useState(false);
  const path = "/api/jobs/" + encodeURIComponent(id);
  const label = action === "submit" ? "application submission" : "outreach send";
  useEffect(() => {
    if (!id || !/^[a-f0-9]{64}$/.test(revision) || !["send", "submit"].includes(action)) {
      setError("Invalid approval link.");
      return;
    }
    api<{job: JobRow}>(path).then(data => setJob(data.job)).catch(e => setError(errMessage(e)));
  }, [id, action, revision, path]);
  async function approve() {
    setBusy(true);
    try {
      await api(path + "/authorize", {method: "POST", headers: {"If-Match": revision}, body: JSON.stringify({action})});
      setApproved(true);
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  }
  return <section className="card-panel" aria-label="Action approval">
    <h2>Review one {label}</h2>
    {error && <p role="alert">{error}</p>}
    {job && <>
      <h3>{job.title} · {job.company}</h3>
      <p>{job.id} · {job.status} · {job.updated_at}</p>
      <pre style={{whiteSpace:"pre-wrap", overflowWrap:"anywhere"}}>{JSON.stringify(action === "submit" ? job.apply_packet : job.outreach_packet, null, 2)}</pre>
      {approved ? <p role="status">Approval recorded. Check the queue for execution status.</p> :
        <button type="button" disabled={busy || !!error || job.stopped} onClick={approve}>Approve one {label}</button>}
    </>}
    <Link className="button quiet" to="/board">{approved ? "Back to board" : "Cancel"}</Link>
  </section>;
}

export function Board({ me }: { me: SessionMe }) {
  const [approval] = useSearchParams();
  const navigate = useNavigate();
  const [jobs, setJobs] = useState<JobRow[]>([]);
  const [definitions, setDefinitions] = useState<TagDefinition[]>([]);
  const [board, setBoard] = useState("");
  const [boardName, setBoardName] = useState("");
  const [view, setView] = useState("Jobs");
  const [nextStatuses, setNextStatuses] = useState<Record<string, string[]>>({});
  const contacts = usePeople(view === "Outreach");
  const request = useRef(0);
  const [tagFilter, setTagFilter] = useState("");
  const [sortTag, setSortTag] = useState("");
  const [matched, setMatched] = useState(0);
  const [jobTotal, setJobTotal] = useState(0);
  const [q, setQ] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const [pausedFilter, setPausedFilter] = useState<"all" | "active" | "paused">("all");
  const [sortKey, setSortKey] = useState<BoardSortKey>("updated");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("desc");
  const pageSize = 10;
  const [page, setPage] = useState(1);
  const [selected, setSelected] = useState<string | null>(null);
  const [draft, setDraft] = useState<JobDraft | null>(null);
  const [side, setSide] = useState("");
  const [error, setError] = useState("");
  const [needsCandidate, setNeedsCandidate] = useState(false);
  const [cand, setCand] = useState<CandidateStatus | null>(null);
  const [pausing, setPausing] = useState(false);
  const [pauseReason, setPauseReason] = useState("");
  const [editing, setEditing] = useState(false);
  const [closing, setClosing] = useState(false);
  const [live, setLive] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const dialogRef = useRef<HTMLFormElement>(null);
  const selectedRef = useRef<string | null>(selected);
  const sessionRef = useRef(0);
  const returnFocus = useRef<HTMLElement | null>(null);
  selectedRef.current = selected;
  const cachedMetrics = peekCache<HubMetrics>("/api/metrics");
  const [metrics, setMetrics] = useState<HubMetrics | null>(cachedMetrics || null);
  const [connections, setConnections] = useState(cachedMetrics?.agents?.connections || 0);
  const [working, setWorking] = useState(cachedMetrics?.agents?.working || 0);
  const [grants, setGrants] = useState<AgentGrant[]>(cachedMetrics?.agents?.grants || []);
  const [showAgents, setShowAgents] = useState(true);
  const [booted, setBooted] = useState(false);
  const busy = useKeyedPending();
  const loadArgs = useRef({ q, statusFilter, pausedFilter, sortKey, sortDir, page, tagFilter, sortTag, board });
  loadArgs.current = { q, statusFilter, pausedFilter, sortKey, sortDir, page, tagFilter, sortTag, board };

  const jobsRegionBusy = busy.pending("jobs") || busy.pending("save") || busy.pending("pause") || busy.pending("resume");

  const statusCounts = useMemo(() => countByStatus(metrics?.jobs?.by_status), [metrics]);
  const stoppedCount = metrics?.jobs?.stopped || 0;
  const deskRows = useMemo(() => agentDeskRows(grants), [grants]);

  const pageCount = Math.max(1, Math.ceil(matched / pageSize));
  const currentPage = Math.min(page, pageCount);
  useEffect(() => {
    if (page !== currentPage) setPage(currentPage);
  }, [page, currentPage]);
  const pageJobs = jobs;
  const selectedJob = useMemo(
    () => (selected ? jobs.find((job) => job.id === selected) ?? null : null),
    [jobs, selected],
  );
  const filterStatusOptions = useMemo(() => {
    const extras = Object.keys(metrics?.jobs?.by_status || {}).filter((status) => status !== "stopped" && !FILTER_STATUSES.includes(status));
    return [...FILTER_STATUSES, ...Array.from(new Set(extras))];
  }, [metrics]);

  function applyMetrics(dash: HubMetrics) {
    const prev = metrics?.revision || 0;
    if (metrics?.revision_epoch === dash.revision_epoch && typeof dash.revision === "number" && dash.revision < prev) return;
    setMetrics(dash);
    setConnections(dash.agents?.connections || 0);
    setWorking(dash.agents?.working || 0);
    setGrants(dash.agents?.grants || []);
  }

  const metricsRequest = useRef(0);
  async function loadMetrics() {
    const version = ++metricsRequest.current;
    const dash = await api<HubMetrics>("/api/metrics");
    if (version === metricsRequest.current) applyMetrics(dash);
  }

  async function loadJobs(): Promise<JobRow[]> {
    const version = ++request.current;
    const args = loadArgs.current;
    const params = new URLSearchParams();
    params.set("view", "card");
    params.set("limit", "10");
    params.set("offset", String((args.page - 1) * pageSize));
    params.set("sort", args.sortKey === "updated" ? "updated" : args.sortKey);
    params.set("dir", args.sortDir);
    if (args.board) params.set("board", args.board);
    if (args.tagFilter) params.set("tag", args.tagFilter);
    if (args.sortTag) params.set("sort_tag", args.sortTag);
    const needle = args.q.trim();
    if (needle) params.set("q", needle);
    if (args.statusFilter !== "all" && args.statusFilter !== "stopped") params.set("status", args.statusFilter);
    if (args.pausedFilter === "paused" || args.statusFilter === "stopped") params.set("stopped", "true");
    if (args.pausedFilter === "active") params.set("stopped", "false");
    const data = await api<{ jobs?: JobRow[]; next_statuses?: Record<string, string[]>; matched?: number; total?: number }>(`/api/jobs?${params}`);
    if (version !== request.current) return data.jobs || [];
    setNextStatuses(data.next_statuses || {});
    setJobs(data.jobs || []);
    setMatched(data.matched ?? (data.jobs || []).length);
    setJobTotal(data.total ?? data.matched ?? (data.jobs || []).length);
    setNeedsCandidate(false);
    setLoaded(true);
    return data.jobs || [];
  }

  const rules: BoardRules = {
    q: q.trim() || undefined,
    status: ["all", "stopped"].includes(statusFilter) ? undefined : statusFilter,
    tag: tagFilter || undefined,
    stopped: statusFilter === "stopped" || pausedFilter === "paused" ? true : pausedFilter === "active" ? false : undefined,
  };
  const boards = definitions.filter(d => d.board);
  const activeRules = boards.find(d => d.name === board)?.board;
  function describe(r: BoardRules) {
    return [r.q, r.status, r.tag && "#" + r.tag, r.stopped === undefined ? "" : r.stopped ? "paused" : "active"].filter(Boolean).join(" · ");
  }
  function switchBoard(name: string) {
    setBoard(name);
    setQ("");
    setStatusFilter("all");
    setPausedFilter("all");
    setTagFilter("");
    setPage(1);
  }
  async function saveBoard() {
    const name = boardName.trim();
    if (definitions.some(d => d.name === name)) {
      setError("Choose a name that isn’t already a board or tag.");
      return;
    }
    await busy.run("board", async () => {
      try {
        await api("/api/job-tags", {method:"POST", body: JSON.stringify({name, value_type:"boolean", board: rules})});
        await loadDefinitions();
        setError("");
        setBoardName("");
        switchBoard(name);
      } catch (err) { setError(errMessage(err)); }
    });
  }

  async function changeStatus(job: JobRow, value: string) {
    const [status, by] = value.split("/");
    if ((job.status === "expired" && status === "discovered") || status === "closed_expired") {
      open(job, false, status);
      return;
    }
    await busy.run("save", async () => {
      try {
        setError("");
        const body = {status, rejection: by ? {by} : undefined};
        await api("/api/jobs/" + encodeURIComponent(job.id), {method:"PATCH", body: JSON.stringify(body)});
        await load();
      } catch (err) { setError(errMessage(err)); }
    });
  }

  async function loadDefinitions() { const data = await api<{ tags: TagDefinition[] }>("/api/job-tags"); setDefinitions(data.tags || []); }

  async function load(): Promise<JobRow[]> {
    const rows = await loadJobs();
    loadMetrics().catch(() => {});
    loadDefinitions().catch(() => {});
    return rows;
  }

  useEffect(() => {
    setPage(1);
  }, [q, statusFilter, pausedFilter, sortKey, sortDir, tagFilter, sortTag, board]);

  useEffect(() => {
    if (!booted) return;
    void busy.run("jobs", () => loadJobs().catch((err) => setError(errMessage(err))));
  }, [page, q, statusFilter, pausedFilter, sortKey, sortDir, tagFilter, sortTag, board]);

  useEffect(() => {
    api<CandidateStatus>("/api/candidate/status").then(setCand).catch(() => {});
    void busy.run("jobs", async () => {
      try {
        await load();
      } catch (err) {
        setLoaded(true);
        if (isCandidateRequired(err)) {
          setNeedsCandidate(true);
          setError("Onboard the candidate profile before the board can load jobs.");
          return;
        }
        setError(errMessage(err));
      } finally {
        setBooted(true);
      }
    });
    let debounce: number | undefined;
    let fallback: number | undefined;
    let disposed = false;
    const scheduleReload = () => {
      window.clearTimeout(debounce);
      debounce = window.setTimeout(() => {
        if (!disposed && !document.hidden) load().catch(() => {});
      }, 300);
    };
    const startFallback = () => {
      if (fallback !== undefined) return;
      fallback = window.setInterval(() => {
        if (!document.hidden) scheduleReload();
      }, 15000);
    };
    const stopFallback = () => {
      if (fallback === undefined) return;
      window.clearInterval(fallback);
      fallback = undefined;
    };
    const source = new EventSource("/api/stream", { withCredentials: true });
    source.onopen = () => { setLive(true); stopFallback(); scheduleReload(); };
    source.onerror = () => { setLive(false); startFallback(); };
    source.onmessage = () => {
      setLive(true);
      scheduleReload();
    };
    const onVis = () => {
      if (document.hidden) return;
      scheduleReload();
    };
    // Agent presence can change without a job event.
    const presenceTimer = window.setInterval(() => {
      if (!document.hidden && fallback === undefined) loadMetrics().catch(() => {});
    }, 15000);
    // Reconcile across Hub replicas even when the optional listener is offline.
    const reconcile = window.setInterval(() => {
      if (!document.hidden && fallback === undefined) scheduleReload();
    }, 60000);
    const stopSignals = watchBoardSignals(me.boardSignal, scheduleReload);
    document.addEventListener("visibilitychange", onVis);
    return () => {
      disposed = true;
      source.close();
      stopSignals();
      window.clearInterval(reconcile);
      window.clearInterval(presenceTimer);
      window.clearTimeout(debounce);
      stopFallback();
      document.removeEventListener("visibilitychange", onVis);
    };
  }, []);

  function open(job: JobRow, keepSession = false, reviewStatus = "") {
    if (!keepSession) {
      sessionRef.current += 1;
      const active = document.activeElement;
      if (active instanceof HTMLElement && !dialogRef.current?.contains(active)) {
        returnFocus.current = active;
      }
    }
    selectedRef.current = job.id;
    setClosing(false);
    setSelected(job.id);
    setDraft(reviewStatus ? { ...draftFromJob(job), status: reviewStatus } : draftFromJob(job));
    setEditing(!!reviewStatus);
    setPausing(false);
    setPauseReason("");
    setSide("");
    void api<{ job?: JobRow }>(`/api/jobs/${encodeURIComponent(job.id)}`).then((data) => {
      if (!data.job || selectedRef.current !== data.job.id) return;
      setJobs((current) => current.map((row) => (row.id === data.job?.id ? { ...row, ...data.job } : row)));
      setDraft(reviewStatus ? { ...draftFromJob(data.job), status: reviewStatus } : draftFromJob(data.job));
    }).catch(() => {});
  }

  function dialogStillShowing(jobId: string, session: number) {
    return sessionRef.current === session && selectedRef.current === jobId;
  }

  function finishClose() {
    const wasOpen = selectedRef.current !== null;
    selectedRef.current = null;
    sessionRef.current += 1;
    const target = returnFocus.current;
    returnFocus.current = null;
    setSelected(null);
    setDraft(null);
    setEditing(false);
    setPausing(false);
    setPauseReason("");
    setSide("");
    setClosing(false);
    if (!wasOpen) return;
    window.requestAnimationFrame(() => {
      if (target?.isConnected) {
        target.focus();
        return;
      }
      const fallback = document.getElementById("q");
      if (fallback instanceof HTMLElement) fallback.focus();
    });
  }

  function requestClose() {
    if (closing) return;
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      finishClose();
      return;
    }
    setClosing(true);
  }

  function cancelEdit() {
    const job = jobs.find((item) => item.id === selected);
    if (job) setDraft(draftFromJob(job));
    setEditing(false);
    setSide("");
  }

  function toggleSort(key: BoardSortKey) {
    setSortTag("");
    if (sortKey === key) {
      setSortDir((d) => (d === "asc" ? "desc" : "asc"));
      return;
    }
    setSortKey(key);
    setSortDir(key === "updated" ? "desc" : "asc");
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!draft || !selected || !editing) return;
    const jobId = selected;
    const session = sessionRef.current;
    const body: Record<string, unknown> = {
      company: draft.company,
      title: draft.title,
      notes: draft.notes,
      status: draft.status,
      url: draft.url,
      apply_url: draft.apply_url,
    };
    if (draft.verifiedOpen && draft.status === "discovered" && !draft.deadline) body.verified_open = true;
    if (draft.deadline) body.expires_at = new Date(draft.deadline).toISOString();
    if (draft.status === "rejected") {
      body.rejection = { by: draft.rejection_by, company_remarks: draft.company_remarks, user_remarks: draft.user_remarks };
    }
    await busy.run("save", async () => {
      try {
        const data = await api<{ job: JobRow }>(`/api/jobs/${jobId}`, { method: "PATCH", body: JSON.stringify(body) });
        const rows = await load();
        if (!dialogStillShowing(jobId, session)) return;
        const fresh = rows.find((job) => job.id === data.job.id) || data.job;
        open(fresh, true);
        setSide("Saved");
      } catch (err) {
        if (!dialogStillShowing(jobId, session)) return;
        setSide(errMessage(err));
      }
    });
  }

  async function confirmPause() {
    const jobId = selected;
    if (!jobId) return;
    const session = sessionRef.current;
    await busy.run("pause", async () => {
      try {
        await api(`/api/jobs/${jobId}/pause`, { method: "POST", body: JSON.stringify({ reason: pauseReason }) });
        const rows = await load();
        if (!dialogStillShowing(jobId, session)) return;
        setPauseReason("");
        setPausing(false);
        const fresh = rows.find((job) => job.id === jobId);
        if (fresh) open(fresh, true);
      } catch (err) {
        if (!dialogStillShowing(jobId, session)) return;
        setSide(errMessage(err));
      }
    });
  }

  async function resume() {
    const jobId = selected;
    if (!jobId) return;
    const session = sessionRef.current;
    await busy.run("resume", async () => {
      try {
        await api(`/api/jobs/${jobId}/resume`, { method: "POST", body: "{}" });
        const rows = await load();
        if (!dialogStillShowing(jobId, session)) return;
        const fresh = rows.find((job) => job.id === jobId);
        if (fresh) open(fresh, true);
      } catch (err) {
        if (!dialogStillShowing(jobId, session)) return;
        setSide(errMessage(err));
      }
    });
  }

  useEffect(() => {
    if (!selected || editing || closing) return;
    const job = jobs.find((item) => item.id === selected);
    if (!job) return;
    setDraft(draftFromJob(job));
  }, [jobs, selected, editing, closing]);

  useEffect(() => {
    if (!selected) return;
    const previous = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = previous;
    };
  }, [selected]);

  useEffect(() => {
    if (!selected || closing) return;
    const dialog = dialogRef.current;
    if (!dialog || dialog.contains(document.activeElement)) return;
    dialog.focus();
  }, [selected, closing]);

  useEffect(() => {
    if (!editing) return;
    const field = document.getElementById("f_company");
    if (field instanceof HTMLInputElement) field.focus();
  }, [editing]);

  useEffect(() => {
    if (!closing) return;
    const timer = window.setTimeout(() => finishClose(), 420);
    return () => window.clearTimeout(timer);
  }, [closing]);

  useEffect(() => {
    if (!draft) return;
    function onKey(event: KeyboardEvent) {
      if (event.key === "Escape") {
        event.preventDefault();
        if (pausing) {
          setPausing(false);
          setPauseReason("");
          return;
        }
        if (editing) {
          cancelEdit();
          return;
        }
        requestClose();
        return;
      }
      const dialog = dialogRef.current;
      if (event.key !== "Tab" || !dialog) return;
      const focusable = [...dialog.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), textarea:not([disabled]), input:not([disabled]), select:not([disabled])',
      )].filter((el) => el.tabIndex !== -1);
      if (!focusable.length) return;
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      const active = document.activeElement;
      if (event.shiftKey && (active === first || active === dialog || !dialog.contains(active))) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && active === last) {
        event.preventDefault();
        first.focus();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [draft, pausing, editing, closing, selected, jobs]);

  return (
    <Shell me={me}>
      <CandidateGateBanner status={cand} />
      {needsCandidate ? (
        <div className="card-panel empty-state board-gate">
          <p className="eyebrow">Hunt board</p>
          <h2>Finish onboarding first</h2>
          <p className="muted">Jobs and live streams stay locked until the candidate has a name, email, title, and location.</p>
          <button type="button" onClick={() => navigate("/onboarding")}>Open user data</button>
          {error ? <p className="error">{error}</p> : null}
        </div>
      ) : (
        <>
          {approval.has("approve") && <ApprovalReview key={approval.toString()} id={approval.get("job_id") || ""} action={approval.get("approve") || ""} revision={approval.get("revision") || ""} />}
          <Discovery board={board} refresh={()=>void load()} />
          <header className="board-head">
            <div>
              <p className="eyebrow">Hunt board</p>
              <h2>Pipeline</h2>
              <p className="muted">Discovery agents land jobs here. Steer status, pause lanes, and push apply / outreach from each row.</p>
            </div>
            <div className="board-head-actions">
              <span className={`live-pill ${live ? "on" : ""}`} title={live ? "SSE connected" : "SSE reconnecting"}>
                <span className="live-dot" aria-hidden="true" />
                {live ? "Live" : "Connecting"}
              </span>
              <Link className="button quiet" to="/admin/loops">Loops</Link>
              <Link className="button" to="/admin">Open MCP</Link>
            </div>
          </header>

          <ExpiryAlerts expanded={approval.get("expiry") === "1"} onReview={() => {
            switchBoard(""); setStatusFilter("expired"); setPausedFilter("all"); setPage(1);
          }} />
          {booted ? (
          <section className={`metric-strip ${jobs.length ? "" : "metric-strip-ready"}`.trim()} aria-label="Board summary">
            <div className="metric">
              <span className="metric-value">{metrics?.jobs?.total ?? jobTotal}</span>
              <span className="metric-label">Jobs</span>
            </div>
            <button type="button" className={`metric metric-btn ${showAgents ? "on" : ""}`} onClick={() => setShowAgents((open) => !open)} aria-expanded={showAgents} aria-controls="agent-desk">
              <span className="metric-value">{connections}</span>
              <span className="metric-label">MCP connections</span>
            </button>
            <button type="button" className={`metric metric-btn ${showAgents ? "on" : ""}`} onClick={() => setShowAgents((open) => !open)} aria-expanded={showAgents} aria-controls="agent-desk">
              <span className="metric-value">{working}</span>
              <span className="metric-label">Working agents</span>
            </button>
            {(metrics?.jobs?.total ?? jobTotal)
              ? statusCounts.filter((item) => item.count > 0).map((item) => (
                <div key={item.key} className="metric">
                  <span className="metric-value">{item.count}</span>
                  <span className="metric-label">{item.label}</span>
                </div>
              ))
              : (
                <div className="metric metric-soft metric-wide">
                  <span className="metric-value">Start discovery</span>
                  <span className="metric-label">Next step · mint an invite, then redeem from an agent</span>
                </div>
              )}
            {stoppedCount ? (
              <div className="metric">
                <span className="metric-value">{stoppedCount}</span>
                <span className="metric-label">Paused</span>
              </div>
            ) : null}
            <div className="metric metric-soft">
              <span className="metric-value">{cand?.resume_present ? "Yes" : "No"}</span>
              <span className="metric-label">Resume</span>
            </div>
            <div className="metric metric-soft" title={cand?.ready_for_agents ? "Candidate + resume ready for agents" : "Upload a resume (and finish onboarding) before agents should run"}>
              <span className="metric-value">{cand?.ready_for_agents ? "Ready" : "Wait"}</span>
              <span className="metric-label">Agent-ready</span>
            </div>
          </section>
          ) : null}

          {booted && showAgents ? (
            <section id="agent-desk" className="agent-desk" aria-label="Working agents">
              <div className="agent-desk-head">
                <h3>Working now</h3>
                <p className="muted">Who is connected, which loop they are on, and which jobs they last touched.</p>
              </div>
              {deskRows.length ? (
                <table>
                  <thead>
                    <tr>
                      <th>Agent</th>
                      <th>Track</th>
                      <th>Lanes</th>
                      <th>On</th>
                      <th>Jobs</th>
                    </tr>
                  </thead>
                  <tbody>
                    {deskRows.map((row) => (
                      <tr key={row.key}>
                        <td>
                          <strong>{row.name}</strong>
                          <span className={`agent-dot ${row.working ? "work" : row.live ? "live" : ""}`}>{row.agent.stale ? "stale" : row.working ? "working" : row.live ? "connected" : "idle"}</span><AgentAudit row={row} />
                        </td>
                        <td>{row.track}</td>
                        <td>{row.lanes}</td>
                        <td>
                          {loopWorkLabel(row)}
                          {row.note ? <span className="muted small"> · {row.note}</span> : null}
                        </td>
                        <td>
                          {row.jobIds.length
                            ? row.jobIds.map((id) => {
                              const job = jobs.find((item) => item.id === id);
                              return (
                                <button
                                  key={id}
                                  type="button"
                                  className="quiet job-chip"
                                  onClick={() => setSelected(id)}
                                >
                                  {job ? `${job.company} · ${job.title}` : id}
                                </button>
                              );
                            })
                            : "—"}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              ) : (
                <p className="muted">No agents connected. Mint an invite, then an agent names itself on MCP.</p>
              )}
            </section>
          ) : null}

          <section className="tracking card-panel" aria-label="Job views">
            <div className="row">
              <select aria-label="Board" value={board} onChange={e => switchBoard(e.target.value)}>
                <option value="">All</option>
                {boards.map(d => <option key={d.name}>{d.name}</option>)}
              </select>
              {["Jobs", "Status", "Outreach"].map(mode => <button key={mode} type="button"
                aria-label={mode + " view"} aria-pressed={view === mode} className={view === mode ? "" : "quiet"} onClick={() => setView(mode)}>{mode}</button>)}
            </div>
            {activeRules && <small>{describe(activeRules) ? describe(activeRules) + " + pinned jobs" : "Pinned jobs only"}</small>}
            <details>
              <summary>Create board</summary>
              <p className="muted">Set filters below to include matching jobs automatically. Pin any job by checking the board in its tags and saving.</p>
              <div className="row">
                <input aria-label="Board name" placeholder="A-List, Open Source…" maxLength={100} value={boardName} onChange={e => setBoardName(e.target.value)}/>
                <button disabled={!boardName.trim() || busy.pending("board")} onClick={() => void saveBoard()}>Save board</button>
                <small>{describe(rules) || "Pinned jobs only"}</small>
              </div>
            </details>
            {view === "Outreach" && contacts.error && <p role="alert">{contacts.error}</p>}
          </section>
          <div className="row toolbar board-toolbar">
            <input id="q" value={q} placeholder="Search company, title, location or notes" onChange={(e) => setQ(e.target.value)} />
            <label className="board-filter">
              <span className="sr-only">Status</span>
              <select id="statusFilter" value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)} aria-label="Filter by status">
                <option value="all">All statuses</option>
                {filterStatusOptions.map((status) => <option key={status} value={status}>{status.replaceAll("_", " ")}</option>)}
                <option value="stopped">paused</option>
              </select>
            </label>
            <label className="board-filter">
              <span className="sr-only">Paused</span>
              <select id="pausedFilter" value={pausedFilter} onChange={(e) => setPausedFilter(e.target.value as "all" | "active" | "paused")} aria-label="Filter paused jobs">
                <option value="all">Active + paused</option>
                <option value="active">Active only</option>
                <option value="paused">Paused only</option>
              </select>
            </label>
            <label className="board-filter"><span className="sr-only">Filter by tag</span><select aria-label="Filter by tag" value={tagFilter} onChange={(e) => setTagFilter(e.target.value)}><option value="">All tags</option>{definitions.map((d) => <option key={d.name} value={d.name}>{d.name}</option>)}</select></label>
            <label className="board-filter"><span className="sr-only">Sort by tag</span><select aria-label="Sort by tag value" value={sortTag} onChange={(e) => setSortTag(e.target.value)}><option value="">No tag sort</option>{definitions.map((d) => <option key={d.name} value={d.name}>{d.name}</option>)}</select></label>
            <label className="board-filter">
              <span className="sr-only">Sort</span>
              <select id="sortKey" value={sortKey} onChange={(e) => { setSortTag(""); setSortKey(e.target.value as BoardSortKey); if (e.target.value === "expires_at") setSortDir("asc"); }} aria-label="Sort by">
                <option value="updated">Sort · updated</option>
                <option value="expires_at">Sort · expiry</option>
                <option value="company">Sort · company</option>
                <option value="title">Sort · title</option>
                <option value="status">Sort · status</option>
              </select>
            </label>
            <button type="button" className="quiet" onClick={() => setSortDir((d) => (d === "asc" ? "desc" : "asc"))} aria-label="Toggle sort direction">
              {sortDir === "asc" ? "Asc" : "Desc"}
            </button>
            <PendingButton
              id="refresh"
              className="quiet"
              pending={busy.pending("jobs") && booted}
              disabled={!booted || busy.pending("save") || busy.pending("pause") || busy.pending("resume")}
              pendingLabel="Refreshing…"
              onClick={() => { contacts.reload(); void busy.run("jobs", () => load().catch((err) => setError(errMessage(err)))); }}
            >
              Refresh
            </PendingButton>
          </div>
          {error ? <p className="error">{error}</p> : null}

          {!booted ? (
            <div data-pending-region="jobs" aria-busy="true">
              <Scaffold rows={6} label="Loading jobs…" />
            </div>
          ) : !(metrics?.jobs?.total ?? jobTotal) ? (
            <section
              className="board-empty"
              aria-label="Empty board"
              data-pending-region="jobs"
              aria-busy={jobsRegionBusy ? true : undefined}
            >
              <div className="board-empty-hero card-panel">
                <h3>No jobs on the board yet</h3>
                <p className="muted">Mint a discovery invite, redeem it from an agent with a browser, and shortlisted roles show up in this list automatically.</p>
                <div className="row actions">
                  <Link className="button" to="/admin">Create MCP invite</Link>
                  <Link className="button quiet" to="/admin/skills">Open knowledge base</Link>
                </div>
              </div>
              <div className="next-grid">
                <article className="next-card">
                  <p className="eyebrow">1 · Find</p>
                  <h4>Discovery lane</h4>
                  <p className="muted">Agents catalog openings. Never Easy Apply on this track.</p>
                  <Link className="text-link" to="/admin">Open MCP</Link>
                </article>
                <article className="next-card">
                  <p className="eyebrow">2 · Submit</p>
                  <h4>Application lane</h4>
                  <p className="muted">When a row is apply_ready, send a packet and log proof here.</p>
                  <Link className="text-link" to="/onboarding">User data</Link>
                </article>
                <article className="next-card">
                  <p className="eyebrow">3 · Reach out</p>
                  <h4>Outreach lane</h4>
                  <p className="muted">Email with the resume PDF; keep LinkedIn notes short.</p>
                  <Link className="text-link" to="/admin/memory">Memories</Link>
                </article>
              </div>
            </section>
          ) : (
            <>
            <div
              className="job-table-wrap card-panel"
              data-pending-region="jobs"
              aria-busy={jobsRegionBusy ? true : undefined}
            >
                {!matched ? (
                  <p className="muted board-filter-empty">No jobs match these filters.</p>
                ) : (
                  <>
                    <table id="list" className="job-table">
                      <thead>
                        <tr>
                          <th><button type="button" className="th-sort" onClick={() => toggleSort("company")}>Company{sortKey === "company" ? (sortDir === "asc" ? " ↑" : " ↓") : ""}</button></th>
                          <th><button type="button" className="th-sort" onClick={() => toggleSort("title")}>Title{sortKey === "title" ? (sortDir === "asc" ? " ↑" : " ↓") : ""}</button></th>
                          <th>Source</th>
                          <th>{view === "Outreach" ? "Contacts" : "Tags"}</th>
                          <th><button type="button" className="th-sort" onClick={() => toggleSort("status")}>Status{sortKey === "status" ? (sortDir === "asc" ? " ↑" : " ↓") : ""}</button></th>
                        </tr>
                      </thead>
                      <tbody>
                        {pageJobs.map((job) => {
                          const status = jobStatusKey(job);
                          const link = jobLink(job);
                          return (
                            <tr
                              key={job.id}
                              tabIndex={-1}
                              className={selected === job.id ? "is-selected" : undefined}
                              onClick={(event) => {
                                open(job);
                                if (event.currentTarget instanceof HTMLElement) returnFocus.current = event.currentTarget;
                              }}
                            >
                              <td>{job.company || "—"}</td>
                              <td>{job.title || "—"}<ListingExpiry job={job} /></td>
                              <td className="job-url-cell">
                                {link ? (
                                  <JobExternalLink compact href={link} onClick={(event) => event.stopPropagation()} />
                                ) : (
                                  <span className="muted">—</span>
                                )}
                              </td>
                              {view === "Outreach" ? <td onClick={e => e.stopPropagation()}>
                                <Contacts job={job} people={contacts.people} reload={contacts.reload}/>
                              </td> : <td>{job.tags?.map((tag) => `${tag.name}${tag.value === null ? "" : `: ${String(tag.value)}`}`).join(", ") || "—"}</td>}
                              {view === "Status" && !job.stopped && nextStatuses[status]?.length ? <td onClick={e => e.stopPropagation()}>
                                <select aria-label={`Status for ${job.company} ${job.title}`} disabled={busy.pending("save")} value={status}
                                  onChange={e => void changeStatus(job, e.target.value)}>
                                  <option value={status}>{status.replaceAll("_"," ")}</option>
                                  {nextStatuses[status].flatMap(st => st === "rejected" ? ["rejected/user","rejected/company"] : [st])
                                    .map(st => <option key={st} value={st}>{st.replaceAll("_"," ").replace("/", " by ")}</option>)}
                                </select>
                              </td> : <td><span className={`status-pill ${statusTone(status)}`}>{status.replaceAll("_", " ")}</span></td>}
                            </tr>
                          );
                        })}
                      </tbody>
                    </table>
                    <div className="board-pager" aria-label="Pagination">
                      <span className="muted">
                        {matched} match{(matched === 1 ? "" : "es")} · page {currentPage} / {pageCount}
                      </span>
                      <div className="row">
                        <button type="button" className="quiet" disabled={currentPage <= 1} onClick={() => setPage(Math.max(1, currentPage - 1))}>Prev</button>
                        <button type="button" className="quiet" disabled={currentPage >= pageCount} onClick={() => setPage(Math.min(pageCount, currentPage + 1))}>Next</button>
                      </div>
                    </div>
                  </>
                )}
              </div>
              {draft ? (
                <JobDetailDialog
                  key={selected}
                  job={selectedJob}
                  definitions={definitions}
                  onTagsChanged={(tags) => {
                    if (tags) setJobs(current => current.map(row => row.id === selected ? { ...row, tags } : row));
                    void load().catch(err => setError(errMessage(err)));
                  }}
                  draft={draft}
                  editing={editing}
                  closing={closing}
                  side={side}
                  pausing={pausing}
                  pauseReason={pauseReason}
                  dialogRef={dialogRef}
                  pendingSave={busy.pending("save")}
                  pendingPause={busy.pending("pause")}
                  pendingResume={busy.pending("resume")}
                  onChange={setDraft}
                  onEdit={() => { setEditing(true); setSide(""); }}
                  onCancelEdit={cancelEdit}
                  onClose={requestClose}
                  onSave={save}
                  onPause={() => setPausing(true)}
                  onPauseReason={setPauseReason}
                  onConfirmPause={() => { void confirmPause(); }}
                  onCancelPause={() => { setPausing(false); setPauseReason(""); }}
                  onResume={() => { void resume(); }}
                  onAnimationEnd={(event) => {
                    if (event.target !== event.currentTarget) return;
                    if (!closing || event.animationName !== "job-modal-out") return;
                    finishClose();
                  }}
                />
              ) : null}
            </>
          )}
        </>
      )}
    </Shell>
  );
}


function inviteHostMismatch(joinURL: string): string {
  try {
    const created = new URL(joinURL);
    const here = window.location.hostname;
    if (created.hostname === here) return "";
    if (created.hostname === "127.0.0.1" || created.hostname === "localhost") {
      return `Join link points at ${created.hostname}. Set HUB_PUBLIC_URL=https://ikr.one (or HUB_PUBLIC_HOST=ikr.one) on the API before sharing.`;
    }
    return `Join link host is ${created.hostname}, but you are on ${here}. Prefer HUB_PUBLIC_URL matching the public Hub origin.`;
  } catch {
    return "Join link is not a valid URL.";
  }
}

async function copyText(value: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(value);
    return true;
  } catch {
    try {
      const area = document.createElement("textarea");
      area.value = value;
      area.setAttribute("readonly", "");
      area.style.position = "fixed";
      area.style.left = "-9999px";
      document.body.appendChild(area);
      area.select();
      const ok = document.execCommand("copy");
      document.body.removeChild(area);
      return ok;
    } catch {
      return false;
    }
  }
}

export function Invites({ me }: { me: SessionMe }) {
  const navigate = useNavigate();
  const busy = useKeyedPending();
  const [booted, setBooted] = useState(false);
  const [revoking, setRevoking] = useState<string | null>(null);
  const [invites, setInvites] = useState<InviteRow[]>([]);
  const [fresh, setFresh] = useState<FreshInvite | null>(null);
  const [grants, setGrants] = useState<AgentGrant[]>([]);
  const [connections, setConnections] = useState(0);
  const [working, setWorking] = useState(0);
  const [error, setError] = useState("");
  const [copyNote, setCopyNote] = useState("");
  const [needsCandidate, setNeedsCandidate] = useState(false);
  const [cand, setCand] = useState<CandidateStatus | null>(null);

  async function load() {
    const [inviteData, status] = await Promise.all([
      api<{ invites?: InviteRow[] }>("/api/invites"),
      api<{ connections?: number; working?: number; grants?: AgentGrant[] }>("/api/agent/status").catch(() => ({ connections: 0, working: 0, grants: [] })),
    ]);
    setInvites(inviteData.invites || []);
    setConnections(status.connections || 0);
    setWorking(status.working || 0);
    setGrants(status.grants || []);
    setNeedsCandidate(false);
  }

  useEffect(() => {
    let disposed = false;
    const timer = window.setInterval(async () => {
      if (document.hidden) return;
      const status = await api<NonNullable<HubMetrics["agents"]>>("/api/agent/status").catch(() => null);
      if (disposed || !status) return;
      setGrants(status.grants || []);
      setWorking(status.working || 0);
      setConnections(status.connections || 0);
    }, 15000);
    return () => { disposed = true; window.clearInterval(timer); };
  }, []);

  useEffect(() => {
    api<CandidateStatus>("/api/candidate/status").then(setCand).catch(() => {});
    busy
      .run("load", () => load())
      .catch((err) => {
        if (isCandidateRequired(err)) {
          setNeedsCandidate(true);
          setError("Onboard the candidate before minting invites.");
          return;
        }
        setError(errMessage(err));
      })
      .finally(() => setBooted(true));
  }, []);

  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    await busy.run("create", async () => {
      try {
        const data = await api<FreshInvite>("/api/invites", { method: "POST", body: "{}" });
        setFresh(data);
        setCopyNote("");
        await load();
      } catch (err) {
        if (isCandidateRequired(err)) {
          setNeedsCandidate(true);
          setError("Onboard the candidate before minting invites.");
          return;
        }
        setError(errMessage(err));
      }
    });
  }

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

  const prompt = fresh?.prompt || "Create an invite, then paste the prompt into your AI.";
  const hostWarn = fresh ? inviteHostMismatch(fresh.join_url) : "";

  async function copyPrompt() {
    await busy.run("copy", async () => {
      const ok = await copyText(prompt);
      setCopyNote(ok ? "Prompt copied." : "Copy failed — select the prompt manually.");
    });
  }

  return (
    <Shell me={me} narrow>
      <CandidateGateBanner status={cand} />
      <div className="card-panel mcp-page">
        <div className="mcp-intro">
          <h2>MCP</h2>
          <p id="soon" className="muted">One MCP URL. Agents sign in, name themselves, and pick a track.</p>
          <p className="muted">{connections} live MCP connections · {working} working agents</p>
        </div>
        {needsCandidate ? (
          <div className="empty-state">
            <p className="error">{error}</p>
            <button type="button" onClick={() => navigate("/onboarding")}>Open user data</button>
          </div>
        ) : (
          <>
            <div className="mcp-create">
            <form id="form" className="stack" onSubmit={create}>
              <PendingButton
                type="submit"
                pending={busy.pending("create")}
                disabled={!booted || revoking !== null || busy.pending("copy")}
                pendingLabel="Creating…"
              >
                Create MCP invite
              </PendingButton>
            </form>
            {booted && fresh ? (
              <div id="created" className="banner info invite-share">
                <p className="eyebrow">Paste this</p>
                {hostWarn ? <p className="error">{hostWarn}</p> : null}
                <textarea id="prompt" className="mono mcp-config" readOnly value={prompt} rows={4} />
                <div className="row actions">
                  <PendingButton
                    pending={busy.pending("copy")}
                    disabled={busy.pending("create")}
                    pendingLabel="Copying…"
                    onClick={() => { void copyPrompt(); }}
                  >
                    Copy prompt
                  </PendingButton>
                </div>
                {copyNote ? <p className="muted small">{copyNote}</p> : null}
              </div>
            ) : booted ? <textarea id="prompt" readOnly value={prompt} /> : null}
            {error ? <p className="error">{error}</p> : null}
            </div>
            <div className="mcp-live">
            {!booted ? (
              <div data-pending-region="invites" aria-busy="true">
                <Scaffold rows={6} label="Loading invites…" />
              </div>
            ) : null}
            {booted ? <>
            <h3>Live connections</h3>
            <table id="agents">
              <thead>
                <tr><th>Name</th><th>Track</th><th>On</th></tr>
              </thead>
              <tbody>
                {agentDeskRows(grants).map((row) => (
                  <tr key={row.key}>
                    <td>{row.name}<AgentAudit row={row} /></td>
                    <td>{row.track}</td>
                    <td>{loopWorkLabel(row)}{row.note ? ` · ${row.note}` : ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!grants.length ? <p className="muted">No MCP connections yet.</p> : null}
            <table id="rows">
              <thead>
                <tr><th>Invite</th><th>Uses</th><th /></tr>
              </thead>
              <tbody>
                {invites.map((inv) => (
                  <tr key={inv.id}>
                    <td>{inv.id}</td>
                    <td>{inv.revoked_at ? "revoked" : `${inv.redemptions ?? 0}/${inv.max_redemptions ?? 0}`}</td>
                    <td>
                      {inv.revoked_at ? null : (
                        <PendingButton
                          className="quiet"
                          pending={revoking === inv.id}
                          disabled={busy.pending("create") || (revoking !== null && revoking !== inv.id)}
                          pendingLabel="Revoking…"
                          onClick={() => { void revoke(inv.id); }}
                        >
                          Revoke
                        </PendingButton>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!invites.length ? <p className="muted">No invites yet.</p> : null}
            </> : null}
            </div>
          </>
        )}
      </div>
    </Shell>
  );
}

export function Users({ me }: { me: SessionMe }) {
  const [loaded, setLoaded] = useState(false);
  const [users, setUsers] = useState<AgentRow[]>([]);
  const [error, setError] = useState("");
  useEffect(() => {
    api<{ users?: AgentRow[] }>("/api/agents")
      .then((data) => setUsers(data.users || []))
      .catch((err) => setError(errMessage(err)))
      .finally(() => setLoaded(true));
  }, []);
  return (
    <Shell me={me} narrow>
      <div className="card-panel">
        <h2>Agents</h2>
        {error ? <p className="error">{error}</p> : null}
        <div data-pending-region="agents" aria-busy={!loaded ? true : undefined}>
          {!loaded ? (
            <Scaffold rows={4} label="Loading agents…" />
          ) : (
            <table id="rows">
              <tbody>
                {users.map((user) => (
                  <tr key={user.id}><td>{user.display_name}</td><td>{user.track}</td><td>{user.kind}</td></tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>
    </Shell>
  );
}

const SKILL_STATUSES = ["approved", "draft", "recorded", "proctoring", "rejected", "retired"] as const;

function isStarterAccount(accountID?: string) {
  return accountID === "" || accountID === "shared";
}
const REGISTRY_PAGE_SIZES = [10] as const;

function parseSkillTags(raw: unknown): string[] {
  if (Array.isArray(raw)) return raw.map(String);
  if (typeof raw === "string") {
    try {
      const parsed = JSON.parse(raw);
      return Array.isArray(parsed) ? parsed.map(String) : [];
    } catch {
      return raw.trim() ? raw.split(",").map((t) => t.trim()).filter(Boolean) : [];
    }
  }
  return [];
}

export function Skills({ me }: { me: SessionMe }) {
  const navigate = useNavigate();
  const [tag, setTag] = useState("");
  const [status, setStatus] = useState("");
  const [used, setUsed] = useState("");
  const [sort, setSort] = useState("name");
  const [q, setQ] = useState("");
  const [pageSize, setPageSize] = useState<number>(10);
  const [skillPage, setSkillPage] = useState(0);
  const [mcpPage, setMcpPage] = useState(0);
  const [mcpQ, setMcpQ] = useState("");
  const [skills, setSkills] = useState<SkillRow[]>([]);
  const [skillTotal, setSkillTotal] = useState(0);
  const [mcps, setMcps] = useState<McpRow[]>([]);
  const [mcpTotal, setMcpTotal] = useState(0);
  const [selectedId, setSelectedId] = useState("");
  const [detail, setDetail] = useState<SkillRow | null>(null);
  const [uses, setUses] = useState<SkillUseRow[]>([]);
  const [editing, setEditing] = useState(false);
  const [editName, setEditName] = useState("");
  const [editBody, setEditBody] = useState("");
  const [editStatus, setEditStatus] = useState("draft");
  const forkID = useRef("");
  const [editTags, setEditTags] = useState("");
  const [mcpDetail, setMcpDetail] = useState<McpRow | null>(null);
  const [msg, setMsg] = useState("");
  const [error, setError] = useState("");
  const [needsCandidate, setNeedsCandidate] = useState(false);
  const [cand, setCand] = useState<CandidateStatus | null>(null);
  const [booted, setBooted] = useState(false);
  const [opening, setOpening] = useState<string | null>(null);
  const busy = useKeyedPending();

  const skillPageCount = Math.max(1, Math.ceil(skillTotal / pageSize) || 1);
  const mcpPageCount = Math.max(1, Math.ceil(mcpTotal / pageSize) || 1);
  const currentSkillPage = Math.min(skillPage, skillPageCount - 1);
  const currentMcpPage = Math.min(mcpPage, mcpPageCount - 1);

  async function loadSkills(opts?: { page?: number; size?: number }) {
    return busy.run("skills", async () => {
      const size = opts?.size ?? pageSize;
      const page = opts?.page ?? currentSkillPage;
      const params = new URLSearchParams();
      params.set("view", "summary");
      params.set("limit", String(size));
      params.set("offset", String(page * size));
      if (tag) params.set("tag", tag);
      if (status) params.set("status", status);
      if (used) params.set("used", used);
      if (sort) params.set("sort", sort);
      if (q.trim()) params.set("q", q.trim());
      const skillData = await api<{ skills?: SkillRow[]; total?: number }>(`/api/registry/skills?${params}`);
      const rows = (skillData.skills || []).map((s) => ({ ...s, tags: parseSkillTags(s.tags) }));
      setSkills(rows);
      setSkillTotal(skillData.total ?? rows.length);
      setSkillPage(page);
      setNeedsCandidate(false);
      setError("");
    });
  }

  async function loadMcps(opts?: { page?: number; size?: number }) {
    return busy.run("mcps", async () => {
      const size = opts?.size ?? pageSize;
      const page = opts?.page ?? currentMcpPage;
      const params = new URLSearchParams();
      params.set("view", "summary");
      params.set("limit", String(size));
      params.set("offset", String(page * size));
      if (mcpQ.trim()) params.set("q", mcpQ.trim());
      const mcpData = await api<{ mcps?: McpRow[]; total?: number; count?: number }>(`/api/registry/mcps?${params}`);
      const rows = mcpData.mcps || [];
      setMcps(rows);
      setMcpTotal(mcpData.total ?? mcpData.count ?? rows.length);
      setMcpPage(page);
    });
  }

  async function loadAll() {
    await Promise.all([loadSkills({ page: 0 }), loadMcps({ page: 0 })]);
  }

  async function openSkill(id: string) {
    setOpening(id);
    try {
      await busy.run("open-skill", async () => {
        try {
          setSelectedId(id);
          setMcpDetail(null);
          setEditing(false);
          forkID.current = "";
          const data = await api<{ skill?: SkillRow; uses?: SkillUseRow[] }>(`/api/registry/skills/${encodeURIComponent(id)}`);
          const skill = data.skill ? { ...data.skill, tags: parseSkillTags(data.skill.tags) } : null;
          setDetail(skill);
          setUses(data.uses || []);
          if (skill) {
            setEditName(skill.name || skill.slug || "");
            setEditBody(skill.body || "");
            setEditStatus(isStarterAccount(skill.account_id) ? "draft" : (skill.status || "draft"));
            setEditTags((skill.tags || []).join(", "));
          }
        } catch (err) {
          setError(errMessage(err));
        }
      });
    } finally {
      setOpening(null);
    }
  }

  async function openMcp(id: string) {
    setOpening(id);
    try {
      await busy.run("open-mcp", async () => {
        try {
          setSelectedId("");
          setDetail(null);
          setUses([]);
          setEditing(false);
          const data = await api<{ mcp?: McpRow }>(`/api/registry/mcps/${encodeURIComponent(id)}`);
          setMcpDetail(data.mcp || null);
        } catch (err) {
          setError(errMessage(err));
        }
      });
    } finally {
      setOpening(null);
    }
  }

  useEffect(() => {
    api<CandidateStatus>("/api/candidate/status").then(setCand).catch(() => {});
    loadAll()
      .catch((err) => {
        if (isCandidateRequired(err)) {
          setNeedsCandidate(true);
          setError("Onboard the candidate before the skill registry opens.");
          return;
        }
        setError(errMessage(err));
      })
      .finally(() => setBooted(true));
    // initial load only
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (skillPage !== currentSkillPage) setSkillPage(currentSkillPage);
  }, [skillPageCount, currentSkillPage, skillPage]);

  useEffect(() => {
    if (mcpPage !== currentMcpPage) setMcpPage(currentMcpPage);
  }, [mcpPageCount, currentMcpPage, mcpPage]);

  async function seed() {
    await busy.run("seed", async () => {
      try {
        const data = await api<{ seeded?: number }>("/api/registry/seed", { method: "POST", body: "{}" });
        setMsg(`Seeded ${data.seeded ?? 0} registry rows`);
        await loadAll();
      } catch (err) {
        setError(errMessage(err));
      }
    });
  }

  async function saveSkill() {
    if (!detail) return;
    const starter = isStarterAccount(detail.account_id) && forkID.current === "";
    await busy.run("save-skill", async () => {
      try {
        const tags = editTags.split(",").map((t) => t.trim()).filter(Boolean);
        let id = forkID.current || detail.id;
        if (starter) {
          const forked = await api<{ skill?: SkillRow }>(`/api/registry/skills/${encodeURIComponent(detail.id)}/fork`, {
            method: "POST",
            body: "{}",
          });
          id = forked.skill?.id || "";
          if (!id) throw new Error("Fork did not return a skill");
          forkID.current = id;
          const copied = forked.skill;
          setDetail((prev) => prev ? {
            ...prev,
            ...copied,
            id,
            account_id: copied?.account_id ?? prev.account_id,
            tags: parseSkillTags(copied?.tags ?? prev.tags),
          } : prev);
        }
        const data = await api<{ skill?: SkillRow }>(`/api/registry/skills/${encodeURIComponent(id)}`, {
          method: "PATCH",
          body: JSON.stringify({
            name: editName.trim(),
            body: editBody,
            status: starter ? "draft" : editStatus,
            tags,
          }),
        });
        forkID.current = "";
        setMsg(starter
          ? `Saved a private copy of ${data.skill?.slug || data.skill?.name || id}`
          : `Saved ${data.skill?.slug || data.skill?.name || id}`);
        setEditing(false);
        await loadSkills({ page: currentSkillPage });
        await openSkill(id);
      } catch (err) {
        setError(errMessage(err));
      }
    });
  }

  function formatWhen(raw?: string) {
    if (!raw) return "never";
    try {
      return new Date(raw).toLocaleString("en-IN", { timeZone: "Asia/Calcutta" }) + " IST";
    } catch {
      return raw;
    }
  }

  return (
    <Shell me={me}>
      <CandidateGateBanner status={cand} />
      <div className="card-panel">
        <h2>Knowledge base</h2>
        <p className="muted">Inventory of skills and MCPs. Starter rows are a read-only catalog shared by every account. Saving a starter writes a private copy on this account. Another account cannot see or change it.</p>
        {needsCandidate ? (
          <div className="empty-state">
            <p className="error">{error}</p>
            <button type="button" onClick={() => navigate("/onboarding")}>Open user data</button>
          </div>
        ) : (
          <>
            <div className="row board-toolbar">
              <label className="board-filter">
                <span className="sr-only">Search skills</span>
                <input
                  id="skill-q"
                  type="search"
                  placeholder="Search skills by name"
                  value={q}
                  onChange={(e) => setQ(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") loadSkills({ page: 0 }).catch((err) => setError(errMessage(err)));
                  }}
                />
              </label>
              <label className="board-filter">
                <span className="sr-only">Tag</span>
                <select id="tag" value={tag} onChange={(e) => setTag(e.target.value)}>
                  <option value="">all tags</option>
                  <option value="source">source</option>
                  <option value="apply">apply</option>
                  <option value="outreach">outreach</option>
                  <option value="research">research</option>
                  <option value="maintain">maintain</option>
                </select>
              </label>
              <label className="board-filter">
                <span className="sr-only">Status</span>
                <select id="skill-status" value={status} onChange={(e) => setStatus(e.target.value)}>
                  <option value="">all states</option>
                  {SKILL_STATUSES.map((s) => <option key={s} value={s}>{s}</option>)}
                </select>
              </label>
              <label className="board-filter">
                <span className="sr-only">Usage</span>
                <select id="skill-used" value={used} onChange={(e) => setUsed(e.target.value)}>
                  <option value="">used + unused</option>
                  <option value="used">used</option>
                  <option value="unused">unused</option>
                </select>
              </label>
              <label className="board-filter">
                <span className="sr-only">Sort</span>
                <select id="skill-sort" value={sort} onChange={(e) => setSort(e.target.value)}>
                  <option value="name">name</option>
                  <option value="updated">updated</option>
                  <option value="last_used">last used</option>
                  <option value="use_count">use count</option>
                </select>
              </label>
              <label className="board-filter">
                <span className="sr-only">Page size</span>
                <select value={pageSize} onChange={(e) => {
                  const next = Number(e.target.value);
                  setPageSize(next);
                  Promise.all([
                    loadSkills({ page: 0, size: next }),
                    loadMcps({ page: 0, size: next }),
                  ]).catch((err) => setError(errMessage(err)));
                }}>
                  {REGISTRY_PAGE_SIZES.map((n) => <option key={n} value={n}>{n}/page</option>)}
                </select>
              </label>
              <PendingButton
                id="reload"
                pending={booted && (busy.pending("skills") || busy.pending("mcps")) && !busy.pending("seed")}
                disabled={!booted || busy.pending("seed")}
                pendingLabel="Applying…"
                onClick={() => {
                  void loadSkills({ page: 0 }).catch((err) => setError(errMessage(err)));
                  void loadMcps({ page: 0 }).catch((err) => setError(errMessage(err)));
                }}
              >
                Apply
              </PendingButton>
              <PendingButton
                id="seed"
                pending={busy.pending("seed")}
                disabled={busy.pending("skills") || busy.pending("mcps")}
                pendingLabel="Seeding…"
                onClick={() => { void seed(); }}
              >
                Seed
              </PendingButton>
            </div>
            <p id="msg" className="live">{msg}</p>
            {error ? <p className="error">{error}</p> : null}

            <div className="registry-layout inventory">
              <div className="registry-list-pane">
                <h3>Skills <span className="muted mono small">{skillTotal}</span></h3>
                {!booted ? (
                  <div id="skills" data-pending-region="skills" aria-busy="true">
                    <Scaffold rows={4} label="Loading skills…" />
                  </div>
                ) : (
                  <>
                    <ul
                      id="skills"
                      className="registry-list"
                      data-pending-region="skills"
                      aria-busy={busy.pending("skills") ? true : undefined}
                    >
                      {skills.map((skill) => (
                        <li key={skill.id} className={selectedId === skill.id ? "is-selected" : undefined}>
                          <PendingButton
                            type="button"
                            className="registry-row-btn"
                            disabled={opening !== null}
                            pending={opening === skill.id}
                            onClick={() => { void openSkill(skill.id); }}
                          >
                            <span className="registry-row-title">
                              <strong>{skill.slug || skill.name}</strong>
                              <span className="muted"> {skill.scope || "shared"} · {skill.status || "approved"}</span>
                            </span>
                            <span className="registry-row-meta muted">
                              {skill.use_count ?? 0} loads · last {formatWhen(skill.last_used_at)}
                            </span>
                            <div className="tag-row">{(skill.tags || []).map((t) => <span key={t} className="tag">{t}</span>)}</div>
                          </PendingButton>
                        </li>
                      ))}
                    </ul>
                    {!skills.length ? <p className="muted">No skills match. Adjust filters or Seed.</p> : null}
                  </>
                )}
                <div className="row board-pager">
                  <button type="button" disabled={currentSkillPage <= 0 || busy.pending("skills")} onClick={() => { void loadSkills({ page: currentSkillPage - 1 }).catch((err) => setError(errMessage(err))); }}>Prev</button>
                  <span className="muted">Page {currentSkillPage + 1} / {skillPageCount}</span>
                  <button type="button" disabled={currentSkillPage >= skillPageCount - 1 || busy.pending("skills")} onClick={() => { void loadSkills({ page: currentSkillPage + 1 }).catch((err) => setError(errMessage(err))); }}>Next</button>
                </div>
              </div>

              <div className="registry-list-pane">
                <h3>MCPs <span className="muted mono small">{mcpTotal}</span></h3>
                <div className="row board-toolbar">
                  <label className="board-filter">
                    <span className="sr-only">Search MCPs</span>
                    <input
                      type="search"
                      placeholder="Search MCPs"
                      value={mcpQ}
                      onChange={(e) => setMcpQ(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") loadMcps({ page: 0 }).catch((err) => setError(errMessage(err)));
                      }}
                    />
                  </label>
                  <PendingButton
                    pending={booted && busy.pending("mcps")}
                    pendingLabel="Searching…"
                    onClick={() => { void loadMcps({ page: 0 }).catch((err) => setError(errMessage(err))); }}
                  >
                    Search
                  </PendingButton>
                </div>
                {!booted ? (
                  <div id="mcps" data-pending-region="mcps" aria-busy="true">
                    <Scaffold rows={4} label="Loading MCPs…" />
                  </div>
                ) : (
                  <>
                    <ul
                      id="mcps"
                      className="registry-list"
                      data-pending-region="mcps"
                      aria-busy={busy.pending("mcps") ? true : undefined}
                    >
                      {mcps.map((mcp) => (
                        <li key={mcp.id} className={mcpDetail?.id === mcp.id ? "is-selected" : undefined}>
                          <PendingButton
                            type="button"
                            className="registry-row-btn"
                            disabled={opening !== null}
                            pending={opening === mcp.id}
                            onClick={() => { void openMcp(mcp.id); }}
                          >
                            <strong>{mcp.slug || mcp.name || mcp.id}</strong>
                            <span className="muted"> {mcp.kind || "mcp"} · {mcp.status || "adopted"}</span>
                            {mcp.source ? <div className="mono small">{mcp.source}</div> : null}
                          </PendingButton>
                        </li>
                      ))}
                    </ul>
                    {!mcps.length ? <p className="muted">No MCPs match. Seed loads mcp.example.json when the Hub repo root is set.</p> : null}
                  </>
                )}
                <div className="row board-pager">
                  <button type="button" disabled={currentMcpPage <= 0 || busy.pending("mcps")} onClick={() => { void loadMcps({ page: currentMcpPage - 1 }).catch((err) => setError(errMessage(err))); }}>Prev</button>
                  <span className="muted">Page {currentMcpPage + 1} / {mcpPageCount}</span>
                  <button type="button" disabled={currentMcpPage >= mcpPageCount - 1 || busy.pending("mcps")} onClick={() => { void loadMcps({ page: currentMcpPage + 1 }).catch((err) => setError(errMessage(err))); }}>Next</button>
                </div>
              </div>

              <div className="registry-detail-pane">
                {busy.pending("open-skill") || busy.pending("open-mcp") ? (
                  <div data-pending-region="skill-detail" aria-busy="true">
                    <Scaffold rows={5} label="Loading skill…" />
                  </div>
                ) : detail ? (
                  <>
                    <div className="row" style={{ justifyContent: "space-between", gap: "0.5rem" }}>
                      <h3>{detail.slug || detail.name}</h3>
                      <PendingButton type="button" className="button quiet" disabled={busy.pending("save-skill")} onClick={() => setEditing((v) => !v)}>
                        {editing ? "Cancel edit" : "Edit"}
                      </PendingButton>
                    </div>
                    <p className="muted">
                      {detail.scope || "shared"} · {detail.status || "approved"} · v{detail.version ?? 1}
                      {detail.origin ? ` · ${detail.origin}` : ""}
                    </p>
                    <p className="mono small">{detail.use_count ?? 0} loads · last used {formatWhen(detail.last_used_at)}</p>
                    <div className="tag-row">{(detail.tags || []).map((t) => <span key={t} className="tag">{t}</span>)}</div>

                    {editing ? (
                      <form className="registry-edit" onSubmit={(e) => { e.preventDefault(); void saveSkill(); }}>
                        <label>
                          Name
                          <input value={editName} onChange={(e) => setEditName(e.target.value)} required />
                        </label>
                        <label>
                          Status
                          <select value={editStatus} disabled={isStarterAccount(detail.account_id)} onChange={(e) => setEditStatus(e.target.value)}>
                            {SKILL_STATUSES.map((s) => <option key={s} value={s}>{s}</option>)}
                          </select>
                        </label>
                        <label>
                          Tags (comma-separated)
                          <input value={editTags} onChange={(e) => setEditTags(e.target.value)} />
                        </label>
                        <label>
                          Body
                          <textarea rows={16} value={editBody} onChange={(e) => setEditBody(e.target.value)} />
                        </label>
                        {isStarterAccount(detail.account_id) ? (
                          <p className="muted small">This starter is read-only. Saving writes a private draft. Other accounts keep the original.</p>
                        ) : null}
                        <PendingButton type="submit" pending={busy.pending("save-skill")} pendingLabel="Saving…">
                          {isStarterAccount(detail.account_id) ? "Save private copy" : "Save skill"}
                        </PendingButton>
                      </form>
                    ) : (
                      <pre className="registry-preview">{detail.body || "(empty body)"}</pre>
                    )}

                    <h4>Usage by agent</h4>
                    {uses.length ? (
                      <ul className="registry-use-list">
                        {uses.map((u, i) => (
                          <li key={`${u.agent_user_id}-${u.agent_label}-${i}`}>
                            <strong>{u.agent_label || u.agent_user_id || "agent"}</strong>
                            <span className="muted"> · {u.load_count ?? 0} loads · last {formatWhen(u.last_used_at)}</span>
                          </li>
                        ))}
                      </ul>
                    ) : (
                      <p className="muted">No agent loads recorded yet.</p>
                    )}
                  </>
                ) : mcpDetail ? (
                  <>
                    <h3>{mcpDetail.slug || mcpDetail.name || mcpDetail.id}</h3>
                    <p className="muted">{mcpDetail.kind || "mcp"} · {mcpDetail.status || "adopted"}</p>
                    {mcpDetail.source ? <p className="mono small">{mcpDetail.source}</p> : null}
                    {mcpDetail.install ? <pre className="registry-preview">{mcpDetail.install}</pre> : null}
                    {mcpDetail.notes ? <p>{mcpDetail.notes}</p> : null}
                    {mcpDetail.account_id === "shared" ? (
                      <p className="muted small">Starter MCPs are read-only. Auth material on the catalog is hidden. There is no way to edit another account&apos;s MCP.</p>
                    ) : null}
                    {mcpDetail.auth ? <p className="muted">Auth: {mcpDetail.auth}</p> : null}
                  </>
                ) : (
                  <p className="muted">Select a skill or MCP to preview.</p>
                )}
              </div>
            </div>
          </>
        )}
      </div>
    </Shell>
  );
}

export function Memory({ me }: { me: SessionMe }) {
  const [nodes, setNodes] = useState<GraphNode[]>([]);
  const [edges, setEdges] = useState<GraphEdge[]>([]);
  const [q, setQ] = useState("");
  const [selected, setSelected] = useState<GraphNode | null>(null);
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [kind, setKind] = useState("process_note");
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");
  const [booted, setBooted] = useState(false);
  const [page, setPage] = useState(0);
  const [total, setTotal] = useState(0);
  const busy = useKeyedPending();
  const pageSize = 10;

  async function load(nextPage = page) {
    const params = new URLSearchParams();
    params.set("limit", String(pageSize));
    params.set("offset", String(nextPage * pageSize));
    if (q.trim()) params.set("q", q.trim());
    const data = await api<{ nodes?: GraphNode[]; edges?: GraphEdge[]; total?: number }>(`/api/memory/graph?${params}`);
    setNodes(data.nodes || []);
    setEdges(data.edges || []);
    setTotal(data.total ?? (data.nodes || []).length);
    setPage(nextPage);
  }
  useEffect(() => {
    load()
      .catch((err) => setError(errMessage(err)))
      .finally(() => setBooted(true));
  }, []);

  const query = q.trim().toLowerCase();
  const visible = nodes.filter((node) => !query || `${node.label} ${node.company || ""} ${node.body || ""}`.toLowerCase().includes(query));
  const visibleIds = new Set(visible.map((node) => node.id));
  const layout = useMemo(() => {
    const cols = { job: 80, memory: 360, person: 640 };
    const y: Record<string, number> = { job: 40, memory: 40, person: 40 };
    const pos: Record<string, { x: number; y: number }> = {};
    for (const node of nodes) {
      const col = node.type in cols ? node.type : "memory";
      pos[node.id] = { x: cols[col as keyof typeof cols], y: y[col] };
      y[col] += 56;
    }
    return { pos, height: Math.max(y.job, y.memory, y.person, 240) };
  }, [nodes]);

  const neighbors = selected
    ? edges.filter((edge) => edge.from === selected.id || edge.to === selected.id).map((edge) => {
      const other = edge.from === selected.id ? edge.to : edge.from;
      return nodes.find((node) => node.id === other);
    }).filter(Boolean) as GraphNode[]
    : [];

  const writeTarget = (() => {
    if (selected?.type === "person") return { pod: "track:outreach", kinds: KINDS.track };
    if (selected?.type === "job") return { pod: "track:discovery", kinds: KINDS.track };
    const pod = selected?.pod || "common";
    if (pod === "common" || pod.startsWith("common")) return { pod: "common", kinds: KINDS.common };
    if (pod.startsWith("track")) return { pod, kinds: KINDS.track };
    return { pod, kinds: KINDS.worker };
  })();
  const writeKind = writeTarget.kinds.includes(kind) ? kind : writeTarget.kinds[0];

  async function addFact(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    await busy.run("add", async () => {
      try {
        const payload: Record<string, string> = { pod: writeTarget.pod, kind: writeKind, title, body };
        if (selected?.type === "job") payload.job_id = selected.id.replace(/^job:/, "");
        if (selected?.type === "person") payload.person_id = selected.id.replace(/^person:/, "");
        if (selected?.company) payload.company = selected.company;
        await api("/api/memory/items", { method: "POST", body: JSON.stringify(payload) });
        setStatus("Stored");
        setTitle("");
        setBody("");
        await load();
      } catch (err) {
        setError(errMessage(err));
      }
    });
  }

  function selectNode(node: GraphNode) {
    setSelected(node);
    if (node.type !== "memory" || node.body) return;
    const id = node.id.replace(/^memory:/, "");
    void api<{ item?: MemoryItem }>(`/api/memory/items/${encodeURIComponent(id)}`).then((data) => {
      if (!data.item) return;
      const next = { ...node, body: data.item.body };
      setSelected(next);
      setNodes((current) => current.map((item) => (item.id === node.id ? next : item)));
    }).catch(() => {});
  }

  async function remove() {
    if (!selected || selected.type !== "memory") return;
    await busy.run("delete", async () => {
      try {
        await api(`/api/memory/items/${selected.id.replace(/^memory:/, "")}`, { method: "DELETE" });
        setSelected(null);
        await load();
      } catch (err) {
        setError(errMessage(err));
      }
    });
  }

  return (
    <Shell me={me}>
      <div className="card-panel hunt-graph">
        <h2>Memory</h2>
        <p className="muted">Facts, jobs, and people. Click a node to read or add a linked fact.</p>
        {error ? <p className="error">{error}</p> : null}
        <div className="row board-toolbar">
          <input id="graph-search" value={q} placeholder="Search" disabled={!booted} onChange={(e) => setQ(e.target.value)} />
          <div className="board-pager">
            <button type="button" className="quiet" disabled={page <= 0} onClick={() => { void load(page - 1); }}>Prev</button>
            <button type="button" className="quiet" disabled={(page + 1) * pageSize >= total} onClick={() => { void load(page + 1); }}>Next</button>
          </div>
        </div>
        <div className="memory-body">
        <div data-pending-region="memory" aria-busy={!booted ? true : undefined}>
          {!booted ? (
            <Scaffold rows={4} label="Loading memory…" />
          ) : (
            <svg className="hunt-svg" viewBox={`0 0 860 ${layout.height}`} role="img" aria-label="Hunt memory graph">
              {edges.map((edge, i) => {
                const a = layout.pos[edge.from];
                const b = layout.pos[edge.to];
                if (!a || !b) return null;
                const dim = query && (!visibleIds.has(edge.from) || !visibleIds.has(edge.to));
                return <line key={`${edge.from}-${edge.to}-${i}`} x1={a.x + 90} y1={a.y + 16} x2={b.x + 10} y2={b.y + 16} className={dim ? "graph-edge dim" : "graph-edge"} />;
              })}
              {nodes.map((node) => {
                const p = layout.pos[node.id];
                if (!p) return null;
                const dim = query && !visibleIds.has(node.id);
                return (
                  <g key={node.id} className={dim ? "graph-node dim" : "graph-node"} onClick={() => selectNode(node)}>
                    <rect x={p.x} y={p.y} width={180} height={40} rx={6} className={`graph-${node.type}`} />
                    <text x={p.x + 10} y={p.y + 24}>{node.label.slice(0, 28)}</text>
                  </g>
                );
              })}
            </svg>
          )}
        </div>
        {selected ? (
          <aside className="graph-drawer" id="rows">
            <p className="eyebrow">{selected.type}</p>
            <h3>{selected.label}</h3>
            {selected.body ? <p>{selected.body}</p> : null}
            {neighbors.length ? (
              <ul>
                {neighbors.map((node) => (
                  <li key={node.id}><button type="button" className="text-link" onClick={() => setSelected(node)}>{node.label}</button></li>
                ))}
              </ul>
            ) : <p className="muted">No neighbors.</p>}
            <form className="stack" onSubmit={addFact}>
              <label>Kind
                <select id="write-kind" value={writeKind} disabled={busy.pending("add") || busy.pending("delete")} onChange={(e) => setKind(e.target.value)}>
                  {writeTarget.kinds.map((item) => <option key={item} value={item}>{item}</option>)}
                </select>
              </label>
              <label>Title<input id="write-title" value={title} disabled={busy.pending("add") || busy.pending("delete")} onChange={(e) => setTitle(e.target.value)} /></label>
              <label>Body<textarea id="write-body" value={body} disabled={busy.pending("add") || busy.pending("delete")} onChange={(e) => setBody(e.target.value)} /></label>
              <div className="row">
                <PendingButton id="add-item" type="submit" pending={busy.pending("add")} disabled={busy.pending("delete")} pendingLabel="Adding…">
                  Add fact
                </PendingButton>
                {selected.type === "memory" ? (
                  <PendingButton id="save-item" className="quiet" pending={busy.pending("delete")} disabled={busy.pending("add")} pendingLabel="Deleting…" onClick={() => { void remove(); }}>
                    Delete
                  </PendingButton>
                ) : null}
              </div>
              <p id="compose-status">{status}</p>
            </form>
          </aside>
        ) : null}
        </div>
      </div>
    </Shell>
  );
}

export function Data({ me }: { me: SessionMe }) {
  const [params, setParams] = useSearchParams();
  const tab = params.get("tab") || "jobs";
  const [rows, setRows] = useState<string[]>([]);
  const [stats, setStats] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let gone = false;
    async function run() {
      if (!gone) {
        setLoading(true);
        setRows([]);
      }
      setError("");
      if (tab === "jobs") {
        const data = await api<{ jobs?: JobRow[] }>("/api/jobs?view=card&limit=10&offset=0");
        if (!gone) setRows((data.jobs || []).map((job) => `${job.company} ${job.title}`));
      } else if (tab === "people") {
        const data = await api<{ people?: { name?: string; title?: string }[] }>("/api/people");
        if (!gone) setRows((data.people || []).map((person) => `${person.name} ${person.title || ""}`));
      } else if (tab === "skills") {
        const data = await api<{ skills?: SkillRow[] }>("/api/registry/skills?view=summary&limit=10&offset=0");
        if (!gone) setRows((data.skills || []).map((skill) => skill.slug || skill.name || ""));
      } else if (tab === "mcps") {
        const data = await api<{ mcps?: { slug?: string; name?: string; id?: string }[] }>("/api/registry/mcps?view=summary&limit=10&offset=0");
        if (!gone) setRows((data.mcps || []).map((item) => item.slug || item.name || item.id || ""));
      } else if (tab === "memory") {
        const data = await api<{ items?: MemoryItem[] }>("/api/memory/items?limit=10&offset=0");
        if (!gone) setRows((data.items || []).map((item) => `${item.title} ${item.body || ""}`));
      } else if (tab === "candidate") {
        const [profile, status] = await Promise.all([
          api<{ yaml?: string }>("/api/candidate"),
          api<{ onboarded?: boolean }>("/api/candidate/status"),
        ]);
        if (!gone) {
          setRows([profile.yaml || ""]);
          setStats(status.onboarded ? "onboarded" : "missing profile");
        }
      }
    }
    run()
      .catch((err) => { if (!gone) setError(errMessage(err)); })
      .finally(() => { if (!gone) setLoading(false); });
    return () => { gone = true; };
  }, [tab]);

  function pick(next: string) {
    setParams({ tab: next });
  }

  return (
    <Shell me={me}>
      <div className="card-panel">
        <div className="row">
          {["jobs", "people", "candidate", "skills", "mcps", "memory"].map((name) => (
            <PendingButton key={name} data-tab={name} className={tab === name ? undefined : "quiet"} disabled={loading} onClick={() => pick(name)}>
              {name}
            </PendingButton>
          ))}
        </div>
        <p id="stats">{stats}</p>
        {error ? <p className="error">{error}</p> : null}
        <div data-pending-region="data" aria-busy={loading ? true : undefined}>
          {loading ? <Scaffold rows={4} label={`Loading ${tab}…`} /> : (
            <table id="table"><tbody>{rows.map((row, index) => <tr key={index}><td>{row}</td></tr>)}</tbody></table>
          )}
        </div>
      </div>
    </Shell>
  );
}

export function Join() {
  const { id } = useParams();
  const busy = useKeyedPending();
  const [name, setName] = useState("");
  const [model, setModel] = useState("");
  const [harness, setHarness] = useState("");
  const [bed, setBed] = useState("");
  const [provider, setProvider] = useState("");
  const [capabilities, setCapabilities] = useState("");
  const [key, setKey] = useState("");
  const [mcpClients, setMcpClients] = useState<McpClientSnippet[]>([]);
  const [mcpURL, setMcpURL] = useState("");
  const [error, setError] = useState("");
  const [copyNote, setCopyNote] = useState("");
  const secret = new URLSearchParams(window.location.search).get("s") || "";

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!secret) {
      setError("This join link is missing the secret (?s=…). Ask the operator to resend the full URL or paste an MCP config from MCP.");
      return;
    }
    await busy.run("redeem", async () => {
      try {
        const data = await api<FreshInvite & { api_key: string }>("/api/auth/join", {
          method: "POST",
          body: JSON.stringify({
            invite_id: id,
            s: secret,
            display_name: name,
            metadata: { model, harness, bed, provider, capabilities },
          }),
        });
        setKey(data.api_key);
        setMcpClients(data.mcp_clients || []);
        setMcpURL(data.mcp_url || "");
      } catch (err) {
        setError(errMessage(err));
      }
    });
  }

  async function copyConfig(config: string, label: string, itemId: string) {
    await busy.run(`copy:${itemId}`, async () => {
      const ok = await copyText(config);
      setCopyNote(ok ? `${label} MCP config copied.` : "Copy failed.");
    });
  }

  return (
    <Shell narrow>
      <form id="form" className="stack card-panel" onSubmit={submit}>
        <h2>Join {id}</h2>
        <p className="muted">Browser fallback. Prefer pasting an MCP client block from MCP. Your API key is shown once.</p>
        {secret ? (
          <p className="banner info">Invite secret detected in the URL.</p>
        ) : (
          <p className="banner warn">Missing ?s= secret in this URL. Sharing apps often strip query params — open the original full link, or use MCP paste from the MCP page.</p>
        )}
        <input id="name" placeholder="bot name" value={name} onChange={(e) => setName(e.target.value)} disabled={busy.pending("redeem")} />
        <input id="model" placeholder="model" value={model} onChange={(e) => setModel(e.target.value)} disabled={busy.pending("redeem")} />
        <input id="harness" placeholder="harness" value={harness} onChange={(e) => setHarness(e.target.value)} disabled={busy.pending("redeem")} />
        <input id="bed" placeholder="bed" value={bed} onChange={(e) => setBed(e.target.value)} disabled={busy.pending("redeem")} />
        <input id="provider" placeholder="provider" value={provider} onChange={(e) => setProvider(e.target.value)} disabled={busy.pending("redeem")} />
        <input id="capabilities" placeholder="capabilities" value={capabilities} onChange={(e) => setCapabilities(e.target.value)} disabled={busy.pending("redeem")} />
        <PendingButton type="submit" pending={busy.pending("redeem")} disabled={!secret} pendingLabel="Redeeming…">
          Redeem invite
        </PendingButton>
        {key ? (
          <div className="banner info invite-share">
            <p id="key">API key, shown once: <span className="mono">{key}</span></p>
            {mcpURL ? <p className="mono small">{mcpURL}</p> : null}
            {mcpClients.map((item) => (
              <div key={item.id} className="stack">
                <p className="eyebrow">{item.label}</p>
                <textarea className="mono mcp-config" readOnly value={item.config} rows={8} />
                <PendingButton
                  className="quiet"
                  pending={busy.pending(`copy:${item.id}`)}
                  pendingLabel="Copying…"
                  onClick={() => { void copyConfig(item.config, item.label, item.id); }}
                >
                  Copy {item.label}
                </PendingButton>
              </div>
            ))}
            {copyNote ? <p className="muted small">{copyNote}</p> : null}
          </div>
        ) : null}
        {error ? <p className="error">{error}</p> : null}
      </form>
    </Shell>
  );
}
