import { describe, expect, it } from "vitest";
import { fromYaml, toYaml } from "./profile";

const NESTED = `identity:
  full_name: "Grace Hopper"
  email: "grace@navy.test"
  phone: ""
target:
  titles:
    - "Compiler Engineer"
  locations:
    - "Remote"
    - "Washington"
  seniority: ["senior", "staff"]
proof:
  headline: "Built the compiler."
  years_experience: 40
  stack: ["COBOL", "FLOW-MATIC"]
  highlights:
    - "Invented the compiler"
materials:
  writing_voice: "Precise."
constraints:
  max_applies_per_day: 3
`;

describe("profile yaml", () => {
  it("reads the flat shape the page saves", () => {
    const values = fromYaml("name: Ada Lovelace\nemail: ada@lovelace.test\ntitles:\n  - Engineer\nlocations:\n  - Remote\nrevision: 2\n");
    expect(values.full_name).toBe("Ada Lovelace");
    expect(values.email).toBe("ada@lovelace.test");
    expect(values.titles).toBe("Engineer");
    expect(values.locations).toBe("Remote");
    expect(values.revision).toBe("2");
  });

  it("reads the nested shape the Hub accepts", () => {
    const values = fromYaml(NESTED);
    expect(values.full_name).toBe("Grace Hopper");
    expect(values.email).toBe("grace@navy.test");
    expect(values.phone).toBe("");
    expect(values.titles).toBe("Compiler Engineer");
    expect(values.locations).toBe("Remote, Washington");
    expect(values.seniority).toBe("senior, staff");
    expect(values.headline).toBe("Built the compiler.");
    expect(values.years).toBe("40");
    expect(values.stack).toBe("COBOL, FLOW-MATIC");
    expect(values.highlights).toBe("Invented the compiler");
    expect(values.writing_voice).toBe("Precise.");
  });

  it("keeps a nested document intact when one field changes", () => {
    const values = fromYaml(NESTED);
    values.email = "grace@updated.test";
    values.titles = "Compiler Engineer, Admiral";
    values.revision = "4";
    const saved = toYaml(values, NESTED);
    expect(saved).toContain("email: grace@updated.test");
    expect(saved).toContain("Admiral");
    expect(saved).toContain("years_experience: 40");
    expect(saved).toContain("max_applies_per_day: 3");
    expect(saved).toContain("writing_voice: Precise.");
    expect(saved).not.toContain("\nname: Grace Hopper");
    const again = fromYaml(saved);
    expect(again.email).toBe("grace@updated.test");
    expect(again.titles).toBe("Compiler Engineer, Admiral");
    expect(again.locations).toBe("Remote, Washington");
    expect(again.revision).toBe("4");
  });

  it("still writes the flat shape when the saved file is flat", () => {
    const values = fromYaml("name: Ada Lovelace\nemail: ada@lovelace.test\n");
    const saved = toYaml(values, "name: Ada Lovelace\nemail: ada@lovelace.test\n");
    expect(saved.startsWith("name: Ada Lovelace\n")).toBe(true);
    expect(saved).toContain("email: ada@lovelace.test\n");
    expect(saved).not.toContain("identity:");
  });
});
