package agentflow

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestShippedRecipesCompile(t *testing.T) {
	raw, err := os.ReadFile("testdata/recipes_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var gold map[string]string
	if err := json.Unmarshal(raw, &gold); err != nil {
		t.Fatal(err)
	}
	for _, lane := range []string{LaneFind, LaneApply, LaneOutreach} {
		rec := ShippedRecipe(lane)
		if rec.Lane != lane || len(rec.Nodes) == 0 {
			t.Fatalf("%s empty %#v", lane, rec)
		}
		if problems := ValidateRecipe(rec); len(problems) > 0 {
			t.Fatalf("%s %v", lane, problems)
		}
		got := CompileRecipe(rec).Full
		if got != gold[lane] {
			t.Fatalf("%s recipe drifted\nwant prefix %q\ngot prefix %q", lane, clip(gold[lane], 180), clip(got, 180))
		}
		if !strings.Contains(got, "You execute it") || !strings.Contains(got, "You decide") {
			t.Fatalf("%s is not an agent recipe", lane)
		}
		if !strings.Contains(got, "Begin at") {
			t.Fatalf("%s missing Begin at Start", lane)
		}
	}
}

func TestPlanLoopHandsRecipeNotABranch(t *testing.T) {
	step := PlanLoop(LaneFind, "loop_1", nil)
	if step["continue"] != true {
		t.Fatalf("%#v", step)
	}
	if _, ok := step["graph"].(map[string]any); !ok {
		t.Fatal("missing graph")
	}
	if strings.Contains(step["instruction"].(string), "Take YES") {
		t.Fatal(step["instruction"])
	}
}

func TestLoopContextCountsNetworkTargets(t *testing.T) {
	ctx := LoopContext(LaneOutreach, []JobView{
		{ID: "n1", Status: "apply_ready", ApplyKind: "network"},
	})
	if ctx["pending_count"] != 1 || ctx["job_id"] != "n1" {
		t.Fatalf("%#v", ctx)
	}
}

func TestFirstSkillStepLoadsOnlyTheLaneSkill(t *testing.T) {
	banned := []string{"pick a tagged", "tagged source skill", "tagged apply skill", "tagged outreach skill"}
	for _, lane := range []string{LaneFind, LaneApply, LaneOutreach} {
		rec := ShippedRecipe(lane)
		compiled := CompileRecipe(rec)
		var firstSkill string
		for _, n := range rec.Nodes {
			if n.Kind != "skill" {
				continue
			}
			for _, step := range compiled.Steps {
				if step.ID == n.ID {
					firstSkill = step.Text
				}
			}
			break
		}
		if firstSkill == "" {
			t.Fatalf("%s missing first skill step", lane)
		}
		if !strings.Contains(firstSkill, "Load only this skill now.") {
			t.Fatalf("%s first skill step missing gate: %s", lane, firstSkill)
		}
		lower := strings.ToLower(firstSkill)
		for _, phrase := range banned {
			if strings.Contains(lower, phrase) {
				t.Fatalf("%s first skill step contains %q:\n%s", lane, phrase, firstSkill)
			}
		}
	}
}

func TestShippedRecipeAdoptionAudit(t *testing.T) {
	next := map[string]string{LaneFind: LaneApply, LaneApply: LaneOutreach, LaneOutreach: LaneFind}
	for _, lane := range []string{LaneFind, LaneApply, LaneOutreach} {
		compiled := CompileRecipe(ShippedRecipe(lane))
		if !strings.Contains(compiled.Full, "Load only this skill now") {
			t.Fatalf("%s missing skill gate", lane)
		}
		var done string
		for _, step := range compiled.Steps {
			if strings.Contains(step.Text, "Stop this lane (done)") {
				done = step.Text
			}
		}
		if !strings.Contains(strings.ToLower(done), next[lane]) {
			t.Fatalf("%s done end missing %s: %s", lane, next[lane], done)
		}
	}
	find := strings.ToLower(CompileRecipe(ShippedRecipe(LaneFind)).Full)
	if !strings.Contains(find, "indeed") {
		t.Fatal("find missing indeed")
	}
	outreach := strings.ToLower(CompileRecipe(ShippedRecipe(LaneOutreach)).Full)
	if !strings.Contains(outreach, "gmail") {
		t.Fatal("outreach missing gmail")
	}
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
