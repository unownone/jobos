import { Label, Button, Input, NativeSelect, Textarea } from "@unownone/destiny";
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
  type CompiledRecipe,
  findEdge,
  kindLabel,
  normalizeRecipe,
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

function statusLabel(loop: Recipe, dirty: boolean): string {
  if (dirty) return "unsaved";
  if (loop.shipped === false) return "saved for agents";
  return "shipped";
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
          <Button type="button" variant="outline" onClick={onCancel}>Cancel</Button>
          <Button type="button" onClick={onConfirm}>{action}</Button>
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
  const [editing, setEditing] = useState(false);
  const [frame, setFrame] = useState<{ nonce: number; nodeId: string } | null>(null);
  const [showAdd, setShowAdd] = useState(false);
  const [showStep, setShowStep] = useState(false);

  const loop = loops.find((item) => item.id === lane) || loops[0];
  const savedLoop = saved.find((item) => item.id === lane);
  const dirty = Boolean(loop && savedLoop && JSON.stringify(loop) !== JSON.stringify(savedLoop));
  const nodes = loop ? sortNodes(loop.nodes) : [];
  const selected = nodes.find((node) => node.id === selectedId) || nodes[0];
  const compiled = useMemo(() => (loop ? compileRecipe(loop) : null), [loop]);
  const problems = loop ? validateRecipe(loop) : [];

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

  function openEditor(nodeId = "") {
    if (nodeId) setSelectedId(nodeId);
    setFrame({ nonce: Date.now(), nodeId });
    setShowStep(Boolean(nodeId));
    setShowAdd(false);
    setEditing(true);
  }

  function leaveEditor() {
    setEditing(false);
    setShowAdd(false);
    setShowStep(false);
  }

  useEffect(() => {
    if (!editing) return;
    const previous = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      if (confirm) {
        setConfirm(null);
        setPendingImport(null);
        return;
      }
      leaveEditor();
    };
    window.addEventListener("keydown", onKey);
    return () => {
      document.body.style.overflow = previous;
      window.removeEventListener("keydown", onKey);
    };
  }, [editing, confirm]);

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
    setFrame({ nonce: Date.now(), nodeId: id });
    setShowStep(true);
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

  function switchLane(item: (typeof LANES)[number]) {
    setLane(item);
    setPane("step");
    setFrame({ nonce: Date.now(), nodeId: "" });
    const loaded = loops.find((entry) => entry.id === item);
    if (!loaded || !loaded.nodes.length) void loadLane(item);
  }

  function renderLanes() {
    return LANES.map((item) => (
      <Button
        key={item}
        type="button"
        variant={lane === item ? "default" : "outline"}
        onClick={() => switchLane(item)}
      >
        {item === "find" ? "Find" : item === "apply" ? "Apply" : "Outreach"}
      </Button>
    ));
  }

  function renderFileActions() {
    return (
      <>
        <PendingButton disabled={!canWrite || !dirty} onClick={() => setConfirm("save")}>Save fork</PendingButton>
        <PendingButton variant="outline" disabled={!canWrite || !booted || !loop} onClick={() => setConfirm("reset")}>Reset to shipped</PendingButton>
        <PendingButton variant="outline" disabled={!loop} onClick={downloadGraph}>Download graph JSON</PendingButton>
        <PendingButton variant="outline" disabled={!canWrite} onClick={() => fileRef.current?.click()}>Import graph JSON</PendingButton>
      </>
    );
  }

  return (
    <>
    <div className="card-panel" data-testid="loop-editor" aria-hidden={editing ? true : undefined}>
      <header className="board-head">
        <div>
          <p className="eyebrow">Recipes</p>
          <h2>Loops</h2>
          <p className="muted">The canvas is the flow, zoomed out. Expand it to pan, zoom, and edit. The agent executes the recipe; this page does not run it.</p>
        </div>
      </header>

      <div className="row board-toolbar">
        {renderLanes()}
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
              <span>{statusLabel(loop, dirty)}</span>
              <Button type="button" onClick={() => openEditor()}>Expand</Button>
            </div>
            <LoopGraph
              loop={loop}
              mode="snapshot"
              selectedId={selected?.id || ""}
              onSelect={(id) => setSelectedId(id)}
              onOpen={openEditor}
            />
            {loop.goal ? <p className="loop-goal">{loop.goal}</p> : null}
          </div>

          <div className="row loop-file-actions">
            {renderFileActions()}
          </div>
          <p className="muted small">
            {canWrite
              ? "Save fork writes this lane for this account only. Agents here get it from start_loop. Another account cannot read or replace it. Expand the canvas to add or edit steps."
              : "Only an admin of this account can save a loop. You can read the recipe and download the graph. Another account has its own copy."}
          </p>
        </>
      )}
    </div>
    {editing && loop ? (
      <LoopStudio
        loop={loop}
        dirty={dirty}
        lane={lane}
        laneButtons={renderLanes()}
        fileActions={renderFileActions()}
        selected={selected}
        nodes={nodes}
        pane={pane}
        setPane={setPane}
        compiled={compiled}
        frame={frame}
        showAdd={showAdd}
        showStep={showStep}
        setShowAdd={setShowAdd}
        setShowStep={setShowStep}
        addKind={addKind}
        setAddKind={setAddKind}
        addSkill={addSkill}
        setAddSkill={setAddSkill}
        skillChoices={skillChoices}
        skills={skills}
        ruleDraft={ruleDraft}
        setRuleDraft={setRuleDraft}
        copied={copied}
        problems={problems}
        onLeave={leaveEditor}
        onSelect={(id) => { setSelectedId(id); setPane("step"); setShowStep(true); }}
        onMove={moveNode}
        onAdd={addStep}
        onPatchLoop={patchLoop}
        onPatchSelected={patchSelected}
        onCopy={() => { void copyRecipe(); }}
        onDelete={() => setConfirm("delete")}
      />
    ) : null}
    <Input ref={fileRef} type="file" accept="application/json" hidden onChange={importLoop} />
    {confirmDialog}
    </>
  );
}

function LoopStudio({
  loop,
  dirty,
  lane,
  laneButtons,
  fileActions,
  selected,
  nodes,
  pane,
  setPane,
  compiled,
  frame,
  showAdd,
  showStep,
  setShowAdd,
  setShowStep,
  addKind,
  setAddKind,
  addSkill,
  setAddSkill,
  skillChoices,
  skills,
  ruleDraft,
  setRuleDraft,
  copied,
  problems,
  onLeave,
  onSelect,
  onMove,
  onAdd,
  onPatchLoop,
  onPatchSelected,
  onCopy,
  onDelete,
}: {
  loop: Recipe;
  dirty: boolean;
  lane: (typeof LANES)[number];
  laneButtons: ReactNode;
  fileActions: ReactNode;
  selected: RecipeNode | undefined;
  nodes: RecipeNode[];
  pane: "step" | "recipe";
  setPane: (pane: "step" | "recipe") => void;
  compiled: CompiledRecipe | null;
  frame: { nonce: number; nodeId: string } | null;
  showAdd: boolean;
  showStep: boolean;
  setShowAdd: (open: boolean) => void;
  setShowStep: (open: boolean) => void;
  addKind: RecipeKind;
  setAddKind: (kind: RecipeKind) => void;
  addSkill: string;
  setAddSkill: (slug: string) => void;
  skillChoices: SkillOption[];
  skills: SkillOption[];
  ruleDraft: string;
  setRuleDraft: (value: string) => void;
  copied: string;
  problems: string[];
  onLeave: () => void;
  onSelect: (id: string) => void;
  onMove: (id: string, x: number, y: number) => void;
  onAdd: () => void;
  onPatchLoop: (next: Recipe) => void;
  onPatchSelected: (patch: Partial<RecipeNode>) => void;
  onCopy: () => void;
  onDelete: () => void;
}) {
  const dialogRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    dialogRef.current?.focus();
  }, []);

  return createPortal(
    <div
      ref={dialogRef}
      className={`loop-studio${showAdd ? " is-left-open" : ""}${showStep ? " is-right-open" : ""}`}
      role="dialog"
      aria-modal="true"
      aria-label={`Edit ${loop.name}`}
      tabIndex={-1}
      data-testid="loop-studio"
    >
      <header className="loop-studio-bar">
        <div className="loop-studio-title">
          <Button type="button" variant="outline" onClick={onLeave}>Leave</Button>
          <div>
            <p className="eyebrow">Edit</p>
            <strong>{loop.name}</strong>
            <span className={dirty ? "status" : "muted small"}>{statusLabel(loop, dirty)}</span>
          </div>
        </div>
        <div className="row">
          {laneButtons}
          <Button
            type="button"
            variant="outline" className="loop-dock-toggle"
            aria-label="Show add panel"
            aria-expanded={showAdd}
            onClick={() => { setShowAdd(!showAdd); setShowStep(false); }}
          >
            Add
          </Button>
          <Button
            type="button"
            variant="outline" className="loop-dock-toggle"
            aria-label="Show step panel"
            aria-expanded={showStep}
            onClick={() => { setShowStep(!showStep); setShowAdd(false); }}
          >
            Step
          </Button>
        </div>
        <div className="row loop-studio-actions">
          {fileActions}
        </div>
      </header>
      {copied ? <p className="live loop-studio-note">{copied}</p> : null}
      {problems.length ? <p className="error loop-studio-note">{problems.join(" · ")}</p> : null}
      <div className="loop-studio-body">
        <aside className="loop-dock loop-dock-left" aria-label="Add and recipe">
          <section className="loop-dock-section">
            <h3>Add a step</h3>
            <div className="registry-edit">
              <Label>
                Kind
                <NativeSelect value={addKind} onChange={(e) => setAddKind(asKind(e.target.value))}>
                  <option value="task">Task</option>
                  <option value="skill">Skill</option>
                  <option value="ui">UI call</option>
                  <option value="if">If</option>
                  <option value="end">End</option>
                </NativeSelect>
              </Label>
              {addKind === "skill" ? (
                <Label>
                  Skill
                  <NativeSelect value={addSkill} onChange={(e) => setAddSkill(e.target.value)}>
                    <option value="">registry skill</option>
                    {skillChoices.map((skill) => (
                      <option key={skill.id || skill.slug} value={skill.slug}>{skill.slug}</option>
                    ))}
                  </NativeSelect>
                </Label>
              ) : null}
              <Button type="button" onClick={onAdd}>Add step</Button>
              {!skills.length ? (
                <p className="muted small">Skill steps can use the registry after <Link className="text-link" to="/admin/skills">Knowledge base</Link> is seeded.</p>
              ) : null}
            </div>
          </section>
          <section className="loop-dock-section">
            <h3>Lane</h3>
            <form className="registry-edit" onSubmit={(e) => e.preventDefault()}>
              <Label>
                Goal
                <Textarea rows={3} value={loop.goal} onChange={(e) => onPatchLoop({ ...loop, goal: e.target.value })} />
              </Label>
              {Object.keys(loop.caps).map((key) => (
                <Label key={key}>
                  {key}
                  <Input
                    type="number"
                    value={loop.caps[key]}
                    onChange={(e) => onPatchLoop({ ...loop, caps: { ...loop.caps, [key]: Number(e.target.value) || 0 } })}
                  />
                </Label>
              ))}
              <div>
                <span className="field-label">Rules</span>
                <ul className="registry-use-list">
                  {loop.must.map((rule, index) => (
                    <li key={`${rule}-${index}`}>
                      {rule}{" "}
                      <Button type="button" variant="outline" onClick={() => onPatchLoop({ ...loop, must: loop.must.filter((_, i) => i !== index) })}>
                        Remove
                      </Button>
                    </li>
                  ))}
                </ul>
                <div className="row">
                  <Input value={ruleDraft} onChange={(e) => setRuleDraft(e.target.value)} placeholder="Add a rule" />
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => {
                      const text = ruleDraft.trim();
                      if (!text) return;
                      onPatchLoop({ ...loop, must: [...loop.must, text] });
                      setRuleDraft("");
                    }}
                  >
                    Add rule
                  </Button>
                </div>
              </div>
            </form>
          </section>
        </aside>
        <div className="loop-studio-canvas">
          <LoopGraph
            loop={loop}
            mode="edit"
            frame={frame}
            selectedId={selected?.id || ""}
            onSelect={onSelect}
            onMove={onMove}
          />
        </div>
        <aside className="loop-dock loop-dock-right" aria-label="Selected step">
          <div className="row">
            <Button type="button" variant={pane === "step" ? "default" : "outline"} onClick={() => setPane("step")}>Step</Button>
            <Button type="button" variant={pane === "recipe" ? "default" : "outline"} onClick={() => setPane("recipe")}>Recipe</Button>
          </div>
          {pane === "recipe" && compiled ? (
            <>
              <p className="muted">Compiled instruction for the agent. This is the text start_loop returns.</p>
              <PendingButton disabled={!compiled} onClick={onCopy}>Copy recipe</PendingButton>
              <pre className="registry-preview">{compiled.full}</pre>
            </>
          ) : selected ? (
            <form className="registry-edit" onSubmit={(e) => e.preventDefault()}>
              <h3>{selected.title}</h3>
              <p className="muted">{kindLabel(selected.kind)} · {selected.id}</p>
              <Label>
                Title
                <Input value={selected.title} onChange={(e) => onPatchSelected({ title: e.target.value })} />
              </Label>
              <Label>
                Instruction
                <Textarea rows={5} value={selected.instruction} onChange={(e) => onPatchSelected({ instruction: e.target.value })} />
              </Label>
              <Label>
                Override (wins over instruction)
                <Textarea rows={3} value={selected.override} onChange={(e) => onPatchSelected({ override: e.target.value })} />
              </Label>
              {selected.kind === "skill" ? (
                <>
                  <Label>
                    Skill slug
                    <Input
                      value={selected.skill?.slug || ""}
                      onChange={(e) => onPatchSelected({ skill: { slug: e.target.value, tag: selected.skill?.tag || LANE_TAG[lane] } })}
                    />
                  </Label>
                  <Label>
                    Tag
                    <Input
                      value={selected.skill?.tag || ""}
                      onChange={(e) => onPatchSelected({ skill: { slug: selected.skill?.slug || "", tag: e.target.value } })}
                    />
                  </Label>
                </>
              ) : null}
              {selected.kind === "ui" ? (
                <>
                  <Label>
                    Tool
                    <NativeSelect
                      value={selected.ui?.tool || ""}
                      onChange={(e) => {
                        const pick = UI_TOOLS.find((item) => item.tool === e.target.value);
                        onPatchSelected({ ui: { tool: e.target.value, args: pick?.args || selected.ui?.args || "" } });
                      }}
                    >
                      {[selected.ui?.tool, ...UI_TOOLS.map((item) => item.tool)].filter((item, index, all) => item && all.indexOf(item) === index).map((tool) => (
                        <option key={tool} value={tool}>{tool}</option>
                      ))}
                    </NativeSelect>
                  </Label>
                  <Label>
                    Args
                    <Input value={selected.ui?.args || ""} onChange={(e) => onPatchSelected({ ui: { tool: selected.ui?.tool || "", args: e.target.value } })} />
                  </Label>
                </>
              ) : null}
              {selected.kind === "if" ? (
                <Label>
                  YES when
                  <Input value={selected.condition} onChange={(e) => onPatchSelected({ condition: e.target.value })} />
                </Label>
              ) : null}
              {selected.kind === "end" ? (
                <Label>
                  Outcome
                  <NativeSelect value={selected.outcome || "done"} onChange={(e) => onPatchSelected({ outcome: e.target.value })}>
                    <option value="done">done</option>
                    <option value="blocked">blocked</option>
                  </NativeSelect>
                </Label>
              ) : null}
              {portsFor(selected.kind).map((port) => (
                <Label key={port}>
                  {port === "out" ? "Then" : port.toUpperCase()}
                  <NativeSelect
                    value={findEdge(loop, selected.id, port)?.to || ""}
                    onChange={(e) => onPatchLoop(setWire(loop, selected.id, port, e.target.value))}
                  >
                    <option value="">unwired</option>
                    {nodes.filter((node) => node.id !== selected.id && node.kind !== "start").map((node) => (
                      <option key={node.id} value={node.id}>{node.title}</option>
                    ))}
                  </NativeSelect>
                </Label>
              ))}
              <Label className="check">
                <Input type="checkbox" checked={selected.optional} onChange={(e) => onPatchSelected({ optional: e.target.checked })} />
                Optional
              </Label>
              <Label className="check">
                <Input type="checkbox" checked={selected.disabled} onChange={(e) => onPatchSelected({ disabled: e.target.checked })} />
                Off
              </Label>
              {selected.kind !== "start" ? (
                <Button type="button" variant="outline" onClick={onDelete}>Delete step</Button>
              ) : null}
            </form>
          ) : (
            <p className="muted">Select a step on the canvas.</p>
          )}
        </aside>
      </div>
    </div>,
    document.body,
  );
}