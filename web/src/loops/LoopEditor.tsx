import { useEffect, useMemo, useRef, useState, type ChangeEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Link } from "react-router-dom";
import { ApiError, api } from "../api";
import { PendingButton, Scaffold, useKeyedPending } from "../pending";
import type { SessionMe } from "../session";
import { LoopGraph } from "./LoopGraph";
import {
  UI_TOOLS,
  asKind,
  blankNode,
  cloneRecipe,
  compileRecipe,
  findEdge,
  kindLabel,
  normalizeRecipe,
  numberedNodes,
  portsFor,
  setWire,
  sortNodes,
  validateRecipe,
  type Recipe,
  type RecipeKind,
  type RecipeNode,
} from "./recipe";

type SkillOption = {
  id: string;
  slug: string;
  name: string;
  tags: string[];
};

type ConfirmKind = "save" | "reset" | "import" | "delete";

const LANES = ["find", "apply", "outreach"] as const;
const LANE_TAG: Record<(typeof LANES)[number], string> = {
  find: "source",
  apply: "apply",
  outreach: "outreach",
};

function parseTags(raw: unknown): string[] {
  if (Array.isArray(raw)) return raw.filter((item): item is string => typeof item === "string");
  if (typeof raw === "string") return raw.split(",").map((item) => item.trim()).filter(Boolean);
  return [];
}

function errMessage(err: unknown): string {
  if (err instanceof ApiError) return err.message;
  if (err instanceof Error) return err.message;
  return String(err);
}

function ConfirmDialog({
  title,
  body,
  action,
  onCancel,
  onConfirm,
}: {
  title: string;
  body: string;
  action: string;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  return createPortal(
    <div className="job-modal-root">
      <div className="job-modal-backdrop" onClick={onCancel} />
      <div className="job-modal" role="dialog" aria-modal="true" aria-labelledby="loopConfirmTitle">
        <header className="job-modal-head">
          <div className="job-modal-heading">
            <h3 id="loopConfirmTitle">{title}</h3>
            <p className="job-modal-subtitle">{body}</p>
          </div>
        </header>
        <footer className="job-modal-foot">
          <button type="button" className="quiet" onClick={onCancel}>Cancel</button>
          <button type="button" onClick={onConfirm}>{action}</button>
        </footer>
      </div>
    </div>,
    document.body,
  );
}

export function LoopEditor({ me }: { me?: SessionMe }) {
  const canWrite = !me || me.role === "admin" || me.kind === "admin";
  const busy = useKeyedPending();
  const shipped = useRef<Recipe[]>([]);
  const fileRef = useRef<HTMLInputElement>(null);
  const [loops, setLoops] = useState<Recipe[]>([]);
  const [saved, setSaved] = useState<Recipe[]>([]);
  const [lane, setLane] = useState<(typeof LANES)[number]>("find");
  const [selectedId, setSelectedId] = useState("");
  const [pane, setPane] = useState<"step" | "recipe">("step");
  const [skills, setSkills] = useState<SkillOption[]>([]);
  const [addKind, setAddKind] = useState<RecipeKind>("task");
  const [addSkill, setAddSkill] = useState("");
  const [ruleDraft, setRuleDraft] = useState("");
  const [copied, setCopied] = useState("");
  const [error, setError] = useState("");
  const [booted, setBooted] = useState(false);
  const [confirm, setConfirm] = useState<ConfirmKind | null>(null);
  const [pendingImport, setPendingImport] = useState<Recipe | null>(null);

  const loop = loops.find((item) => item.id === lane) || loops[0];
  const savedLoop = saved.find((item) => item.id === lane);
  const dirty = Boolean(loop && savedLoop && JSON.stringify(loop) !== JSON.stringify(savedLoop));
  const nodes = loop ? sortNodes(loop.nodes) : [];
  const selected = nodes.find((node) => node.id === selectedId) || nodes[0];
  const compiled = useMemo(() => (loop ? compileRecipe(loop) : null), [loop]);
  const problems = loop ? validateRecipe(loop) : [];
  const numbered = loop ? numberedNodes(loop) : [];

  async function loadLane(nextLane: (typeof LANES)[number], skeletons?: Recipe[]) {
    const data = await api<{ recipe?: unknown }>(`/api/loops/recipes/${encodeURIComponent(nextLane)}`);
    const recipe = normalizeRecipe(data.recipe);
    if (!recipe) return;
    setLoops((current) => {
      const base = (skeletons || current).filter(Boolean);
      const rest = base.filter((item) => item.id !== recipe.id);
      return [...rest, cloneRecipe(recipe)];
    });
    setSaved((current) => {
      const rest = current.filter((item) => item.id !== recipe.id);
      return [...rest, cloneRecipe(recipe)];
    });
    shipped.current = shipped.current.filter((item) => item.id !== recipe.id).concat(cloneRecipe(recipe));
    setSelectedId(sortNodes(recipe.nodes)[0]?.id || "");
  }

  useEffect(() => {
    void busy.run("boot", async () => {
      try {
        const data = await api<{ recipes?: { id?: string; lane?: string; name?: string; shipped?: boolean; node_count?: number }[] }>("/api/loops/recipes");
        const skeletons = (data.recipes || []).map((row) => ({
          id: row.lane || row.id || "find",
          lane: row.lane || row.id || "find",
          name: row.name || row.lane || "",
          goal: "",
          must: [],
          caps: {},
          shipped: row.shipped,
          nodes: [],
          edges: [],
        })) as Recipe[];
        setLoops(skeletons.map(cloneRecipe));
        setSaved(skeletons.map(cloneRecipe));
        shipped.current = skeletons.map(cloneRecipe);
        const first = (skeletons[0]?.lane || "find") as (typeof LANES)[number];
        await loadLane(first, skeletons);
        setError("");
      } catch (err) {
        setError(errMessage(err));
      } finally {
        setBooted(true);
      }
    });
    api<{ skills?: { id?: string; slug?: string; name?: string; tags?: unknown }[] }>("/api/registry/skills?view=summary&limit=10&sort=name")
      .then((data) => {
        setSkills((data.skills || []).map((skill) => ({
          id: skill.id || skill.slug || "",
          slug: skill.slug || skill.name || "",
          name: skill.name || skill.slug || "",
          tags: parseTags(skill.tags),
        })).filter((skill) => skill.slug));
      })
      .catch(() => {});
    // boot once
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!loop) return;
    if (!loop.nodes.some((node) => node.id === selectedId)) {
      setSelectedId(sortNodes(loop.nodes)[0]?.id || "");
    }
  }, [loop, selectedId]);

  function patchLoop(next: Recipe) {
    setLoops((current) => current.map((item) => (item.id === next.id ? { ...next, shipped: false } : item)));
  }

  function persistLane(next: Recipe) {
    if (!canWrite) {
      setError("Only an admin of this account can save a loop.");
      return;
    }
    setLoops((current) => current.map((item) => (item.id === next.id ? next : item)));
    setSaved((current) => current.map((item) => (item.id === next.id ? cloneRecipe(next) : item)));
    void api(`/api/loops/recipes/${encodeURIComponent(next.lane)}`, {
      method: "PUT",
      body: JSON.stringify(next),
    }).catch((err) => setError(errMessage(err)));
  }

  function patchSelected(patch: Partial<RecipeNode>) {
    if (!loop || !selected) return;
    patchLoop({
      ...loop,
      nodes: loop.nodes.map((node) => (node.id === selected.id ? { ...node, ...patch } : node)),
    });
  }

  function moveNode(id: string, x: number, y: number) {
    if (!loop) return;
    patchLoop({
      ...loop,
      nodes: loop.nodes.map((node) => (node.id === id ? { ...node, x, y } : node)),
    });
  }

  function addStep() {
    if (!loop) return;
    const id = `n-${Date.now()}`;
    const x = Math.max(...loop.nodes.map((node) => node.x), 40) + 256;
    let node = blankNode(addKind, id, x);
    if (addKind === "skill") {
      const pick = skills.find((skill) => skill.slug === addSkill) || skills[0];
      if (pick) {
        node = {
          ...node,
          title: pick.slug,
          skill: { slug: pick.slug, tag: pick.tags[0] || LANE_TAG[lane] },
        };
      }
    }
    patchLoop({ ...loop, nodes: [...loop.nodes, node] });
    setSelectedId(id);
    setPane("step");
  }

  function applyConfirm() {
    if (!loop || !confirm) return;
    switch (confirm) {
      case "save":
        persistLane({ ...loop, shipped: false });
        break;
      case "reset": {
        const fresh = shipped.current.find((item) => item.id === lane);
        if (fresh) persistLane({ ...cloneRecipe(fresh), shipped: true });
        break;
      }
      case "import":
        if (pendingImport) {
          persistLane(pendingImport);
          setLane(pendingImport.lane as (typeof LANES)[number]);
          setPendingImport(null);
        }
        break;
      case "delete":
        if (selected && selected.kind !== "start") {
          patchLoop({
            ...loop,
            nodes: loop.nodes.filter((node) => node.id !== selected.id),
            edges: loop.edges.filter((edge) => edge.from !== selected.id && edge.to !== selected.id),
          });
        }
        break;
      default: {
        const _never: never = confirm;
        void _never;
      }
    }
    setConfirm(null);
  }

  async function copyRecipe() {
    if (!compiled) return;
    try {
      await navigator.clipboard.writeText(compiled.full);
      setCopied("Copied the compiled recipe text for an agent.");
    } catch {
      setCopied("Copy failed. Select the recipe text.");
    }
  }

  function downloadGraph() {
    if (!loop) return;
    const blob = new Blob([JSON.stringify(loop, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${loop.id}.json`;
    a.click();
    URL.revokeObjectURL(url);
    setCopied("Downloaded the graph JSON.");
  }

  function importLoop(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      try {
        const parsed = normalizeRecipe(JSON.parse(String(reader.result)));
        if (!parsed) throw new Error("Not a loop recipe.");
        const id = LANES.includes(parsed.lane as (typeof LANES)[number]) ? parsed.lane : lane;
        setPendingImport({ ...parsed, id, lane: id, shipped: false });
        setConfirm("import");
        setError("");
      } catch (err) {
        setError(errMessage(err));
      }
    };
    reader.readAsText(file);
  }

  const skillChoices = skills.filter((skill) => skill.tags.includes(LANE_TAG[lane]) || skill.tags.includes("research") || !skill.tags.length);
  const confirmCopy: Record<ConfirmKind, { title: string; body: string; action: string }> = {
    save: {
      title: "Save this fork?",
      body: "Saves this lane on the Hub for this account. start_loop uses it.",
      action: "Confirm save",
    },
    reset: {
      title: "Reset to shipped?",
      body: `Throw away the saved ${lane} fork and restore the shipped Hub recipe.`,
      action: "Confirm reset",
    },
    import: {
      title: "Import graph JSON?",
      body: "Replace this lane with the file. Unsaved edits on this lane are lost.",
      action: "Confirm import",
    },
    delete: {
      title: "Delete this step?",
      body: selected ? `Remove “${selected.title}” and its wires.` : "Remove this step.",
      action: "Confirm delete",
    },
  };

  let confirmDialog: ReactNode = null;
  if (confirm) {
    const copy = confirmCopy[confirm];
    confirmDialog = (
      <ConfirmDialog
        title={copy.title}
        body={copy.body}
        action={copy.action}
        onCancel={() => { setConfirm(null); setPendingImport(null); }}
        onConfirm={applyConfirm}
      />
    );
  }

  return (
    <div className="card-panel" data-testid="loop-editor">
      <header className="board-head">
        <div>
          <p className="eyebrow">Recipes</p>
          <h2>Loops</h2>
          <p className="muted">Find, apply, and outreach. Drag the graph to arrange it. Click a step to edit. The agent executes the recipe; this page does not run it.</p>
        </div>
      </header>

      <div className="row board-toolbar">
        {LANES.map((item) => (
          <button
            key={item}
            type="button"
            className={lane === item ? undefined : "quiet"}
            onClick={() => {
              setLane(item);
              setPane("step");
              const loaded = loops.find((loop) => loop.id === item);
              if (!loaded || !loaded.nodes.length) void loadLane(item);
            }}
          >
            {item === "find" ? "Find" : item === "apply" ? "Apply" : "Outreach"}
          </button>
        ))}
      </div>
      {copied ? <p className="live">{copied}</p> : null}
      {error ? <p className="error">{error}</p> : null}
      {problems.length ? <p className="error">{problems.join(" · ")}</p> : null}

      {!booted ? (
        <div data-pending-region="loops" aria-busy="true">
          <Scaffold rows={5} label="Loading loops…" />
        </div>
      ) : !loop ? (
        <p className="muted">No shipped recipes. Check Hub.</p>
      ) : (
        <>
          <div className="loop-card">
            <div className="loop-head">
              <span>{loop.name.trim().toLowerCase() === loop.lane.trim().toLowerCase() ? loop.name : `${loop.name} · ${loop.lane}`}</span>
              <span>{dirty ? "unsaved" : loop.shipped === false ? "saved for agents" : "shipped"}</span>
            </div>
            <LoopGraph
              loop={loop}
              selectedId={selected?.id || ""}
              onSelect={(id) => { setSelectedId(id); setPane("step"); }}
              onMove={moveNode}
            />
            <div className="loop-notes">
              <article>
                <form className="registry-edit" onSubmit={(e) => e.preventDefault()}>
                  <label>
                    Goal
                    <input value={loop.goal} onChange={(e) => patchLoop({ ...loop, goal: e.target.value })} />
                  </label>
                  {Object.keys(loop.caps).map((key) => (
                    <label key={key}>
                      {key}
                      <input
                        type="number"
                        value={loop.caps[key]}
                        onChange={(e) => patchLoop({ ...loop, caps: { ...loop.caps, [key]: Number(e.target.value) || 0 } })}
                      />
                    </label>
                  ))}
                  <div>
                    <span className="field-label">Rules</span>
                    <ul className="registry-use-list">
                      {loop.must.map((rule, index) => (
                        <li key={`${rule}-${index}`}>
                          {rule}{" "}
                          <button type="button" className="quiet" onClick={() => patchLoop({ ...loop, must: loop.must.filter((_, i) => i !== index) })}>
                            Remove
                          </button>
                        </li>
                      ))}
                    </ul>
                    <div className="row">
                      <input value={ruleDraft} onChange={(e) => setRuleDraft(e.target.value)} placeholder="Add a rule" />
                      <button
                        type="button"
                        className="quiet"
                        onClick={() => {
                          const text = ruleDraft.trim();
                          if (!text) return;
                          patchLoop({ ...loop, must: [...loop.must, text] });
                          setRuleDraft("");
                        }}
                      >
                        Add rule
                      </button>
                    </div>
                  </div>
                </form>
              </article>
            </div>
          </div>

          <div className="row loop-file-actions">
            <PendingButton disabled={!canWrite || !dirty} onClick={() => setConfirm("save")}>Save fork</PendingButton>
            <PendingButton className="quiet" disabled={!canWrite || !booted} onClick={() => setConfirm("reset")}>Reset to shipped</PendingButton>
            <PendingButton className="quiet" disabled={!loop} onClick={downloadGraph}>Download graph JSON</PendingButton>
            <PendingButton className="quiet" disabled={!canWrite} onClick={() => fileRef.current?.click()}>Import graph JSON</PendingButton>
            <input ref={fileRef} type="file" accept="application/json" hidden onChange={importLoop} />
          </div>
          <p className="muted small">
            {canWrite
              ? "Save fork writes this lane for this account only. Agents here get it from start_loop. Another account cannot read or replace it. Download graph JSON is the node/edge file."
              : "Only an admin of this account can save a loop. You can read the recipe and download the graph. Another account has its own copy."}
          </p>

          <div className="registry-layout">
            <div className="registry-list-pane">
              <h3>Steps <span className="muted mono small">{nodes.length}</span></h3>
              <ul className="registry-list">
                {nodes.map((node) => (
                  <li key={node.id} className={selected?.id === node.id ? "is-selected" : undefined}>
                    <button type="button" className="registry-row-btn" onClick={() => { setSelectedId(node.id); setPane("step"); }}>
                      <span className="registry-row-title">
                        <strong>{node.kind === "start" ? "Start" : `${numbered.findIndex((item) => item.id === node.id) + 1}. ${node.title}`}</strong>
                        {kindLabel(node.kind).toLowerCase() === node.title.trim().toLowerCase() ? null : <span className="muted"> {kindLabel(node.kind)}</span>}
                      </span>
                      <span className="registry-row-meta muted" title={node.instruction || node.skill?.slug || node.ui?.tool || node.condition || node.outcome || ""}>
                        {node.skill?.slug || node.ui?.tool || node.condition || node.outcome || node.instruction || "no instruction"}
                      </span>
                      <div className="tag-row">
                        <span className="tag">{kindLabel(node.kind)}</span>
                        {node.optional ? <span className="tag">optional</span> : null}
                        {node.disabled ? <span className="tag">off</span> : null}
                      </div>
                    </button>
                  </li>
                ))}
              </ul>
              <div className="row board-toolbar">
                <label className="board-filter">
                  <span className="sr-only">Kind</span>
                  <select value={addKind} onChange={(e) => setAddKind(asKind(e.target.value))}>
                    <option value="task">Task</option>
                    <option value="skill">Skill</option>
                    <option value="ui">UI call</option>
                    <option value="if">If</option>
                    <option value="end">End</option>
                  </select>
                </label>
                {addKind === "skill" ? (
                  <label className="board-filter">
                    <span className="sr-only">Skill</span>
                    <select value={addSkill} onChange={(e) => setAddSkill(e.target.value)}>
                      <option value="">registry skill</option>
                      {skillChoices.map((skill) => (
                        <option key={skill.id || skill.slug} value={skill.slug}>{skill.slug}</option>
                      ))}
                    </select>
                  </label>
                ) : null}
                <button type="button" onClick={addStep}>Add step</button>
              </div>
              {!skills.length ? (
                <p className="muted small">Skill steps can use the registry after <Link className="text-link" to="/admin/skills">Skills</Link> is seeded.</p>
              ) : null}
            </div>

            <div className="registry-detail-pane">
              <div className="row">
                <button type="button" className={pane === "step" ? undefined : "quiet"} onClick={() => setPane("step")}>Step</button>
                <button type="button" className={pane === "recipe" ? undefined : "quiet"} onClick={() => setPane("recipe")}>Recipe</button>
              </div>
              {pane === "recipe" && compiled ? (
                <>
                  <p className="muted">Compiled instruction for the agent. Not the graph JSON.</p>
                  <PendingButton disabled={!compiled} onClick={() => { void copyRecipe(); }}>Copy recipe</PendingButton>
                  <pre className="registry-preview">{compiled.full}</pre>
                </>
              ) : selected ? (
                <form className="registry-edit" onSubmit={(e) => e.preventDefault()}>
                  <h3>{selected.title}</h3>
                  <p className="muted">{kindLabel(selected.kind)} · {selected.id}</p>
                  <label>
                    Title
                    <input value={selected.title} onChange={(e) => patchSelected({ title: e.target.value })} />
                  </label>
                  <label>
                    Instruction
                    <textarea rows={6} value={selected.instruction} onChange={(e) => patchSelected({ instruction: e.target.value })} />
                  </label>
                  <label>
                    Override (wins over instruction)
                    <textarea rows={3} value={selected.override} onChange={(e) => patchSelected({ override: e.target.value })} />
                  </label>
                  {selected.kind === "skill" ? (
                    <>
                      <label>
                        Skill slug
                        <input
                          value={selected.skill?.slug || ""}
                          onChange={(e) => patchSelected({ skill: { slug: e.target.value, tag: selected.skill?.tag || LANE_TAG[lane] } })}
                        />
                      </label>
                      <label>
                        Tag
                        <input
                          value={selected.skill?.tag || ""}
                          onChange={(e) => patchSelected({ skill: { slug: selected.skill?.slug || "", tag: e.target.value } })}
                        />
                      </label>
                    </>
                  ) : null}
                  {selected.kind === "ui" ? (
                    <>
                      <label>
                        Tool
                        <select
                          value={selected.ui?.tool || ""}
                          onChange={(e) => {
                            const pick = UI_TOOLS.find((item) => item.tool === e.target.value);
                            patchSelected({ ui: { tool: e.target.value, args: pick?.args || selected.ui?.args || "" } });
                          }}
                        >
                          {[selected.ui?.tool, ...UI_TOOLS.map((item) => item.tool)].filter((item, index, all) => item && all.indexOf(item) === index).map((tool) => (
                            <option key={tool} value={tool}>{tool}</option>
                          ))}
                        </select>
                      </label>
                      <label>
                        Args
                        <input value={selected.ui?.args || ""} onChange={(e) => patchSelected({ ui: { tool: selected.ui?.tool || "", args: e.target.value } })} />
                      </label>
                    </>
                  ) : null}
                  {selected.kind === "if" ? (
                    <label>
                      YES when
                      <input value={selected.condition} onChange={(e) => patchSelected({ condition: e.target.value })} />
                    </label>
                  ) : null}
                  {selected.kind === "end" ? (
                    <label>
                      Outcome
                      <select value={selected.outcome || "done"} onChange={(e) => patchSelected({ outcome: e.target.value })}>
                        <option value="done">done</option>
                        <option value="blocked">blocked</option>
                      </select>
                    </label>
                  ) : null}
                  {portsFor(selected.kind).map((port) => (
                    <label key={port}>
                      {port === "out" ? "Then" : port.toUpperCase()}
                      <select
                        value={findEdge(loop, selected.id, port)?.to || ""}
                        onChange={(e) => patchLoop(setWire(loop, selected.id, port, e.target.value))}
                      >
                        <option value="">unwired</option>
                        {nodes.filter((node) => node.id !== selected.id && node.kind !== "start").map((node) => (
                          <option key={node.id} value={node.id}>{node.title}</option>
                        ))}
                      </select>
                    </label>
                  ))}
                  <label>
                    <input type="checkbox" checked={selected.optional} onChange={(e) => patchSelected({ optional: e.target.checked })} />
                    {" "}Optional
                  </label>
                  <label>
                    <input type="checkbox" checked={selected.disabled} onChange={(e) => patchSelected({ disabled: e.target.checked })} />
                    {" "}Off
                  </label>
                  {selected.kind !== "start" ? (
                    <button type="button" className="quiet" onClick={() => setConfirm("delete")}>Delete step</button>
                  ) : null}
                </form>
              ) : (
                <p className="muted">Select a step.</p>
              )}
            </div>
          </div>
        </>
      )}
      {confirmDialog}
    </div>
  );
}