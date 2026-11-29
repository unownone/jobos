import { useEffect, useMemo, useRef, useState, type ChangeEvent } from "react";
import { Link } from "react-router-dom";
import { ApiError, api } from "../api";
import { PendingButton, Scaffold, useKeyedPending } from "../pending";
import {
  UI_TOOLS,
  asKind,
  blankNode,
  cloneRecipe,
  compileRecipe,
  findEdge,
  kindLabel,
  loadStoredRecipes,
  normalizeRecipe,
  portsFor,
  numberedNodes,
  saveStoredRecipes,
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

function mergeShipped(shipped: Recipe[], stored: Recipe[]): Recipe[] {
  return shipped.map((fresh) => {
    const local = stored.find((item) => item.id === fresh.id);
    return local ? { ...local, shipped: false } : cloneRecipe(fresh);
  });
}

export function LoopEditor() {
  const busy = useKeyedPending();
  const shipped = useRef<Recipe[]>([]);
  const fileRef = useRef<HTMLInputElement>(null);
  const [loops, setLoops] = useState<Recipe[]>([]);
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

  const loop = loops.find((item) => item.id === lane) || loops[0];
  const nodes = loop ? sortNodes(loop.nodes) : [];
  const selected = nodes.find((node) => node.id === selectedId) || nodes[0];
  const compiled = useMemo(() => (loop ? compileRecipe(loop) : null), [loop]);
  const problems = loop ? validateRecipe(loop) : [];

  useEffect(() => {
    void busy.run("boot", async () => {
      try {
        const data = await api<{ recipes?: unknown[] }>("/api/loops/recipes");
        const recipes = (data.recipes || []).map(normalizeRecipe).filter((item): item is Recipe => Boolean(item));
        shipped.current = recipes.map(cloneRecipe);
        setLoops(mergeShipped(recipes, loadStoredRecipes()));
        if (recipes[0]) setSelectedId(sortNodes(recipes[0].nodes)[0]?.id || "");
        setError("");
      } catch (err) {
        setError(errMessage(err));
      } finally {
        setBooted(true);
      }
    });
    api<{ skills?: { id?: string; slug?: string; name?: string; tags?: unknown }[] }>("/api/registry/skills?limit=50&sort=name")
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
    if (!booted || !loops.length) return;
    saveStoredRecipes(loops);
  }, [booted, loops]);

  useEffect(() => {
    if (!loop) return;
    if (!loop.nodes.some((node) => node.id === selectedId)) {
      setSelectedId(sortNodes(loop.nodes)[0]?.id || "");
    }
  }, [loop, selectedId]);

  function patchLoop(next: Recipe) {
    setLoops((current) => current.map((item) => (item.id === next.id ? { ...next, shipped: false } : item)));
  }

  function patchSelected(patch: Partial<RecipeNode>) {
    if (!loop || !selected) return;
    patchLoop({
      ...loop,
      nodes: loop.nodes.map((node) => (node.id === selected.id ? { ...node, ...patch } : node)),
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
    const next = { ...loop, nodes: [...loop.nodes, node], shipped: false };
    patchLoop(next);
    setSelectedId(id);
    setPane("step");
  }

  function deleteSelected() {
    if (!loop || !selected || selected.kind === "start") return;
    patchLoop({
      ...loop,
      nodes: loop.nodes.filter((node) => node.id !== selected.id),
      edges: loop.edges.filter((edge) => edge.from !== selected.id && edge.to !== selected.id),
    });
  }

  function resetLane() {
    const fresh = shipped.current.find((item) => item.id === lane);
    if (!fresh) return;
    const copy = { ...cloneRecipe(fresh), shipped: true };
    setLoops((current) => current.map((item) => (item.id === copy.id ? copy : item)));
  }

  async function copyRecipe() {
    if (!compiled) return;
    try {
      await navigator.clipboard.writeText(compiled.full);
      setCopied("Copied the recipe.");
    } catch {
      setCopied("Copy failed. Select the recipe text.");
    }
  }

  function exportLoop() {
    if (!loop) return;
    const blob = new Blob([JSON.stringify(loop, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${loop.id}.json`;
    a.click();
    URL.revokeObjectURL(url);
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
        patchLoop({ ...parsed, id, lane: id, shipped: false });
        setLane(id as (typeof LANES)[number]);
        setError("");
      } catch (err) {
        setError(errMessage(err));
      }
    };
    reader.readAsText(file);
  }

  const skillChoices = skills.filter((skill) => skill.tags.includes(LANE_TAG[lane]) || skill.tags.includes("research") || !skill.tags.length);

  return (
    <div className="card-panel" data-testid="loop-editor">
      <header className="board-head">
        <div>
          <p className="eyebrow">Recipes</p>
          <h2>Loops</h2>
          <p className="muted">Find, apply, and outreach. The agent executes the recipe. This page does not run it.</p>
        </div>
      </header>

      <div className="row board-toolbar">
        {LANES.map((item) => (
          <button
            key={item}
            type="button"
            className={lane === item ? undefined : "quiet"}
            onClick={() => { setLane(item); setPane("step"); }}
          >
            {item === "find" ? "Find" : item === "apply" ? "Apply" : "Outreach"}
          </button>
        ))}
        <PendingButton className="quiet" disabled={!booted} onClick={resetLane}>Reset shipped</PendingButton>
        <PendingButton className="quiet" disabled={!compiled} onClick={() => { void copyRecipe(); }}>Copy recipe</PendingButton>
        <PendingButton className="quiet" disabled={!loop} onClick={exportLoop}>Export</PendingButton>
        <PendingButton className="quiet" onClick={() => fileRef.current?.click()}>Import</PendingButton>
        <input ref={fileRef} type="file" accept="application/json" hidden onChange={importLoop} />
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
              <span>{loop.name} · {loop.lane}</span>
              <span>{loop.shipped === false ? "fork in this browser" : "shipped"}</span>
            </div>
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
                    className="num"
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

          <div className="registry-layout">
            <div className="registry-list-pane">
              <h3>Steps <span className="muted mono small">{nodes.length}</span></h3>
              <ul className="registry-list">
                {nodes.map((node) => (
                  <li key={node.id} className={selected?.id === node.id ? "is-selected" : undefined}>
                    <button type="button" className="registry-row-btn" onClick={() => { setSelectedId(node.id); setPane("step"); }}>
                      <span className="registry-row-title">
                        <strong>{node.kind === "start" ? "Start" : `${numberedNodes(loop).findIndex((item) => item.id === node.id) + 1}. ${node.title}`}</strong>
                        <span className="muted"> {kindLabel(node.kind)}</span>
                      </span>
                      <span className="registry-row-meta muted">
                        {node.skill?.slug || node.ui?.tool || node.condition || node.outcome || node.instruction.slice(0, 72) || "no instruction"}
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
                  <p className="muted">Hand this to the agent. Computation stays on the agent.</p>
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
                  <label className="check">
                    <input type="checkbox" checked={selected.optional} onChange={(e) => patchSelected({ optional: e.target.checked })} />
                    Optional
                  </label>
                  <label className="check">
                    <input type="checkbox" checked={selected.disabled} onChange={(e) => patchSelected({ disabled: e.target.checked })} />
                    Off
                  </label>
                  {selected.kind !== "start" ? (
                    <button type="button" className="quiet" onClick={deleteSelected}>Delete step</button>
                  ) : null}
                </form>
              ) : (
                <p className="muted">Select a step.</p>
              )}
            </div>
          </div>
        </>
      )}
    </div>
  );
}
