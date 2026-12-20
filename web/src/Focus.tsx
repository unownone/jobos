import { Label, NativeDialog, Table, Button, Input, NativeSelect, Textarea } from "@unownone/destiny";
import { useEffect, useState, useRef, type ReactNode, type KeyboardEvent, type MouseEvent } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { AgentSnapshot } from "./Agents";
import { api } from "./api";
import { useDispatch } from "react-redux";
import { workspaceApi } from "./store";
import { Contacts, usePeople } from "./Outreach";
import "./focus.css";

type Row = {
  id: string;
  company: string;
  title: string;
  status: string;
  url: string;
  source?: string;
  source_kind?: string;
  stopped: boolean;
  applied?: string;
  replied: boolean;
  interview: boolean;
  due?: string;
  action?: string;
  draft: boolean;
  packet: boolean;
};
type Activity = {
  controller_id?: string;
  kind: string;
  note?: string;
  url?: string;
  at?: string;
  record_id?: string;
};
type EventRow = {
  id: number;
  ts: string;
  actor: string;
  actor_role: string;
  to_status?: string;
  fields?: Activity;
};
export type Overview = {
  jobs: Row[];
  first: number;
  next: number;
  writable: boolean;
  admin: boolean;
};
type Detail = Overview & {
  events: EventRow[] | null;
  job: Row & {
    notes?: string;
    created_at?: string;
    research?: unknown;
    proof?: unknown;
    apply_packet?: unknown;
    outreach_packet?: unknown;
  };
};
const priority = [
  "Expiring",
  "Reply",
  "Prepare",
  "Blocked",
  "Review draft",
  "Follow up",
  "Verify listing",
];
const advice = [
  "Check the application before it closes",
  "Answer the latest conversation",
  "Prepare for the interview",
  "Resolve the application blocker",
  "Check saved drafts",
  "Review threads before drafting",
  "Verify listings that may have closed",
];
const groups: Record<string, (j: Row) => boolean> = {
  "All jobs": () => true,
  Applied: (j) => !!j.applied || j.status === "applied",
  Replies: (j) => j.replied,
  Interviews: (j) => j.interview,
  "Needs attention": (j) => priority.includes(j.action || ""),
  ...Object.fromEntries(priority.map((a) => [a, (j: Row) => j.action === a])),
};
const date = (value?: string) =>
  value
    ? new Date(value).toLocaleString(undefined, {
        month: "short",
        day: "numeric",
        hour: "numeric",
        minute: "2-digit",
      })
    : "";
const boardLink = (group: string) =>
  "/board?group=" + encodeURIComponent(group);
const post = (body: object) =>
  api("/api/focus", { method: "POST", body: JSON.stringify(body) });
const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));
function Source({
  url,
  label = "Open source",
}: {
  url?: string;
  label?: string;
}) {
  if (!url || !/^https:\/\//i.test(url)) return null;
  return (
    <a
      href={url}
      target="_blank"
      rel="noopener noreferrer"
      referrerPolicy="no-referrer"
    >
      {label}{" "}
      <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
        <path
          d="M2 10L10 2M3 2H10V9"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.5"
        />
      </svg>
    </a>
  );
}
function Modal({
  close,
  children,
}: {
  close: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const d = ref.current!;
    const trigger = document.activeElement;
    d.showModal();
    return () => {
      d.close();
      // React may remove the dialog before the browser restores focus.
      if (trigger instanceof HTMLElement && trigger.isConnected) {
        trigger.focus({ preventScroll: true });
      }
    };
  }, []);
  return (
    <NativeDialog className="fx-box" ref={ref} onCancel={close}>
      <Button variant="outline" className="fx-close" onClick={close}>
        Close
      </Button>
      {children}
    </NativeDialog>
  );
}

export function Workspace({ board, owner = "" }: { board: boolean; owner?: string }) {
  const [params, setParams] = useSearchParams();
  const folder = params.get("folder") || "";
  const dispatch = useDispatch();
  const refresh = () => dispatch(workspaceApi.util.invalidateTags([{ type: "Opportunities", id: owner }]));
  const { currentData: data, error: failure, refetch } =
    workspaceApi.useOpportunitiesQuery(owner, {
      pollingInterval: 60_000,
      skipPollingIfUnfocused: true,
      refetchOnMountOrArgChange: 15,
    });
  const error = failure ? (typeof failure === "string" ? failure : failure.message) : "";
  const [timing, setTiming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [issue, setIssue] = useState("");
  if (!data)
    return error ? (
      <p role="alert">
        {error} <Link to="/onboarding">Profile</Link> ·{" "}
        <Button onClick={refetch}>Retry</Button>
      </p>
    ) : (
      <p role="status">Loading opportunities…</p>
    );
  const open = (id: string) => {
    const p = new URLSearchParams(params);
    if (id) p.set("folder", id);
    else p.delete("folder");
    setParams(p, { replace: true });
  };
  const group = params.get("group") || "All jobs";
  const queue = data.jobs
    .filter(groups["Needs attention"])
    .sort(
      (a, b) =>
        priority.indexOf(a.action!) - priority.indexOf(b.action!) ||
        (a.due || "").localeCompare(b.due || ""),
    );
  return (
    <main className="fx">
      <div className="fx-line fx-head">
        <div>
          <small>
            {new Date().toLocaleDateString(undefined, {
              weekday: "long",
              day: "numeric",
              month: "long",
              year: "numeric",
            })}
          </small>
          <h2>{board ? "Opportunity board" : "Today’s focus"}</h2>
          <p>
            {queue.length} need attention across {data.jobs.length}{" "}
            opportunities
          </p>
        </div>
        <div className="fx-tools">
          {data.admin && (
            <Button
              variant="outline"
              onClick={() => {
                setIssue("");
                setTiming(true);
              }}
            >
              Follow-up timing
            </Button>
          )}
        </div>
      </div>
      {error && <p role="alert">Refresh failed · {error}</p>}
      {board ? (
        <Bulk
          key={group}
          data={data}
          group={group}
          open={open}
          refresh={refresh}
        />
      ) : (
        <Dashboard data={data} queue={queue} open={open} />
      )}
      {folder && (
        <Folder
          key={folder}
          id={folder}
          close={() => open("")}
          refresh={refresh}
        />
      )}
      {timing && (
        <Modal close={() => setTiming(false)}>
          <h3>Follow-up timing</h3>
          <p>
            Applies across this workspace. Replies and deadlines appear
            immediately.
          </p>
          <form
            onSubmit={async (e) => {
              e.preventDefault();
              const f = new FormData(e.currentTarget);
              setBusy(true);
              try {
                await post({
                  kind: "timing",
                  first: Number(f.get("first")),
                  next: Number(f.get("next")),
                });
                refresh();
                setTiming(false);
              } catch (e) {
                setIssue(errorText(e));
              } finally {
                setBusy(false);
              }
            }}
          >
            <Label>
              Days after applying
              <Input
                name="first"
                required
                type="number"
                min={10}
                max={365}
                defaultValue={data.first}
              />
            </Label>
            <Label>
              Days after a subsequent update
              <Input
                name="next"
                required
                type="number"
                min={1}
                max={365}
                defaultValue={data.next}
              />
            </Label>
            {issue && <p role="alert">{issue}</p>}
            <Button disabled={busy}>Save timing</Button>
          </form>
        </Modal>
      )}
    </main>
  );
}

function openJobProps(job: Row, open: (id: string) => void) {
  return {
    tabIndex: 0,
    "aria-label": `Open ${job.company || job.id}, ${job.title}`,
    "aria-haspopup": "dialog" as const,
    onClick(event: MouseEvent<HTMLElement>) {
      if ((event.target as Element).closest("input, a, button, select, textarea, label")) return;
      event.currentTarget.focus({ preventScroll: true });
      open(job.id);
    },
    onKeyDown(event: KeyboardEvent<HTMLElement>) {
      if (event.target !== event.currentTarget || !["Enter", " "].includes(event.key)) return;
      event.preventDefault();
      open(job.id);
    },
  };
}

function Dashboard({
  data,
  queue,
  open,
}: {
  data: Overview;
  queue: Row[];
  open: (id: string) => void;
}) {
  const counts = Object.keys(groups)
    .slice(0, 4)
    .map((k) => data.jobs.filter(groups[k]).length);
  const responses = data.jobs.filter(
    (j) => groups.Applied(j) && j.replied,
  ).length;
  const rate = counts[1] ? Math.round((responses * 100) / counts[1]) : 0;
  return (
    <>
      <div className="fx-metrics">
        {["All jobs", "Applied", "Replies", "Interviews", "Reply rate"].map(
          (k, i) => (
            <Link key={k} to={boardLink(i === 4 ? "Application replies" : k)}>
              <small>{k} ↗</small>
              <strong>
                {i === 4 ? (counts[1] ? rate + "%" : "—") : counts[i]}
              </strong>
              <span>
                <i
                  style={{
                    width:
                      (i === 4 ? rate : (100 * counts[i]) / (counts[0] || 1)) +
                      "%",
                  }}
                />
              </span>
            </Link>
          ),
        )}
      </div>
      <div className="fx-grid">
        <section>
          <div className="fx-line">
            <h3>Needs attention · {queue.length}</h3>
            <Link to={boardLink("Needs attention")}>View on board →</Link>
          </div>
          {queue.slice(0, 10).map((j) => (
            <div
              key={j.id}
              className="fx-item fx-openable"
              role="button"
              {...openJobProps(j, open)}
            >
              <span className="fx-mark">{j.company[0]}</span>
              <div>
                <b>{j.company}</b>
                <p>{j.title}</p>
              </div>
              <div>
                <small>{j.action}</small>
                <p>{date(j.due)}</p>
              </div>
              <span className="fx-open-hint" aria-hidden="true">Open details →</span>
            </div>
          ))}
          {!queue.length && (
            <div className="fx-line">
              {data.jobs.length
                ? "No reminders due."
                : "Start with your first job."}
              <Link to="/board?pipeline">Open discovery →</Link>
            </div>
          )}
        </section>
        <section>
          <div className="fx-line">
            <h3>Job Hub plan</h3>
            <small>Suggested</small>
          </div>
          {priority
            .filter((a) => queue.some((j) => j.action === a))
            .map((a, i) => (
              <Link className="fx-plan" key={a} to={boardLink(a)}>
                <small>0{i + 1}</small>
                <div>
                  {advice[priority.indexOf(a)]}
                  <p>
                    {queue.filter((j) => j.action === a).length} to review →
                  </p>
                </div>
              </Link>
            ))}
          <div className="fx-line">
            <div>
              <small>Follow-up window</small>
              <p>
                Wait {data.first} days after applying and {data.next} days after
                the latest update. Both windows must pass.
              </p>
              <p>
                Reply rate · {responses} of {counts[1]} applications
              </p>
            </div>
          </div>
        </section>
      </div>
      <AgentSnapshot />
    </>
  );
}
groups["Application replies"] = (j) => groups.Applied(j) && j.replied;

const operations = {
  packet: "Prepare packets",
  draft: "Draft follow-ups",
  snooze: "Snooze 1 day",
};
type Operation = keyof typeof operations;
function skip(j: Row, k: Operation) {
  if (
    j.stopped ||
    j.status.startsWith("closed") ||
    ["skipped", "offer", "rejected"].includes(j.status)
  )
    return "Inactive";
  if (k === "draft" && j.action !== "Follow up") return "No follow-up due";
  if (
    k === "packet" &&
    (groups.Applied(j) ||
      j.action === "Verify listing" ||
      j.packet ||
      ![
        "discovered",
        "enriching",
        "shortlisted",
        "apply_ready",
        "apply_blocked",
      ].includes(j.status))
  )
    return "Packet exists or outside preparation stage";
  if (
    k === "snooze" &&
    !["Follow up", "Blocked", "Review draft"].includes(j.action || "")
  )
    return "No snoozable reminder";
  return "";
}
function preview(j: Row, k: Operation) {
  if (k === "draft")
    return (
      "Hi, I’m following up on my application for " +
      j.title +
      " at " +
      j.company +
      ". Is there an update on the next steps? Thank you."
    );
  if (k === "packet")
    return [
      j.company + " · " + j.title,
      j.url,
      "Check role requirements, tailor your résumé and review answers before submitting.",
    ].join("\n");
  return "Hide reminder for 24 hours";
}
function Bulk({
  data,
  group,
  open,
  refresh,
}: {
  data: Overview;
  group: string;
  open: (id: string) => void;
  refresh: () => void;
}) {
  const [, changeGroup] = useSearchParams();
  const [search, setSearch] = useState("");
  const [selected, select] = useState(new Set<string>());
  const [op, setOp] = useState<Operation>();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [stage, setStage] = useState("");
  const [limit, setLimit] = useState(50);
  const visible = data.jobs.filter(
    (j) =>
      (Object.hasOwn(groups, group) ? groups[group](j) : true) &&
      (!stage || stage === j.status) &&
      [j.company, j.title]
        .join(" ")
        .toLowerCase()
        .includes(search.trim().toLowerCase()),
  );
  const picked = visible.filter((j) => selected.has(j.id));
  const eligible = op ? picked.filter((j) => !skip(j, op)) : [];
  const clear = () => {
    select(new Set());
    setLimit(50);
  };
  async function save(k: Operation) {
    setBusy(true);
    let count = 0;
    const failed: string[] = [];
    try {
      for (const j of eligible) {
        try {
          await post({ job_id: j.id, kind: k, note: preview(j, k) });
          count++;
        } catch (e) {
          failed.push(j.company + " · " + errorText(e));
        }
      }
      setNotice(
        count +
          " saved · " +
          (picked.length - eligible.length) +
          " skipped. " +
          failed.join(" / "),
      );
      clear();
      setOp(undefined);
      refresh();
    } finally {
      setBusy(false);
    }
  }
  return (
    <section>
      <div className="fx-line">
        <Input
          aria-label="Search"
          placeholder="Search company or role"
          value={search}
          onChange={(e) => {
            setSearch(e.target.value);
            clear();
          }}
        />
        <NativeSelect
          aria-label="View"
          value={group}
          onChange={(e) => changeGroup({ group: e.target.value })}
        >
          {Object.keys(groups).map((k) => (
            <option key={k}>{k}</option>
          ))}
        </NativeSelect>
        <NativeSelect
          aria-label="Stage"
          value={stage}
          onChange={(e) => {
            setStage(e.target.value);
            clear();
          }}
        >
          <option value="">All stages</option>
          {Array.from(new Set(data.jobs.map((j) => j.status)))
            .sort()
            .map((s) => (
              <option key={s}>{s}</option>
            ))}
        </NativeSelect>
        <Link to={boardLink("Follow up")}>Follow-ups due →</Link>
      </div>
      {data.writable && (
        <div className="fx-line fx-batch">
          <b>
            {picked.length} selected · {visible.length} matches
          </b>
          <Button
            variant="outline"
            onClick={() =>
              select(
                new Set(
                  picked.length === visible.length
                    ? []
                    : visible.map((j) => j.id),
                ),
              )
            }
          >
            {picked.length === visible.length ? "Clear" : "Select all matches"}
          </Button>
          {(Object.keys(operations) as Operation[]).map((k) => (
            <Button
              key={k}
              variant={k === "draft" ? "default" : "outline"}
              disabled={!picked.length}
              onClick={() => setOp(k)}
            >
              {operations[k]}
            </Button>
          ))}
        </div>
      )}
      {notice && (
        <p role="status" className="fx-line">
          {notice}
        </p>
      )}
      <div className="fx-scroll">
        <Table>
          <thead>
            <tr>
              <th aria-label="Selection" />
              <th>Company</th>
              <th>Role</th>
              <th>Stage</th>
              <th>Next action</th>
              <th>Source</th>
            </tr>
          </thead>
          <tbody>
            {visible.slice(0, limit).map((j) => (
              <tr
                key={j.id}
                className="fx-openable"
                {...openJobProps(j, open)}
              >
                <td>
                  {data.writable && (
                    <Input
                      type="checkbox"
                      aria-label={"Select " + j.company}
                      checked={selected.has(j.id)}
                      onChange={() => {
                        const s = new Set(selected);
                        if (s.has(j.id)) s.delete(j.id);
                        else s.add(j.id);
                        select(s);
                      }}
                    />
                  )}
                </td>
                <td>{j.company || j.id}</td>
                <td>{j.title}</td>
                <td>
                  <small>
                    {j.stopped ? "Paused" : j.status.replaceAll("_", " ")}
                  </small>
                </td>
                <td>
                  {j.action ||
                    (j.due ? "Check in" : j.packet ? "Packet prepared" : "—")}
                  <p>{date(j.due)}</p>
                </td>
                <td>
                  <Source
                    url={j.source || j.url}
                    label={j.source_kind || "Posting"}
                  />
                </td>
              </tr>
            ))}
          </tbody>
        </Table>
      </div>
      {!visible.length && (
        <div className="fx-line">
          No matching opportunities.
          <Link to="/board?pipeline">Open discovery →</Link>
        </div>
      )}
      {limit < visible.length && (
        <Button onClick={() => setLimit((n) => n + 50)}>Show more</Button>
      )}
      {op && (
        <Modal
          close={() => {
            if (!busy) setOp(undefined);
          }}
        >
          <h3>{operations[op]}</h3>
          <p>
            {eligible.length} eligible · {picked.length - eligible.length}{" "}
            skipped
          </p>
          <p>
            Saved to job folders only. No messages or applications will be sent.
          </p>
          {picked.map((j) => (
            <article key={j.id}>
              <b>
                {j.company} · {j.title}
              </b>
              <p>{skip(j, op) || preview(j, op)}</p>
            </article>
          ))}
          <Button disabled={!eligible.length || busy} onClick={() => save(op)}>
            {busy ? "Saving…" : "Confirm " + eligible.length}
          </Button>
        </Modal>
      )}
    </section>
  );
}

function Artifact({ value }: { value: unknown }) {
  if (typeof value === "string")
    return /^https:\/\//i.test(value) ? (
      <Source url={value} label={value} />
    ) : (
      <span>{value}</span>
    );
  if (value && typeof value === "object")
    return (
      <dl>
        {Object.entries(value).map(([k, v]) => (
          <div key={k}>
            <dt>{k.replaceAll("_", " ")}</dt>
            <dd>
              <Artifact value={v} />
            </dd>
          </div>
        ))}
      </dl>
    );
  return <span>{String(value ?? "")}</span>;
}
const kinds = [
  "note",
  "applied",
  "deadline",
  "interview",
  "sent",
  "reply",
  "read",
  "update",
  "route",
  "file",
  "reviewed",
];
function Folder({
  id,
  close,
  refresh,
}: {
  id: string;
  close: () => void;
  refresh: () => void;
}) {
  const [detail, setDetail] = useState<Detail>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [tab, setTab] = useState("Timeline");
  const [kind, setKind] = useState("note");
  const [rev, update] = useState(0);
  const people = usePeople(tab === "People");
  useEffect(() => {
    let active = true;
    api<Detail>("/api/focus?job_id=" + encodeURIComponent(id))
      .then((d) => {
        if (active) setDetail(d);
      })
      .catch((e) => {
        if (active) setError(errorText(e));
      });
    return () => {
      active = false;
    };
  }, [id, rev]);
  const j = detail?.job;
  const events = [...(detail?.events || [])].reverse();
  const entries = events.filter(
    (e) =>
      tab === "Timeline" ||
      (tab === "Evidence" && e.fields?.url) ||
      (tab === "Routes" && e.fields?.kind === "route") ||
      (tab === "Files" &&
        ["file", "packet", "draft"].includes(e.fields?.kind || "")),
  );
  const pinned =
    events.find((e) => e.fields?.kind === "note")?.fields?.note || j?.notes;
  return (
    <Modal close={close}>
      {error && <p role="alert">{error}</p>}
      {j && detail ? (
        <>
          <small>
            {j.status} · {j.company}
          </small>
          <h3>{j.title}</h3>
          <Source url={j.url || detail.jobs[0].url} label="Original posting" />
          {pinned && (
            <article className="fx-note">
              <small>Sticky note</small>
              <p>{pinned}</p>
            </article>
          )}
          {detail.writable &&
            ["Reply", "Review draft"].includes(detail.jobs[0].action || "") && (
              <Button
                variant="outline"
                disabled={busy}
                onClick={async () => {
                  setBusy(true);
                  try {
                    await post({ job_id: id, kind: "reviewed" });
                    update((n) => n + 1);
                    refresh();
                  } catch (e) {
                    setError(errorText(e));
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                Mark reviewed
              </Button>
            )}
          {detail.writable && !j.stopped && (
            <details>
              <summary>+ Note or activity</summary>
              <form
                onSubmit={async (e) => {
                  e.preventDefault();
                  const form = e.currentTarget;
                  const f = new FormData(form);
                  const at = String(f.get("at"));
                  setBusy(true);
                  setError("");
                  try {
                    await post({
                      kind,
                      job_id: id,
                      note: f.get("note"),
                      url: f.get("url"),
                      record_id: f.get("record_id"),
                      at: at ? new Date(at).toISOString() : "",
                    });
                    form.reset();
                    setKind("note");
                    setTab("Timeline");
                    update((n) => n + 1);
                    refresh();
                  } catch (e) {
                    setError(errorText(e));
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                <Label>
                  Activity
                  <NativeSelect
                    value={kind}
                    onChange={(e) => setKind(e.target.value)}
                  >
                    {kinds.map((k) => (
                      <option key={k}>{k}</option>
                    ))}
                  </NativeSelect>
                </Label>
                <Label>
                  Details
                  <Textarea
                    name="note"
                    required={kind === "note"}
                    maxLength={6000}
                  />
                </Label>
                <Label>
                  Source link
                  <Input
                    name="url"
                    type="url"
                    placeholder="https://"
                    required={["file", "route"].includes(kind)}
                  />
                </Label>
                <Label>
                  Provider record ID (optional)
                  <Input name="record_id" maxLength={512} />
                </Label>
                <Label>
                  When · local time
                  <Input
                    type="datetime-local"
                    name="at"
                    required={["deadline", "interview"].includes(kind)}
                  />
                </Label>
                <Button disabled={busy}>Save activity</Button>
              </form>
            </details>
          )}
          <div className="fx-tools">
            {["Timeline", "People", "Routes", "Files", "Evidence"].map((k) => (
              <Button
                key={k}
                variant={tab === k ? "default" : "outline"}
                onClick={() => setTab(k)}
              >
                {k}
              </Button>
            ))}
          </div>
          {tab === "People" ? (
            people.error ? (
              <p>{people.error}</p>
            ) : (
              <Contacts job={j} people={people.people} reload={people.reload} />
            )
          ) : (
            <>
              {tab === "Timeline" && j.created_at && (
                <p>Discovered {date(j.created_at)}</p>
              )}
              {Object.entries(
                tab === "Files"
                  ? { Application: j.apply_packet, Outreach: j.outreach_packet }
                  : tab === "Evidence"
                    ? { Proof: j.proof }
                    : tab === "Routes"
                      ? { Research: j.research }
                      : {},
              ).map(([label, v]) =>
                v ? (
                  <details key={label}>
                    <summary>{label}</summary>
                    <Artifact value={v} />
                  </details>
                ) : null,
              )}
              {!entries.length && <p>No activities recorded here yet.</p>}
              {entries.map((e) => (
                <article key={e.id}>
                  <small>
                    {date(e.fields?.at || e.ts)} · {e.actor || e.actor_role}
                  </small>
                  {e.fields?.controller_id && (
                    <Link
                      to={
                        "/agents?controller=" +
                        encodeURIComponent(e.fields.controller_id)
                      }
                    >
                      {" "}
                      · Controller audit →
                    </Link>
                  )}
                  <h4>{e.to_status || e.fields?.kind}</h4>
                  <p>{e.fields?.note}</p>
                  {e.fields?.record_id && <p>Record · {e.fields.record_id}</p>}
                  {e.fields?.url ? (
                    <Source
                      url={e.fields.url}
                      label="Linked source · unverified"
                    />
                  ) : (
                    e.fields &&
                    ["applied", "sent", "reply", "read"].includes(
                      e.fields.kind,
                    ) && <small>No source attached</small>
                  )}
                </article>
              ))}
            </>
          )}
        </>
      ) : (
        !error && <p>Loading job…</p>
      )}
    </Modal>
  );
}
