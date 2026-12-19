import { Label, Progress, Button, Input } from "@unownone/destiny";
import { useEffect, useState } from "react";
import { api } from "./api";

type Run = {
  run_id: string;
  version: number;
  state: string;
  reason: string;
  last_write: string;
  target: number;
  target_met: boolean;
  counts: Record<string, number>;
  active: Record<string, string>;
  remaining: number;
  review_complete: boolean;
  partitions: Record<string, { failure: string; cursor: string; heartbeat: string; retry_after: string }>;
};
type Preview = {
  preview: string;
  changed: number;
  unchanged: number;
  exceptions: string[];
  unmatched: string[];
  ambiguous: string[];
  conflicts: string[];
  assignments: Record<string, string>;
};
const base = "/api/workflow/";
function post<T>(op: string, body: object) {
  return api<T>(base + op, { method: "POST", body: JSON.stringify(body) });
}
export function Discovery({
  board,
  refresh,
}: {
  board: string;
  refresh: () => void;
}) {
  const [runs, setRuns] = useState<Run[]>([]);
  const [ids, setIDs] = useState("");
  const [remove, setRemove] = useState(false);
  const [preview, setPreview] = useState<{ result: Preview; args: object; key: string }>();
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  async function reload() {
    const progress = await api<{ runs: Run[] }>(base + "list_runs");
    setRuns((progress.runs || []).sort((a, b) => b.last_write.localeCompare(a.last_write)));
    setError("");
  }
  useEffect(() => {
    const load = () =>
      reload().catch((e) => {
        setRuns([]);
        setError("Live progress unavailable. " + String(e));
      });
    void load();
    const timer = setInterval(load, 10000);
    return () => clearInterval(timer);
  }, []);
  useEffect(() => setPreview(undefined), [board, ids, remove]);
  async function check(args: object) {
    setMessage("");
    setPreview(undefined);
    try {
      const result = await post<Preview>("preview_board_assignment", args);
      setPreview({ result, args, key: crypto.randomUUID() });
    } catch (e) {
      setError(String(e));
    }
  }
  async function commit() {
    if (!preview) return;
    try {
      const result = await post<Preview>("assign_jobs_to_boards", {
        ...preview.args,
        preview: preview.result.preview,
        operation_key: preview.key,
      });
      setMessage(result.changed + " memberships updated");
      setPreview(undefined);
      await reload();
      refresh();
    } catch (e) {
      setError(String(e));
    }
  }
  const p = preview?.result;
  const issues = p ? [...p.exceptions, ...p.unmatched, ...p.ambiguous, ...p.conflicts] : [];
  return (
    <section className="card-panel" aria-label="Discovery and boards">
      {runs.map((r) => (
        <article key={r.run_id}>
          <h3>
            {r.review_complete ? "Review complete" : r.state} · {r.counts.apply_ready}/{r.target} Apply Ready
            · {r.target_met ? "target met" : "target not met"}
          </h3>
          <Progress value={Math.min(r.counts.reviewed, r.counts.unique_saved || 1)} max={r.counts.unique_saved || 1} aria-label="Review progress" />
          <p>
            {r.counts.reviewed} reviewed · {r.counts.pending} pending · {r.counts.conditional} conditional ·{" "}
            {r.counts.skipped} skipped
          </p>
          <p>
            {r.counts.leads_seen} leads · {r.counts.unique_saved} unique saved · {r.counts.duplicates}{" "}
            duplicates · {r.remaining} partitions left
          </p>
          <p>
            {Object.entries(r.active)
              .map(([source, worker]) => worker + " working on " + source)
              .join(", ") || "No active workers"}{" "}
            · Last write {r.last_write} · {r.reason}
          </p>
          <details>
            <summary>
              Brief v{r.version} · {r.run_id}
            </summary>
            {Object.entries(r.partitions).map(([k, v]) => (
              <p key={k}>
                {k} · checkpoint {v.cursor || "none"} · heartbeat {v.heartbeat} · {v.failure}
              </p>
            ))}
          </details>
          <Button type="button" onClick={() => check({ classify: true, run_id: r.run_id })}>
            Preview Remote → Fortune → Normal
          </Button>
        </article>
      ))}
      {board && (
        <div className="row toolbar">
          <Input
            aria-label="Job IDs"
            placeholder="Comma-separated job IDs"
            value={ids}
            onChange={(e) => setIDs(e.target.value)}
          />
          <Label>
            <Input type="checkbox" checked={remove} onChange={(e) => setRemove(e.target.checked)} />
            Remove
          </Label>
          <Button
            type="button"
            disabled={!ids.trim()}
            onClick={() => check({ board_id: board, job_ids: ids.trim().split(/[,\s]+/), remove })}
          >
            Preview assignment
          </Button>
        </div>
      )}
      {p && (
        <div>
          <p>
            {p.changed} changes · {p.unchanged} unchanged · {issues.length} unresolved
          </p>
          <p>Manual pins take precedence over Remote, then Fortune, then Normal.</p>
          {issues.length > 0 && <p role="alert">Review exceptions {issues.join(", ")}</p>}
          <details>
            <summary>Proposed assignments</summary>
            {Object.entries(p.assignments).map(([id, b]) => (
              <div key={id}>
                {id} → {b}
              </div>
            ))}
          </details>
          <Button type="button" disabled={!!issues.length} onClick={commit}>
            Confirm assignment
          </Button>
        </div>
      )}
      {message && <p role="status">{message}</p>}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}

type Decision = { version: number; status: string; reason: string; evidence: Record<string, unknown> };
export function ReviewHistory({ id }: { id: string }) {
  const [history, setHistory] = useState<{ id: string; version: number; rows: Decision[] }[]>([]);
  const [error, setError] = useState("");
  async function load() {
    try {
      const { runs } = await api<{ runs: Run[] }>(base + "list_runs");
      const data = await Promise.all(
        runs.map(async (run) => {
          const query = new URLSearchParams({ run_id: run.run_id, job_id: id });
          const result = await api<{ history: Decision[] | null }>(base + "get_run?" + query);
          return { id: run.run_id, version: run.version, rows: result.history || [] };
        }),
      );
      setHistory(data.filter((h) => h.rows.length));
      setError("");
    } catch (e) {
      setError(String(e));
    }
  }
  return (
    <details
      onToggle={(event) => {
        if (event.currentTarget.open) void load();
      }}
    >
      <summary>Discovery decisions and evidence</summary>
      <p>Job ID {id}</p>
      {error && <p role="alert">{error}</p>}
      {history.map((h) => (
        <section key={h.id}>
          <p>
            {h.id} · Current brief v{h.version}
          </p>
          {h.rows
            .slice()
            .reverse()
            .map((d, i) => (
              <details key={i}>
                <summary>
                  v{d.version} · {d.status.replaceAll("_", " ")} · {d.reason.replaceAll("_", " ")}
                  {d.version < h.version ? " · previous brief" : ""}
                </summary>
                <dl>
                  {Object.entries(d.evidence).map(([k, v]) => (
                    <div key={k}>
                      <dt>{k.replaceAll("_", " ")}</dt>
                      <dd>{String(v || "unknown")}</dd>
                    </div>
                  ))}
                </dl>
              </details>
            ))}
        </section>
      ))}
    </details>
  );
}
