export const STEP1 = [
  "full_name",
  "preferred_name",
  "email",
  "phone",
  "location",
  "timezone",
  "work_authorization",
  "linkedin_url",
  "github_url",
] as const;

export const STEP2 = [
  "titles",
  "locations",
  "seniority",
  "domains",
  "remote",
  "must_haves",
  "deal_breakers",
] as const;

export const STEP3 = ["headline", "years", "stack", "highlights", "do_not_claim", "writing_voice"] as const;

export type ProfileKey =
  | (typeof STEP1)[number]
  | (typeof STEP2)[number]
  | (typeof STEP3)[number]
  | "revision";

export type ProfileValues = Record<ProfileKey, string>;

export const LABELS: Record<Exclude<ProfileKey, "revision">, string> = {
  full_name: "Full name",
  preferred_name: "Preferred name",
  email: "Email",
  phone: "Phone",
  location: "Home base",
  timezone: "Timezone",
  work_authorization: "Work authorization",
  linkedin_url: "LinkedIn",
  github_url: "GitHub",
  titles: "Target titles",
  locations: "Target locations",
  seniority: "Seniority",
  domains: "Domains",
  remote: "Remote preference",
  must_haves: "Must haves",
  deal_breakers: "Deal breakers",
  headline: "Headline",
  years: "Years of experience",
  stack: "Stack",
  highlights: "Highlights",
  do_not_claim: "Do not claim",
  writing_voice: "Writing voice",
};

/** Short nudges shown under each field. Keep truthful — never invent experience. */
export const HINTS: Record<Exclude<ProfileKey, "revision">, string> = {
  full_name: "Legal name for applications. Required.",
  preferred_name: "What recruiters should call you.",
  email: "The inbox you check. Required.",
  phone: "Optional. Include country code.",
  location: "City you are based in, e.g. Bengaluru, India.",
  timezone: "Used for scheduling. Search or pick your system zone.",
  work_authorization: "Citizenship / visa reality. Be specific.",
  linkedin_url: "Full profile URL.",
  github_url: "Full profile URL.",
  titles: "Comma-separated roles you want, e.g. Staff Engineer, Senior Backend.",
  locations: "Where you will work: Remote, Bengaluru, SF — comma-separated. Required.",
  seniority: "e.g. senior, staff, principal.",
  domains: "e.g. developer tools, infra, AI products.",
  remote: "required, hybrid, or onsite-ok.",
  must_haves: "Non-negotiables for the role or company.",
  deal_breakers: "Things that make you walk away.",
  headline: "One line agents reuse in outreach.",
  years: "Whole number of years shipping software.",
  stack: "Comma-separated languages and systems you actually use.",
  highlights: "Proof bullets only. No invented metrics.",
  do_not_claim: "Topics agents must never invent for you.",
  writing_voice: "Tone for emails and notes. Short and direct works best.",
};

export const STEP_META = [
  { n: 1, title: "Identity", blurb: "Who you are and how to reach you." },
  { n: 2, title: "Targets", blurb: "Titles and places you want agents to hunt." },
  { n: 3, title: "Proof", blurb: "Truthful highlights agents may reuse." },
  { n: 4, title: "Resume", blurb: "PDF stored in Hub object storage for outreach." },
] as const;

const KEYS: ProfileKey[] = [
  "full_name",
  ...STEP1.filter((key) => key !== "full_name"),
  ...STEP2,
  ...STEP3,
  "revision",
];

export function emptyProfile(): ProfileValues {
  return Object.fromEntries(KEYS.map((key) => [key, ""])) as ProfileValues;
}

type SectionName = "identity" | "target" | "proof" | "materials";
type FieldKind = "scalar" | "commas" | "lines";

type FieldSpec = {
  id: Exclude<ProfileKey, "revision">;
  section: SectionName;
  aliases: readonly string[];
  kind: FieldKind;
};

const FIELDS: readonly FieldSpec[] = [
  { id: "full_name", section: "identity", aliases: ["full_name", "name"], kind: "scalar" },
  { id: "preferred_name", section: "identity", aliases: ["preferred_name"], kind: "scalar" },
  { id: "email", section: "identity", aliases: ["email"], kind: "scalar" },
  { id: "phone", section: "identity", aliases: ["phone"], kind: "scalar" },
  { id: "location", section: "identity", aliases: ["location"], kind: "scalar" },
  { id: "timezone", section: "identity", aliases: ["timezone"], kind: "scalar" },
  { id: "work_authorization", section: "identity", aliases: ["work_authorization"], kind: "scalar" },
  { id: "linkedin_url", section: "identity", aliases: ["linkedin_url"], kind: "scalar" },
  { id: "github_url", section: "identity", aliases: ["github_url"], kind: "scalar" },
  { id: "titles", section: "target", aliases: ["titles"], kind: "commas" },
  { id: "locations", section: "target", aliases: ["locations"], kind: "commas" },
  { id: "seniority", section: "target", aliases: ["seniority"], kind: "commas" },
  { id: "domains", section: "target", aliases: ["domains"], kind: "commas" },
  { id: "remote", section: "target", aliases: ["remote"], kind: "scalar" },
  { id: "must_haves", section: "target", aliases: ["must_haves"], kind: "lines" },
  { id: "deal_breakers", section: "target", aliases: ["deal_breakers"], kind: "lines" },
  { id: "headline", section: "proof", aliases: ["headline"], kind: "scalar" },
  { id: "years", section: "proof", aliases: ["years_experience", "years"], kind: "scalar" },
  { id: "stack", section: "proof", aliases: ["stack"], kind: "commas" },
  { id: "highlights", section: "proof", aliases: ["highlights"], kind: "lines" },
  { id: "do_not_claim", section: "proof", aliases: ["do_not_claim"], kind: "lines" },
  { id: "writing_voice", section: "materials", aliases: ["writing_voice"], kind: "scalar" },
];

function isSection(key: string): key is SectionName {
  switch (key) {
    case "identity":
    case "target":
    case "proof":
    case "materials":
      return true;
    default:
      return false;
  }
}

function fieldByAlias(alias: string): FieldSpec | undefined {
  return FIELDS.find((field) => field.aliases.includes(alias));
}

function fieldInSection(section: SectionName, alias: string): FieldSpec | undefined {
  return FIELDS.find((field) => field.section === section && field.aliases.includes(alias));
}

function unquote(value: string): string {
  const trimmed = value.trim();
  if (
    (trimmed.startsWith('"') && trimmed.endsWith('"') && trimmed.length >= 2)
    || (trimmed.startsWith("'") && trimmed.endsWith("'") && trimmed.length >= 2)
  ) {
    return trimmed.slice(1, -1);
  }
  return trimmed;
}

function splitCsv(value: string): string[] {
  return value.split(",").map((part) => unquote(part)).filter((part) => part !== "");
}

function itemsFrom(field: FieldSpec, raw: string): string[] {
  const trimmed = raw.trim();
  if (trimmed.startsWith("[") && trimmed.endsWith("]")) {
    const inner = trimmed.slice(1, -1).trim();
    return inner ? splitCsv(inner) : [];
  }
  if (field.kind === "lines") {
    const one = unquote(trimmed);
    return one ? [one] : [];
  }
  return splitCsv(unquote(trimmed));
}

function joinField(field: FieldSpec, items: string[]): string {
  return field.kind === "lines" ? items.join("\n") : items.join(", ");
}

function quoteYaml(value: string): string {
  if (value === "") return '""';
  if (/[:#]|^\s|\s$|^[[\]{}&*!|>%@`]|"/.test(value)) {
    return `"${value.replace(/\\/g, "\\\\").replace(/"/g, '\\"')}"`;
  }
  return value;
}

function emitField(keyName: string, field: FieldSpec, value: string): string[] {
  const pad = "  ";
  if (field.kind === "scalar") {
    if (field.id === "years" && /^\d+$/.test(value.trim())) return [`${pad}${keyName}: ${value.trim()}`];
    return [`${pad}${keyName}: ${quoteYaml(value)}`];
  }
  const items = field.kind === "lines"
    ? value.split("\n").map((part) => part.trim()).filter(Boolean)
    : splitCsv(value);
  if (items.length <= 1 && field.kind === "commas") return [`${pad}${keyName}: ${quoteYaml(items[0] || "")}`];
  return [`${pad}${keyName}:`, ...items.map((item) => `${pad}  - ${quoteYaml(item)}`)];
}

export function fromYaml(text: string): ProfileValues {
  const values = emptyProfile();
  const lists = new Map<FieldSpec["id"], string[]>();
  let section: SectionName | "" = "";
  let listField: FieldSpec | undefined;
  for (const line of String(text || "").split("\n")) {
    const trim = line.trim();
    if (trim === "" || trim.startsWith("#")) continue;
    const indent = line.length - line.trimStart().length;
    if (trim.startsWith("- ")) {
      if (!listField) continue;
      const item = unquote(trim.slice(2));
      if (!item) continue;
      const items = lists.get(listField.id) ?? [];
      items.push(item);
      lists.set(listField.id, items);
      continue;
    }
    const cut = trim.indexOf(":");
    if (cut < 1) continue;
    const key = trim.slice(0, cut).trim();
    const raw = trim.slice(cut + 1).trim();
    if (indent === 0) {
      listField = undefined;
      if (isSection(key) && raw === "") {
        section = key;
        continue;
      }
      section = "";
      if (key === "revision") {
        values.revision = unquote(raw);
        continue;
      }
      const field = fieldByAlias(key);
      if (field) readField(field, raw);
      continue;
    }
    if (!section) continue;
    const field = fieldInSection(section, key);
    if (!field) {
      listField = undefined;
      continue;
    }
    readField(field, raw);
  }
  for (const [id, items] of lists) values[id] = joinField(fieldByAlias(id) as FieldSpec, items);
  return values;

  function readField(field: FieldSpec, raw: string) {
    if (field.kind === "scalar") {
      listField = undefined;
      values[field.id] = unquote(raw);
      return;
    }
    if (raw === "" || raw === "|" || raw === ">") {
      listField = field;
      lists.set(field.id, []);
      return;
    }
    listField = undefined;
    lists.set(field.id, itemsFrom(field, raw));
  }
}

function flatYaml(values: ProfileValues): string {
  const lines = [`name: ${values.full_name || ""}`];
  for (const key of KEYS) {
    if (key === "full_name") continue;
    lines.push(`${key}: ${(values[key] || "").replace(/\n/g, " / ")}`);
  }
  return `${lines.join("\n")}\n`;
}

function hasNestedProfile(text: string): boolean {
  return text.split("\n").some((line) => /^(identity|target|proof|materials):\s*$/.test(line));
}

function skipList(lines: string[], start: number, keyIndent: number): number {
  let next = start;
  while (next < lines.length) {
    const trim = lines[next].trim();
    if (trim === "") {
      next += 1;
      continue;
    }
    const indent = lines[next].length - lines[next].trimStart().length;
    if (trim.startsWith("- ") && indent > keyIndent) {
      next += 1;
      continue;
    }
    break;
  }
  return next;
}

function patchNested(original: string, values: ProfileValues): string {
  const lines = original.replace(/\r\n/g, "\n").split("\n");
  const out: string[] = [];
  const seen = new Set<ProfileKey>();
  let section: SectionName | "" = "";
  let index = 0;
  while (index < lines.length) {
    const line = lines[index];
    const trim = line.trim();
    const indent = line.length - line.trimStart().length;
    if (trim === "" || trim.startsWith("#")) {
      out.push(line);
      index += 1;
      continue;
    }
    const cut = trim.indexOf(":");
    const key = cut > 0 ? trim.slice(0, cut).trim() : "";
    const raw = cut > 0 ? trim.slice(cut + 1).trim() : "";
    if (indent === 0) {
      if (isSection(key) && raw === "") {
        section = key;
        out.push(line);
        index += 1;
        continue;
      }
      section = "";
      if (key === "revision") {
        out.push(`revision: ${values.revision || ""}`);
        seen.add("revision");
        index += 1;
        continue;
      }
      out.push(line);
      index += 1;
      continue;
    }
    const field = section ? fieldInSection(section, key) : undefined;
    if (!field || trim.startsWith("- ")) {
      out.push(line);
      index += 1;
      continue;
    }
    const next = skipList(lines, index + 1, indent);
    if (!seen.has(field.id)) out.push(...emitField(key, field, values[field.id] || ""));
    seen.add(field.id);
    index = next;
  }
  const sections: SectionName[] = ["identity", "target", "proof", "materials"];
  for (const name of sections) {
    const missing = FIELDS.filter((field) => field.section === name && !seen.has(field.id) && (values[field.id] || "").trim());
    if (!missing.length) continue;
    let at = out.findIndex((row) => row.trim() === `${name}:` && row.trimStart() === row.trim());
    if (at < 0) {
      if (out.length && out[out.length - 1] !== "") out.push("");
      out.push(`${name}:`);
      at = out.length - 1;
    }
    let end = at + 1;
    while (end < out.length) {
      const row = out[end];
      if (row.trim() === "" || row.trim().startsWith("#") || row.startsWith(" ") || row.startsWith("\t")) {
        end += 1;
        continue;
      }
      break;
    }
    const emitted = missing.flatMap((field) => emitField(field.aliases[0], field, values[field.id] || ""));
    out.splice(end, 0, ...emitted);
  }
  if (!seen.has("revision")) out.push(`revision: ${values.revision || ""}`);
  return `${out.join("\n").replace(/\n+$/, "")}\n`;
}

export function toYaml(values: ProfileValues, original = ""): string {
  if (!hasNestedProfile(original)) return flatYaml(values);
  return patchNested(original, values);
}

export function systemTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

export function allTimezones(): string[] {
  const intl = Intl as typeof Intl & { supportedValuesOf?: (key: string) => string[] };
  if (typeof intl.supportedValuesOf === "function") {
    return intl.supportedValuesOf("timeZone");
  }
  return [
    "UTC",
    "Asia/Kolkata",
    "Asia/Dubai",
    "Europe/London",
    "Europe/Berlin",
    "America/New_York",
    "America/Chicago",
    "America/Denver",
    "America/Los_Angeles",
    "America/Sao_Paulo",
    "Australia/Sydney",
  ];
}
