import { describe, expect, it } from "vitest";
import { compileRecipe, validateRecipe, type Recipe } from "./recipe";

const LOOP: Recipe = {
  id: "find",
  lane: "find",
  name: "Find",
  goal: "A shortlist.",
  must: ["Never Easy Apply."],
  caps: { max_shortlist_per_cycle: 12 },
  shipped: true,
  nodes: [
    { id: "s", kind: "start", title: "Start", x: 0, y: 0, instruction: "Begin.", override: "", must: [], skill: null, ui: null, conditionKey: "", condition: "", outcome: "", optional: false, disabled: false },
    { id: "a", kind: "ui", title: "evaluate_lane", x: 100, y: 0, instruction: "Call evaluate_lane.", override: "", must: [], skill: null, ui: { tool: "evaluate_lane", args: "find" }, conditionKey: "", condition: "", outcome: "", optional: false, disabled: false },
    { id: "b", kind: "if", title: "Can find run?", x: 200, y: 0, instruction: "Need a browser.", override: "", must: [], skill: null, ui: null, conditionKey: "canFind", condition: "browser connected", outcome: "", optional: false, disabled: false },
    { id: "c", kind: "end", title: "Blocked", x: 200, y: 80, instruction: "Stop.", override: "", must: [], skill: null, ui: null, conditionKey: "", condition: "", outcome: "blocked", optional: false, disabled: false },
    { id: "d", kind: "end", title: "Done", x: 300, y: 0, instruction: "Stop.", override: "", must: [], skill: null, ui: null, conditionKey: "", condition: "", outcome: "done", optional: false, disabled: false },
  ],
  edges: [
    { id: "s:out:a", from: "s", to: "a", port: "out" },
    { id: "a:out:b", from: "a", to: "b", port: "out" },
    { id: "b:yes:d", from: "b", to: "d", port: "yes" },
    { id: "b:no:c", from: "b", to: "c", port: "no" },
  ],
};

describe("compileRecipe", () => {
  it("numbers steps and leaves Ifs to the agent", () => {
    const compiled = compileRecipe(LOOP);
    expect(compiled.intro).toContain("Goal: A shortlist.");
    expect(compiled.intro).toContain("Never Easy Apply.");
    expect(compiled.intro).toContain("max_shortlist_per_cycle: 12");
    expect(compiled.full).toContain("Call evaluate_lane (find).");
    expect(compiled.full).toContain("You decide. The website does not.");
    expect(compiled.full).toContain("YES → step 4 · Done");
    expect(validateRecipe(LOOP)).toEqual([]);
  });

  it("loads only the named skill on a skill step", () => {
    const loop: Recipe = {
      id: "find-skill",
      lane: "find",
      name: "Find",
      goal: "Load the discovery skill.",
      must: [],
      caps: {},
      nodes: [
        { id: "s", kind: "start", title: "Start", x: 0, y: 0, instruction: "", override: "", must: [], skill: null, ui: null, conditionKey: "", condition: "", outcome: "", optional: false, disabled: false },
        { id: "k", kind: "skill", title: "job-discovery", x: 100, y: 0, instruction: "", override: "", must: [], skill: { slug: "job-discovery", tag: "source" }, ui: null, conditionKey: "", condition: "", outcome: "", optional: false, disabled: false },
        { id: "e", kind: "end", title: "Done", x: 200, y: 0, instruction: "", override: "", must: [], skill: null, ui: null, conditionKey: "", condition: "", outcome: "done", optional: false, disabled: false },
      ],
      edges: [
        { id: "s:out:k", from: "s", to: "k", port: "out" },
        { id: "k:out:e", from: "k", to: "e", port: "out" },
      ],
    };
    const compiled = compileRecipe(loop);
    expect(compiled.full).toContain("read_skill");
    expect(compiled.full).toContain("Load only this skill now");
    expect(compiled.full).toContain(
      "Load skill job-discovery (tag source) with read_skill. Then record_use. Load only this skill now. Do not load the other lane skills.",
    );
    expect(compiled.full.toLowerCase()).not.toContain("load every lane skill");
    expect(compiled.full.toLowerCase()).not.toContain("load all lane skills");
  });
});
