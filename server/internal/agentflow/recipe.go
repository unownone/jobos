package agentflow

import (
	"embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

//go:embed recipes/*.json
var recipeFiles embed.FS

var wireProblem = regexp.MustCompile(`(?i)wire|missing`)

// Recipe is the loop definition an editor writes and an agent executes.
type Recipe struct {
	ID      string         `json:"id"`
	Lane    string         `json:"lane"`
	Name    string         `json:"name"`
	Goal    string         `json:"goal"`
	Must    []string       `json:"must"`
	Caps    map[string]int `json:"caps"`
	Nodes   []RecipeNode   `json:"nodes"`
	Edges   []RecipeEdge   `json:"edges"`
	Shipped bool           `json:"shipped,omitempty"`
}

type RecipeNode struct {
	ID           string       `json:"id"`
	Kind         string       `json:"kind"`
	Title        string       `json:"title"`
	X            float64      `json:"x"`
	Y            float64      `json:"y"`
	Instruction  string       `json:"instruction"`
	Override     string       `json:"override"`
	Must         []string     `json:"must"`
	Skill        *RecipeSkill `json:"skill"`
	UI           *RecipeUI    `json:"ui"`
	ConditionKey string       `json:"conditionKey"`
	Condition    string       `json:"condition"`
	Outcome      string       `json:"outcome"`
	Optional     bool         `json:"optional"`
	Disabled     bool         `json:"disabled"`
}

type RecipeSkill struct {
	Slug string `json:"slug"`
	Tag  string `json:"tag"`
}

type RecipeUI struct {
	Tool string `json:"tool"`
	Args string `json:"args"`
}

type RecipeEdge struct {
	ID   string `json:"id"`
	From string `json:"from"`
	To   string `json:"to"`
	Port string `json:"port"`
}

type CompiledRecipe struct {
	Intro string
	Steps []CompiledStep
	Full  string
}

type CompiledStep struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

func ShippedRecipe(lane string) Recipe {
	name := NormalizeLane(lane)
	if name == "" {
		name = strings.ToLower(strings.TrimSpace(lane))
	}
	raw, err := recipeFiles.ReadFile("recipes/" + name + ".json")
	if err != nil {
		return Recipe{ID: name, Lane: name, Name: name, Goal: "Custom loop.", Must: []string{}, Caps: map[string]int{}, Nodes: []RecipeNode{}, Edges: []RecipeEdge{}}
	}
	var rec Recipe
	if err := json.Unmarshal(raw, &rec); err != nil {
		return Recipe{ID: name, Lane: name, Name: name}
	}
	return rec
}

// orderedNodes is the recipe order CompileRecipe walks: every node except start, left to right then top to bottom.
func orderedNodes(loop Recipe) []RecipeNode {
	nodes := make([]RecipeNode, 0, len(loop.Nodes))
	for _, n := range loop.Nodes {
		if n.Kind != "start" {
			nodes = append(nodes, n)
		}
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].X != nodes[j].X {
			return nodes[i].X < nodes[j].X
		}
		return nodes[i].Y < nodes[j].Y
	})
	return nodes
}

func CompileRecipe(loop Recipe) CompiledRecipe {
	nodes := orderedNodes(loop)
	number := map[string]int{}
	for i, n := range nodes {
		number[n.ID] = i + 1
	}
	intro := []string{
		loop.Name + "  ·  " + orCustom(loop.Lane),
		"Goal: " + loop.Goal,
		"",
		"This is a recipe. You execute it. You decide every If. You call the tools. You load the skills. The website does not run these steps.",
		"Before the first search, submit, or send, lock the run brief. The profile is the base and memory overrides the same field: how many, type, countries, time, counts, and values. Say those values. Ask what is still open. If a skill step already locked the brief, keep going.",
	}
	if len(loop.Must) > 0 {
		intro = append(intro, "", "Rules:")
		for _, rule := range loop.Must {
			intro = append(intro, "- "+rule)
		}
	}
	if len(loop.Caps) > 0 {
		intro = append(intro, "", "Caps:")
		keys := make([]string, 0, len(loop.Caps))
		for key := range loop.Caps {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			intro = append(intro, fmt.Sprintf("- %s: %d", key, loop.Caps[key]))
		}
	}
	var unfinished []string
	for _, problem := range ValidateRecipe(loop) {
		if wireProblem.MatchString(problem) {
			unfinished = append(unfinished, problem)
		}
	}
	if len(unfinished) > 0 {
		intro = append(intro, "", "Unfinished:")
		for _, problem := range unfinished {
			intro = append(intro, "- "+problem)
		}
	}
	byID := map[string]RecipeNode{}
	for _, n := range loop.Nodes {
		byID[n.ID] = n
	}
	dest := func(edge *RecipeEdge, fromNum int) string {
		if edge == nil {
			return "missing wire. The recipe is unfinished."
		}
		target, ok := byID[edge.To]
		if !ok {
			return "missing step"
		}
		if target.Kind == "start" {
			return "the start"
		}
		num := number[target.ID]
		again := ""
		if num > 0 && num < fromNum {
			again = " (again)"
		}
		return fmt.Sprintf("step %d · %s%s", num, target.Title, again)
	}
	findEdge := func(from, port string) *RecipeEdge {
		for i := range loop.Edges {
			if loop.Edges[i].From == from && loop.Edges[i].Port == port {
				e := loop.Edges[i]
				return &e
			}
		}
		return nil
	}
	for _, n := range loop.Nodes {
		if n.Kind == "start" {
			startOut := findEdge(n.ID, "out")
			if startOut != nil {
				intro = append(intro, "", "Begin at "+dest(startOut, 0)+".")
			}
			break
		}
	}
	steps := make([]CompiledStep, 0, len(nodes))
	for _, step := range nodes {
		n := number[step.ID]
		label := kindLabel(step.Kind)
		if step.Optional {
			label += ", optional"
		}
		if step.Disabled {
			label += ", off"
		}
		lines := []string{fmt.Sprintf("%d. %s  [%s]", n, step.Title, label)}
		if step.Disabled {
			lines = append(lines, "Skip this step.")
		} else {
			if strings.TrimSpace(step.Override) != "" {
				lines = append(lines, "Override (this wins): "+strings.TrimSpace(step.Override))
			}
			if step.Kind == "skill" && step.Skill != nil {
				lines = append(lines, "Load skill "+step.Skill.Slug+" (tag "+step.Skill.Tag+") with read_skill. Then record_use. Load only this skill now. Do not load the other lane skills.")
				lines = append(lines, "The skill brings a run brief filled from the profile and from memory. Lock how many, type, countries, time, counts, and values for what this skill can do. If this run already locked that brief, do not ask again.")
			}
			if step.Kind == "ui" && step.UI != nil {
				call := "Call " + step.UI.Tool
				if step.UI.Args != "" {
					call += " (" + step.UI.Args + ")"
				}
				call += "."
				lines = append(lines, call)
			}
			if strings.TrimSpace(step.Instruction) != "" {
				lines = append(lines, strings.TrimSpace(step.Instruction))
			}
			if len(step.Must) > 0 {
				lines = append(lines, "Must: "+strings.Join(step.Must, " "))
			}
		}
		if step.Kind == "if" {
			yes := findEdge(step.ID, "yes")
			no := findEdge(step.ID, "no")
			if step.Disabled {
				lines = append(lines, "Continue → "+dest(yes, n))
			} else {
				cond := step.Condition
				if cond == "" {
					cond = step.Title
				}
				lines = append(lines, "You decide. The website does not.")
				lines = append(lines, "YES when: "+cond)
				lines = append(lines, "YES → "+dest(yes, n))
				lines = append(lines, "NO → "+dest(no, n))
			}
		} else if step.Kind == "end" {
			outcome := "done"
			if step.Outcome == "blocked" {
				outcome = "blocked"
			}
			lines = append(lines, "Stop this lane ("+outcome+").")
		} else {
			lines = append(lines, "Then → "+dest(findEdge(step.ID, "out"), n))
		}
		steps = append(steps, CompiledStep{ID: step.ID, Text: strings.Join(lines, "\n")})
	}
	introText := strings.Join(intro, "\n")
	parts := make([]string, 0, len(steps))
	for _, step := range steps {
		parts = append(parts, step.Text)
	}
	return CompiledRecipe{Intro: introText, Steps: steps, Full: introText + "\n\n" + strings.Join(parts, "\n\n")}
}

func ValidateRecipe(loop Recipe) []string {
	var problems []string
	ids := map[string]bool{}
	starts := 0
	for _, n := range loop.Nodes {
		if ids[n.ID] {
			problems = append(problems, "Duplicate id "+n.ID)
		}
		ids[n.ID] = true
		if n.Kind == "start" {
			starts++
		}
	}
	if starts != 1 {
		problems = append(problems, loop.Name+" needs one start")
	}
	outs := map[string]bool{}
	byID := map[string]RecipeNode{}
	for _, n := range loop.Nodes {
		byID[n.ID] = n
	}
	for _, e := range loop.Edges {
		if !ids[e.From] || !ids[e.To] {
			problems = append(problems, "Dangling wire "+e.ID)
		}
		key := e.From + ":" + e.Port
		if outs[key] {
			problems = append(problems, "Two wires on "+key)
		}
		outs[key] = true
		if src, ok := byID[e.From]; ok && src.Kind == "end" {
			problems = append(problems, src.Title+" should not have a wire out")
		}
		if dst, ok := byID[e.To]; ok && dst.Kind == "start" {
			problems = append(problems, "Wire into start")
		}
	}
	for _, n := range loop.Nodes {
		if n.Kind == "if" {
			if !outs[n.ID+":yes"] {
				problems = append(problems, n.Title+" is missing yes")
			}
			if !outs[n.ID+":no"] {
				problems = append(problems, n.Title+" is missing no")
			}
		} else if n.Kind != "end" && !outs[n.ID+":out"] {
			problems = append(problems, n.Title+" is missing its out wire")
		}
	}
	return problems
}

func RecipeGraph(loop Recipe) map[string]any {
	nodes := make([]map[string]any, 0, len(loop.Nodes))
	for _, n := range loop.Nodes {
		row := map[string]any{
			"id": n.ID, "kind": n.Kind, "title": n.Title, "instruction": n.Instruction,
			"condition": n.Condition, "outcome": n.Outcome, "optional": n.Optional, "disabled": n.Disabled,
		}
		if n.Skill != nil {
			row["skill"] = n.Skill
		}
		if n.UI != nil {
			row["ui"] = n.UI
		}
		if strings.TrimSpace(n.Override) != "" {
			row["override"] = n.Override
		}
		nodes = append(nodes, row)
	}
	edges := make([]map[string]any, 0, len(loop.Edges))
	for _, e := range loop.Edges {
		edges = append(edges, map[string]any{"from": e.From, "to": e.To, "port": e.Port})
	}
	return map[string]any{"nodes": nodes, "edges": edges}
}

func LoopContext(lane string, jobs []JobView) map[string]any {
	var open []JobView
	for _, job := range jobs {
		if !job.Stopped {
			open = append(open, job)
		}
	}
	ctx := map[string]any{"lane": lane, "facts": true}
	switch NormalizeLane(lane) {
	case LaneFind:
		var shortlist, verify []string
		var sources []string
		seen := map[string]bool{}
		for _, job := range open {
			if job.Status == "expired" {
				verify = append(verify, job.ID)
			}
			if job.Status == "shortlisted" || job.Status == "apply_ready" {
				shortlist = append(shortlist, job.ID)
			}
			for _, source := range job.Sources {
				if source != "" && !seen[source] {
					seen[source] = true
					sources = append(sources, source)
				}
			}
		}
		if len(sources) > 40 {
			sources = sources[:40]
		}
		rec := ShippedRecipe(LaneFind)
		cap := FindCap
		if rec.Caps["max_shortlist_per_cycle"] > 0 {
			cap = rec.Caps["max_shortlist_per_cycle"]
		}
		if len(verify) > 0 {
			ctx["verify_expired_ids"] = verify
		}
		ctx["shortlist_count"] = len(shortlist)
		ctx["shortlist_cap"] = cap
		ctx["shortlist_ids"] = shortlist
		ctx["sources_already_seen"] = sources
	case LaneApply:
		var pending []JobView
		for _, job := range open {
			if job.Status == "apply_ready" || job.Status == "applying" {
				pending = append(pending, job)
			}
		}
		sort.SliceStable(pending, func(i, j int) bool { return pending[i].ExpiresAt < pending[j].ExpiresAt })
		ctx["pending_count"] = len(pending)
		if len(pending) > 0 {
			ctx["job_id"] = pending[0].ID
			ctx["company"] = pending[0].Company
			ctx["title"] = pending[0].Title
			if pending[0].ExpiresAt != "" {
				ctx["expires_at"] = pending[0].ExpiresAt
				ctx["freshness"] = pending[0].Freshness
			}
		}
		rec := ShippedRecipe(LaneApply)
		if rec.Caps["max_applies_per_day"] > 0 {
			ctx["max_applies_per_day"] = rec.Caps["max_applies_per_day"]
		}
	default:
		var pending []JobView
		for _, job := range open {
			kind := strings.ToLower(job.ApplyKind)
			if job.Status == "outreach_ready" || job.Status == "applied" {
				pending = append(pending, job)
				continue
			}
			if (kind == "network" || kind == "outreach_only") && (job.Status == "apply_ready" || job.Status == "shortlisted") {
				pending = append(pending, job)
			}
		}
		ctx["pending_count"] = len(pending)
		if len(pending) > 0 {
			ctx["job_id"] = pending[0].ID
			ctx["company"] = pending[0].Company
			ctx["title"] = pending[0].Title
		}
		rec := ShippedRecipe(LaneOutreach)
		if rec.Caps["max_outreach_touches_per_person"] > 0 {
			ctx["max_outreach_touches_per_person"] = rec.Caps["max_outreach_touches_per_person"]
		}
	}
	return ctx
}

func PlanLoop(lane, id string, jobs []JobView) map[string]any {
	return PlanRecipe(ShippedRecipe(lane), id, jobs)
}

func PlanRecipe(rec Recipe, id string, jobs []JobView) map[string]any {
	compiled := CompileRecipe(rec)
	ctx := LoopContext(rec.Lane, jobs)
	payload := map[string]any{
		"status":      "running",
		"continue":    true,
		"lane":        rec.Lane,
		"loop_id":     id,
		"instruction": compiled.Full,
		"graph":       RecipeGraph(rec),
		"context":     ctx,
	}
	if jobID, ok := ctx["job_id"].(string); ok && jobID != "" {
		payload["job_id"] = jobID
		payload["company"] = ctx["company"]
		payload["title"] = ctx["title"]
	}
	return payload
}

func kindLabel(kind string) string {
	switch kind {
	case "ui":
		return "UI call"
	case "if":
		return "If"
	case "skill":
		return "Skill"
	case "task":
		return "Task"
	case "end":
		return "End"
	default:
		return "Start"
	}
}

func orCustom(lane string) string {
	if strings.TrimSpace(lane) == "" {
		return "custom"
	}
	return lane
}
