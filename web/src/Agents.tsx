import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { api } from "./api";
import { Badge, Button, Card } from "@unownone/destiny";
import "./agents.css";

type Worker = {
  id: string;
  name?: string;
  task?: string;
  status?: string;
  run_id?: string;
  job_id?: string;
  at?: string;
};
type Controller = {
  id: string;
  name?: string;
  live?: boolean;
  working?: boolean;
  last_used_at?: string;
  track?: string;
  lanes?: string[];
  capabilities?: Record<string, unknown>;
  loops?: {
    id: string;
    lane?: string;
    status?: string;
    note?: string;
    job_ids?: string[];
  }[];
  uses?: { kind?: string; name?: string; created_at?: string }[];
  session_id?: string;
  workers?: Worker[];
  audit?: {
    at?: string;
    action?: string;
    job_id?: string;
    name?: string;
    task?: string;
    worker_id?: string;
    run_id?: string;
    actor?: string;
    outcome?: string;
  }[];
};
type Payload = { controllers?: Controller[] };
const arr = <T,>(value: T[] | null | undefined): T[] =>
  Array.isArray(value) ? value : [];
const stamp = (v?: string) => (v ? new Date(v).toLocaleString() : "—");
const display = (v: unknown) =>
  v == null || v === "" ? "—" : typeof v === "string" ? v : JSON.stringify(v);

function useControllers() {
  const [controllers, setControllers] = useState<Controller[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  useEffect(() => {
    let active = true;
    const load = () =>
      api<Payload>("/api/controllers")
        .then((data) => {
          if (active) {
            setControllers(arr(data?.controllers));
            setError("");
          }
        })
        .catch((e: unknown) => {
          if (active)
            setError(
              e instanceof Error ? e.message : "Could not load controllers",
            );
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    void load();
    const timer = window.setInterval(() => {
      if (!document.hidden) void load();
    }, 20000);
    window.addEventListener("focus", load);
    return () => {
      clearInterval(timer);
      window.removeEventListener("focus", load);
      active = false;
    };
  }, []);
  return { controllers, error, loading };
}

export function AgentSnapshot() {
  const { controllers, error, loading } = useControllers();
  const workers = controllers.reduce((n, c) => n + arr(c.workers).length, 0);
  return (
    <section className="agent-snapshot" aria-label="Agent status">
      <div>
        <span className="agent-eyebrow">CONTROLLERS</span>
        <strong>{loading ? "…" : controllers.length}</strong>
        <span>
          {controllers.filter((c) => c.live).length} connected ·{" "}
          {controllers.filter((c) => c.working).length} working
        </span>
      </div>
      <div>
        <span className="agent-eyebrow">WORKERS</span>
        <strong>{loading ? "…" : workers}</strong>
        <span>attached to controllers</span>
      </div>
      <Link to="/agents">
        Inspect agents <span aria-hidden="true">↗</span>
      </Link>
      {error && <small role="status">Agent status unavailable</small>}
    </section>
  );
}

export function Agents() {
  const { controllers, error, loading } = useControllers();
  const [params, setParams] = useSearchParams();
  const selectedId = params.get("controller") || "";
  const selected = selectedId
    ? controllers.find((c) => c.id === selectedId)
    : controllers[0];
  const choose = (id: string) => setParams(id ? { controller: id } : {});
  return (
    <main className="agents-page">
      <header className="agents-heading">
        <div>
          <h1>Agent activity</h1>
          <p>
            {controllers.length} controllers ·{" "}
            {controllers.filter((c) => c.working).length} working ·{" "}
            {controllers.reduce(
              (n, c) =>
                n + arr(c.workers).filter((w) => w.status === "blocked").length,
              0,
            )}{" "}
            blocked workers
          </p>
        </div>
        <div className="agents-heading-links">
          <Link to="/admin">Integration guides →</Link>
        </div>
      </header>
      {error && (
        <div className="agents-error" role="alert">
          Could not load controllers. {error}
        </div>
      )}
      {loading ? (
        <Card className="agents-empty" role="status">
          Reading controller network…
        </Card>
      ) : controllers.length === 0 ? (
        <Card className="agents-empty">
          <span className="agent-eyebrow">NO CONTROLLERS REPORTED</span>
          <p>Controllers will appear here when they connect.</p>
        </Card>
      ) : (
        <div className="agents-layout">
          <nav className="controller-list" aria-label="Controllers">
            {controllers.map((controller) => (
              <Button
                type="button"
                variant="outline"
                key={controller.id}
                className={
                  selected?.id === controller.id
                    ? "controller-card selected"
                    : "controller-card"
                }
                onClick={() => choose(controller.id)}
              >
                <span className="controller-card-top">
                  <strong>{controller.name || controller.id}</strong>
                  <Badge variant={controller.live ? "default" : "secondary"} className={controller.live ? "status-live" : "status-idle"}>
                    {controller.live ? "LIVE" : "IDLE"}
                  </Badge>
                </span>
                <span>
                  {controller.track || "Unassigned track"} ·{" "}
                  {arr(controller.lanes).join(", ") || "No lanes"}
                </span>
                <small>
                  {arr(controller.workers).length} workers ·{" "}
                  {arr(controller.loops).length} loops
                </small>
              </Button>
            ))}
          </nav>
          {selected ? (
            <ControllerDetail key={selected.id} controller={selected} />
          ) : (
            <Card className="agents-empty agents-prompt">
              This controller is no longer available. Select another controller.
            </Card>
          )}
        </div>
      )}
    </main>
  );
}

function ControllerDetail({ controller: c }: { controller: Controller }) {
  const workers = arr(c.workers),
    loops = arr(c.loops),
    uses = arr(c.uses),
    audit = arr(c.audit);
  const skills = uses.filter((x) => x.kind === "skill"),
    mcps = uses.filter((x) => x.kind === "mcp");
  return (
    <Card className="controller-detail">
      <header className="detail-head">
        <div>
          <span className="agent-eyebrow">CONTROLLER / {c.id}</span>
          <h2>{c.name || c.id}</h2>
        </div>
        <Badge variant={c.working ? "default" : "secondary"} className={c.working ? "status-live" : "status-idle"}>
          {c.working ? "WORKING" : c.live ? "CONNECTED" : "IDLE"}
        </Badge>
      </header>
      <div className="agent-stats">
        <div>
          <small>Last activity</small>
          <strong>{stamp(c.last_used_at)}</strong>
        </div>
        <div>
          <small>Track</small>
          <strong>{display(c.track)}</strong>
        </div>
        <div>
          <small>Session</small>
          <strong>{display(c.session_id)}</strong>
        </div>
        <div>
          <small>Lanes</small>
          <strong>{arr(c.lanes).join(", ") || "—"}</strong>
        </div>
      </div>
      <section className="agent-section">
        <h3>
          Workers <span>{workers.length}</span>
        </h3>
        {workers.length ? (
          <div className="worker-list">
            {workers.map((w, i) => (
              <div className="worker-row" key={w.id || i}>
                <div>
                  <strong>{w.name || w.id || `Worker ${i + 1}`}</strong>
                  <p>{w.task || "No task description"}</p>
                </div>
                <div>
                  <Badge variant="secondary" className="status-idle">{w.status || "UNKNOWN"}</Badge>
                  <small>{stamp(w.at)}</small>
                </div>
                <div className="worker-refs">
                  {w.job_id && (
                    <Link to={`/board?folder=${encodeURIComponent(w.job_id)}`}>
                      Job {w.job_id}
                    </Link>
                  )}
                  {w.run_id && <span>Run {w.run_id}</span>}
                </div>
              </div>
            ))}
          </div>
        ) : (
          <p className="agent-muted">No workers attached.</p>
        )}
      </section>
      <div className="agent-columns">
        <section className="agent-section">
          <h3>
            Skills <span>{skills.length}</span>
          </h3>
          {skills.length ? (
            skills.map((x, i) => (
              <p className="agent-line" key={i}>
                {x.name || "Unnamed skill"}
              </p>
            ))
          ) : (
            <p className="agent-muted">No skills reported.</p>
          )}
          <Link to="/admin/skills">Open skill registry ↗</Link>
        </section>
        <section className="agent-section">
          <h3>
            MCPs <span>{mcps.length}</span>
          </h3>
          {mcps.length ? (
            mcps.map((x, i) => (
              <p className="agent-line" key={i}>
                {x.name || "Unnamed MCP"}
              </p>
            ))
          ) : (
            <p className="agent-muted">No MCPs reported.</p>
          )}
          <Link to="/admin">Integration guides ↗</Link>
        </section>
      </div>
      <section className="agent-section">
        <h3>
          Loops <span>{loops.length}</span>
        </h3>
        {loops.length ? (
          loops.map((loop, i) => (
            <div className="agent-line loop-line" key={loop.id || i}>
              <strong>{loop.lane || loop.id || "Loop"}</strong>
              <span>{loop.status || "unknown"}</span>
              <p>{loop.note || ""}</p>
              {arr(loop.job_ids).map((id) => (
                <Link key={id} to={`/board?folder=${encodeURIComponent(id)}`}>
                  Job {id} ↗
                </Link>
              ))}
            </div>
          ))
        ) : (
          <p className="agent-muted">No loops reported.</p>
        )}
        <Link to="/admin/loops">Loop controls ↗</Link>
      </section>
      <section className="agent-section">
        <h3>Capabilities</h3>
        {c.capabilities?.reported === false ||
        !Object.keys(c.capabilities || {}).length ? (
          <p className="agent-muted">No capabilities reported.</p>
        ) : (
          <div className="agent-capabilities">
            {Object.entries(c.capabilities || {})
              .filter(([key]) => key !== "reported")
              .map(([key, value]) => (
                <span key={key}>
                  {key.replaceAll("_", " ")} ·{" "}
                  {typeof value === "boolean"
                    ? value
                      ? "Available"
                      : "Unavailable"
                    : display(value)}
                </span>
              ))}
          </div>
        )}
      </section>
      <section className="agent-section">
        <h3>
          Audit trail <span>{audit.length} recent</span>
        </h3>
        {audit.length ? (
          <div className="audit-list">
            {audit.map((row, i) => (
              <div key={i}>
                <time>{stamp(row.at)}</time>
                <strong>{row.action || "Activity"}</strong>
                <span>{row.outcome || "—"}</span>
                <small>
                  {[
                    row.actor && `by ${row.actor}`,
                    row.worker_id && `worker ${row.worker_id}`,
                    row.run_id && `run ${row.run_id}`,
                    row.name,
                    row.task,
                  ]
                    .filter(Boolean)
                    .join(" · ")}{" "}
                  {row.job_id && (
                    <Link
                      to={"/board?folder=" + encodeURIComponent(row.job_id)}
                    >
                      Job {row.job_id} →
                    </Link>
                  )}
                </small>
              </div>
            ))}
          </div>
        ) : (
          <p className="agent-muted">No audit events reported.</p>
        )}
      </section>
    </Card>
  );
}
