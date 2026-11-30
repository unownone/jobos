export type RecipeKind = "start" | "task" | "skill" | "ui" | "if" | "end";

export type RecipeSkillRef = {
  slug: string;
  tag: string;
};

export type RecipeUIRef = {
  tool: string;
  args: string;
};

export type RecipeNode = {
  id: string;
  kind: RecipeKind;
  title: string;
  x: number;
  y: number;
  instruction: string;
  override: string;
  must: string[];
  skill: RecipeSkillRef | null;
  ui: RecipeUIRef | null;
  conditionKey: string;
  condition: string;
  outcome: string;
  optional: boolean;
  disabled: boolean;
};

export type RecipeEdge = {
  id: string;
  from: string;
  to: string;
  port: string;
};

export type Recipe = {
  id: string;
  lane: string;
  name: string;
  goal: string;
  must: string[];
  caps: Record<string, number>;
  nodes: RecipeNode[];
  edges: RecipeEdge[];
  shipped?: boolean;
};

export type CompiledRecipe = {
  intro: string;
  steps: { id: string; text: string }[];
  full: string;
};

export const STORE_KEY = "jobos-loop-editor-v4";

export const UI_TOOLS: RecipeUIRef[] = [
  { tool: "evaluate_lane", args: "lane" },
  { tool: "ask_session_lanes", args: "" },
  { tool: "set_session_lanes", args: "lanes" },
  { tool: "report_capabilities", args: "browser, email" },
  { tool: "read_skill", args: "slug" },
  { tool: "record_use", args: "skill or mcp" },
  { tool: "recall_memory", args: "worker, track, common" },
  { tool: "read_steers", args: "" },
  { tool: "write_memory", args: "one durable fact" },
  { tool: "list_jobs", args: "" },
  { tool: "get_job", args: "id" },
  { tool: "create_job", args: "posting" },
  { tool: "update_job", args: "packet or status" },
];

export function kindLabel(kind: string): string {
  switch (kind) {
    case "ui":
      return "UI call";
    case "if":
      return "If";
    case "skill":
      return "Skill";
    case "task":
      return "Task";
    case "end":
      return "End";
    case "start":
      return "Start";
    default:
      return kind;
  }
}

export function asKind(raw: string | undefined): RecipeKind {
  switch (raw) {
    case "start":
    case "task":
    case "skill":
    case "ui":
    case "if":
    case "end":
      return raw;
    default:
      return "task";
  }
}

export function sortNodes(nodes: RecipeNode[]): RecipeNode[] {
  return [...nodes].sort((a, b) => (a.x !== b.x ? a.x - b.x : a.y - b.y));
}

export function numberedNodes(loop: Recipe): RecipeNode[] {
  return sortNodes(loop.nodes).filter((node) => node.kind !== "start");
}

export function findEdge(loop: Recipe, from: string, port: string): RecipeEdge | undefined {
  return loop.edges.find((edge) => edge.from === from && edge.port === port);
}

export function portsFor(kind: RecipeKind): string[] {
  switch (kind) {
    case "if":
      return ["yes", "no"];
    case "end":
      return [];
    case "start":
      return ["out"];
    case "task":
    case "skill":
    case "ui":
      return ["out"];
    default: {
      const _never: never = kind;
      return _never;
    }
  }
}

function dest(loop: Recipe, numbers: Map<string, number>, edge: RecipeEdge | undefined, fromNum: number): string {
  if (!edge) return "missing wire. The recipe is unfinished.";
  const target = loop.nodes.find((node) => node.id === edge.to);
  if (!target) return "missing step";
  if (target.kind === "start") return "the start";
  const num = numbers.get(target.id) || 0;
  const again = num > 0 && num < fromNum ? " (again)" : "";
  return `step ${num} · ${target.title}${again}`;
}

export function validateRecipe(loop: Recipe): string[] {
  const problems: string[] = [];
  const ids = new Map<string, boolean>();
  let starts = 0;
  for (const node of loop.nodes) {
    if (ids.get(node.id)) problems.push(`Duplicate id ${node.id}`);
    ids.set(node.id, true);
    if (node.kind === "start") starts += 1;
  }
  if (starts !== 1) problems.push(`${loop.name} needs one start`);
  const outs = new Map<string, boolean>();
  const byID = new Map(loop.nodes.map((node) => [node.id, node]));
  for (const edge of loop.edges) {
    if (!ids.get(edge.from) || !ids.get(edge.to)) problems.push(`Dangling wire ${edge.id}`);
    const key = `${edge.from}:${edge.port}`;
    if (outs.get(key)) problems.push(`Two wires on ${key}`);
    outs.set(key, true);
    const src = byID.get(edge.from);
    if (src?.kind === "end") problems.push(`${src.title} should not have a wire out`);
    const dst = byID.get(edge.to);
    if (dst?.kind === "start") problems.push("Wire into start");
  }
  for (const node of loop.nodes) {
    if (node.kind === "if") {
      if (!outs.get(`${node.id}:yes`)) problems.push(`${node.title} is missing yes`);
      if (!outs.get(`${node.id}:no`)) problems.push(`${node.title} is missing no`);
    } else if (node.kind !== "end" && !outs.get(`${node.id}:out`)) {
      problems.push(`${node.title} is missing its out wire`);
    }
  }
  return problems;
}

export function compileRecipe(loop: Recipe): CompiledRecipe {
  const nodes = numberedNodes(loop);
  const numbers = new Map<string, number>();
  nodes.forEach((node, index) => numbers.set(node.id, index + 1));
  const intro: string[] = [
    `${loop.name}  ·  ${loop.lane || "custom"}`,
    `Goal: ${loop.goal}`,
    "",
    "This is a recipe. You execute it. You decide every If. You call the tools. You load the skills. The website does not run these steps.",
  ];
  if (loop.must.length) {
    intro.push("", "Rules:");
    for (const rule of loop.must) intro.push(`- ${rule}`);
  }
  const capKeys = Object.keys(loop.caps || {}).sort();
  if (capKeys.length) {
    intro.push("", "Caps:");
    for (const key of capKeys) intro.push(`- ${key}: ${loop.caps[key]}`);
  }
  const unfinished = validateRecipe(loop).filter((problem) => /wire|missing/i.test(problem));
  if (unfinished.length) {
    intro.push("", "Unfinished:");
    for (const problem of unfinished) intro.push(`- ${problem}`);
  }
  const start = loop.nodes.find((node) => node.kind === "start");
  if (start) {
    const startOut = findEdge(loop, start.id, "out");
    if (startOut) intro.push("", `Begin at ${dest(loop, numbers, startOut, 0)}.`);
  }
  const steps = nodes.map((step) => {
    const n = numbers.get(step.id) || 0;
    let label = kindLabel(step.kind);
    if (step.optional) label += ", optional";
    if (step.disabled) label += ", off";
    const lines = [`${n}. ${step.title}  [${label}]`];
    if (step.disabled) {
      lines.push("Skip this step.");
    } else {
      if (step.override.trim()) lines.push(`Override (this wins): ${step.override.trim()}`);
      if (step.kind === "skill" && step.skill) {
        lines.push(`Load skill ${step.skill.slug} (tag ${step.skill.tag}) with read_skill. Then record_use. Load only this skill now. Do not load the other lane skills.`);
      }
      if (step.kind === "ui" && step.ui) {
        let call = `Call ${step.ui.tool}`;
        if (step.ui.args) call += ` (${step.ui.args})`;
        call += ".";
        lines.push(call);
      }
      if (step.instruction.trim()) lines.push(step.instruction.trim());
      if (step.must.length) lines.push(`Must: ${step.must.join(" ")}`);
    }
    if (step.kind === "if") {
      const yes = findEdge(loop, step.id, "yes");
      const no = findEdge(loop, step.id, "no");
      if (step.disabled) {
        lines.push(`Continue → ${dest(loop, numbers, yes, n)}`);
      } else {
        lines.push("You decide. The website does not.");
        lines.push(`YES when: ${step.condition || step.title}`);
        lines.push(`YES → ${dest(loop, numbers, yes, n)}`);
        lines.push(`NO → ${dest(loop, numbers, no, n)}`);
      }
    } else if (step.kind === "end") {
      lines.push(`Stop this lane (${step.outcome === "blocked" ? "blocked" : "done"}).`);
    } else {
      lines.push(`Then → ${dest(loop, numbers, findEdge(loop, step.id, "out"), n)}`);
    }
    return { id: step.id, text: lines.join("\n") };
  });
  const introText = intro.join("\n");
  return { intro: introText, steps, full: `${introText}\n\n${steps.map((step) => step.text).join("\n\n")}` };
}

export function cloneRecipe(loop: Recipe): Recipe {
  return JSON.parse(JSON.stringify(loop)) as Recipe;
}

export function normalizeRecipe(raw: unknown): Recipe | null {
  if (!raw || typeof raw !== "object") return null;
  const row = raw as Partial<Recipe> & { nodes?: unknown; edges?: unknown; caps?: unknown; must?: unknown };
  if (typeof row.id !== "string" || typeof row.lane !== "string") return null;
  const nodes = Array.isArray(row.nodes) ? row.nodes.map(normalizeNode).filter((node): node is RecipeNode => Boolean(node)) : [];
  const edges = Array.isArray(row.edges) ? row.edges.map(normalizeEdge).filter((edge): edge is RecipeEdge => Boolean(edge)) : [];
  const caps: Record<string, number> = {};
  if (row.caps && typeof row.caps === "object") {
    for (const [key, value] of Object.entries(row.caps as Record<string, unknown>)) {
      const n = Number(value);
      if (Number.isFinite(n)) caps[key] = n;
    }
  }
  return {
    id: row.id,
    lane: row.lane,
    name: typeof row.name === "string" ? row.name : row.lane,
    goal: typeof row.goal === "string" ? row.goal : "",
    must: Array.isArray(row.must) ? row.must.filter((item): item is string => typeof item === "string") : [],
    caps,
    nodes,
    edges,
    shipped: Boolean(row.shipped),
  };
}

function normalizeNode(raw: unknown): RecipeNode | null {
  if (!raw || typeof raw !== "object") return null;
  const row = raw as Record<string, unknown>;
  if (typeof row.id !== "string") return null;
  const skill = row.skill && typeof row.skill === "object"
    ? {
      slug: String((row.skill as RecipeSkillRef).slug || ""),
      tag: String((row.skill as RecipeSkillRef).tag || ""),
    }
    : null;
  const ui = row.ui && typeof row.ui === "object"
    ? {
      tool: String((row.ui as RecipeUIRef).tool || ""),
      args: String((row.ui as RecipeUIRef).args || ""),
    }
    : null;
  return {
    id: row.id,
    kind: asKind(typeof row.kind === "string" ? row.kind : undefined),
    title: typeof row.title === "string" ? row.title : row.id,
    x: Number(row.x) || 0,
    y: Number(row.y) || 0,
    instruction: typeof row.instruction === "string" ? row.instruction : "",
    override: typeof row.override === "string" ? row.override : "",
    must: Array.isArray(row.must) ? row.must.filter((item): item is string => typeof item === "string") : [],
    skill,
    ui,
    conditionKey: typeof row.conditionKey === "string" ? row.conditionKey : "",
    condition: typeof row.condition === "string" ? row.condition : "",
    outcome: typeof row.outcome === "string" ? row.outcome : "",
    optional: Boolean(row.optional),
    disabled: Boolean(row.disabled),
  };
}

function normalizeEdge(raw: unknown): RecipeEdge | null {
  if (!raw || typeof raw !== "object") return null;
  const row = raw as Record<string, unknown>;
  if (typeof row.from !== "string" || typeof row.to !== "string") return null;
  const port = typeof row.port === "string" ? row.port : "out";
  return {
    id: typeof row.id === "string" ? row.id : `${row.from}:${port}:${row.to}`,
    from: row.from,
    to: row.to,
    port,
  };
}

export function setWire(loop: Recipe, from: string, port: string, to: string): Recipe {
  const edges = loop.edges.filter((edge) => !(edge.from === from && edge.port === port));
  if (to) edges.push({ id: `${from}:${port}:${to}`, from, to, port });
  return { ...loop, edges, shipped: false };
}

export function blankNode(kind: RecipeKind, id: string, x: number): RecipeNode {
  const title = kind === "end" ? "Done" : kindLabel(kind);
  return {
    id,
    kind,
    title,
    x,
    y: 36,
    instruction: "",
    override: "",
    must: [],
    skill: kind === "skill" ? { slug: "", tag: "" } : null,
    ui: kind === "ui" ? { ...UI_TOOLS[0] } : null,
    conditionKey: kind === "if" ? id : "",
    condition: kind === "if" ? "" : "",
    outcome: kind === "end" ? "done" : "",
    optional: false,
    disabled: false,
  };
}

export function loadStoredRecipes(): Recipe[] {
  try {
    const raw = localStorage.getItem(STORE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw) as { loops?: unknown };
    if (!Array.isArray(parsed.loops)) return [];
    return parsed.loops.map(normalizeRecipe).filter((loop): loop is Recipe => Boolean(loop));
  } catch {
    return [];
  }
}

export function saveStoredRecipes(loops: Recipe[]): void {
  localStorage.setItem(STORE_KEY, JSON.stringify({ loops }));
}
