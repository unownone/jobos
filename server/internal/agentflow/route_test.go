package agentflow

import (
	"reflect"
	"strings"
	"testing"
)

func TestRouteAskPhrases(t *testing.T) {
	findLater := []string{"skill-and-mcp-catalog", "deep-research"}
	applyLater := []string{"playwright-cli"}
	outreachLater := []string{"deep-research", "draft-outreach"}
	tests := []struct {
		text     string
		lane     string
		enter    bool
		ask      bool
		specific bool
		now      string
		later    []string
	}{
		{"hey find me jobs", LaneFind, true, false, false, "job-discovery", findLater},
		{"please search for roles", LaneFind, true, false, false, "job-discovery", findLater},
		{"get started", LaneFind, true, false, false, "job-discovery", findLater},
		{"apply to these", LaneApply, true, false, false, "job-apply", applyLater},
		{"reach out to the hiring manager", LaneOutreach, true, false, false, "job-outreach", outreachLater},
		{"find jobs then apply", LaneFind, true, false, false, "job-discovery", findLater},
		{"apply then find more", LaneApply, true, false, false, "job-apply", applyLater},
		{"hi", "", false, true, false, "", nil},
		{"list jobs", "", false, false, true, "", nil},
		{"update job abc", "", false, false, true, "", nil},
		{"", "", false, true, false, "", nil},
	}
	for _, tc := range tests {
		got := RouteAsk(tc.text)
		if got.Lane != tc.lane || got.EnterLoop != tc.enter || got.AskUser != tc.ask || got.Specific != tc.specific {
			t.Fatalf("%q lane=%q enter=%v ask=%v specific=%v (%#v)", tc.text, got.Lane, got.EnterLoop, got.AskUser, got.Specific, got)
		}
		if tc.ask {
			if got.Question != askWhichLoop {
				t.Fatalf("%q question %q", tc.text, got.Question)
			}
		} else if got.Question != "" {
			t.Fatalf("%q unexpected question %q", tc.text, got.Question)
		}
		if tc.now == "" {
			if len(got.SkillsNow) != 0 || len(got.SkillsLater) != 0 || len(got.MCPs) != 0 {
				t.Fatalf("%q skills %#v %#v %#v", tc.text, got.SkillsNow, got.SkillsLater, got.MCPs)
			}
		} else if len(got.SkillsNow) != 1 || got.SkillsNow[0] != tc.now || !reflect.DeepEqual(got.SkillsLater, tc.later) {
			t.Fatalf("%q skills now %#v later %#v", tc.text, got.SkillsNow, got.SkillsLater)
		}
		if tc.specific && !strings.Contains(got.Instruction, "Do not start a loop") {
			t.Fatalf("%q instruction %q", tc.text, got.Instruction)
		}
		if tc.enter {
			assertEnterInstruction(t, tc.text, got)
		}
	}
}

func TestResumePreparationRoutesAsSpecificAction(t *testing.T) {
	for _, text := range []string{"tailor my resume for job 123", "customize résumé for this role"} {
		got := RouteAsk(text)
		if !got.Specific || got.EnterLoop || got.AskUser || got.Intent != "resume_prepare" || !strings.Contains(got.Instruction, "do not start an apply loop") {
			t.Fatalf("%q routed incorrectly: %#v", text, got)
		}
	}
	got := RouteAsk("don't tailor my resume")
	if got.Specific || got.Intent != "blocked" || strings.Contains(got.Instruction, "resume_variant") {
		t.Fatalf("negated résumé request routed incorrectly: %#v", got)
	}
}

func TestRouteAskHonorsNegation(t *testing.T) {
	tests := []struct {
		text     string
		specific bool
	}{
		{"don't delete job abc", false},
		{"do not update job abc", false},
		{"delete job abc", true},
		{"dont delete job abc", false},
		{"Don't delete job abc", false},
		{"never delete job abc", false},
		{"no delete job abc", false},
		{"stop delete job abc", false},
		{"stop job abc", true},
		{"please don't delete job abc", false},
	}
	for _, tc := range tests {
		got := RouteAsk(tc.text)
		if got.Specific != tc.specific || got.EnterLoop {
			t.Fatalf("%q specific=%v enter=%v (%#v)", tc.text, got.Specific, got.EnterLoop, got)
		}
		if tc.specific {
			if !strings.Contains(got.Instruction, "Use the matching tool") {
				t.Fatalf("%q instruction %q", tc.text, got.Instruction)
			}
			continue
		}
		if got.AskUser {
			t.Fatalf("%q should not ask which loop (%#v)", tc.text, got)
		}
		lower := strings.ToLower(got.Instruction)
		if !strings.Contains(lower, "forbade") || !strings.Contains(lower, "must not call the tool") {
			t.Fatalf("%q instruction %q", tc.text, got.Instruction)
		}
	}
}

func TestRouteAskEdges(t *testing.T) {
	cases := []struct {
		text     string
		lane     string
		enter    bool
		ask      bool
		specific bool
	}{
		{"HEY FIND ME JOBS", LaneFind, true, false, false},
		{"hey, find me jobs!", LaneFind, true, false, false},
		{"get me a job", LaneFind, true, false, false},
		{"help me get a job", LaneFind, true, false, false},
		{"I wanna apply", LaneApply, true, false, false},
		{"Let's look for openings", LaneFind, true, false, false},
		{"cold email the recruiter", LaneOutreach, true, false, false},
		{"email the hiring manager", LaneOutreach, true, false, false},
		{"easy apply this role", LaneApply, true, false, false},
		{"please list jobs", "", false, false, true},
		{"get skill job-discovery", "", false, false, true},
		{"get started", LaneFind, true, false, false},
		{"hello", "", false, true, false},
		{"thanks", "", false, true, false},
		{"what is the weather", "", false, true, false},
	}
	for _, tc := range cases {
		got := RouteAsk(tc.text)
		if got.Lane != tc.lane || got.EnterLoop != tc.enter || got.AskUser != tc.ask || got.Specific != tc.specific {
			t.Fatalf("%q got lane=%q enter=%v ask=%v specific=%v", tc.text, got.Lane, got.EnterLoop, got.AskUser, got.Specific)
		}
	}
	find := RouteAsk("find me jobs")
	if len(find.MCPs) != 1 || find.MCPs[0].Slug != "indeed" || find.MCPs[0].Required || find.MCPs[0].When != "Search" {
		t.Fatalf("find mcp %#v", find.MCPs)
	}
	if !strings.Contains(find.MCPs[0].Ask, "ask the human") {
		t.Fatal(find.MCPs[0].Ask)
	}
	apply := RouteAsk("apply to these")
	if len(apply.MCPs) != 0 || !strings.Contains(apply.Instruction, "not an MCP") {
		t.Fatalf("apply %#v %s", apply.MCPs, apply.Instruction)
	}
	out := RouteAsk("reach out")
	if len(out.MCPs) != 1 || out.MCPs[0].Slug != "gmail" || !out.MCPs[0].Required || !strings.Contains(out.MCPs[0].Ask, "resume PDF") {
		t.Fatalf("outreach mcp %#v", out.MCPs)
	}
}

func TestSkillPlanFollowsShippedOrder(t *testing.T) {
	now, later := SkillPlan(ShippedRecipe(LaneFind))
	if now != "job-discovery" || !reflect.DeepEqual(later, []string{"skill-and-mcp-catalog", "deep-research"}) {
		t.Fatalf("find %s %#v", now, later)
	}
	now, later = SkillPlan(ShippedRecipe(LaneApply))
	if now != "job-apply" || !reflect.DeepEqual(later, []string{"playwright-cli"}) {
		t.Fatalf("apply %s %#v", now, later)
	}
	now, later = SkillPlan(ShippedRecipe(LaneOutreach))
	if now != "job-outreach" || !reflect.DeepEqual(later, []string{"deep-research", "draft-outreach"}) {
		t.Fatalf("outreach %s %#v", now, later)
	}
}

func TestEndNudge(t *testing.T) {
	done := EndNudge(LaneFind, "done")
	running := EndNudge(LaneFind, "running")
	empty := EndNudge(LaneFind, "")
	waiting := EndNudge(LaneFind, "awaiting_skillify")
	if done.Lane != LaneApply || running != done || empty != done || waiting != done {
		t.Fatalf("find done %#v running %#v empty %#v waiting %#v", done, running, empty, waiting)
	}
	if !strings.Contains(done.Prompt, "shortlist is ready to apply") || !strings.Contains(done.Instruction, "until the human says so") {
		t.Fatalf("find done copy %#v", done)
	}
	if strings.Contains(done.Instruction, "start_loop") {
		t.Fatal(done.Instruction)
	}
	blocked := EndNudge(LaneFind, "blocked")
	if blocked.Lane != "" && blocked.Lane != LaneFind {
		t.Fatalf("find blocked lane %q", blocked.Lane)
	}
	for _, want := range []string{"browser", "Apply is next", "Do not pretend find succeeded", "until the human says so"} {
		if !strings.Contains(blocked.Instruction, want) {
			t.Fatalf("find blocked missing %q in %q", want, blocked.Instruction)
		}
	}
	applyDone := EndNudge(LaneApply, "done")
	if applyDone.Lane != LaneOutreach || !strings.Contains(applyDone.Instruction, "resume PDF") || !strings.Contains(applyDone.Instruction, "LinkedIn note") {
		t.Fatalf("%#v", applyDone)
	}
	applyBlocked := EndNudge(LaneApply, "blocked")
	if applyBlocked.Lane != LaneFind {
		t.Fatalf("apply blocked lane %q", applyBlocked.Lane)
	}
	for _, want := range []string{"nudge find", "browser", "work-auth", "Do not invent a job"} {
		if !strings.Contains(applyBlocked.Instruction, want) {
			t.Fatalf("apply blocked missing %q in %q", want, applyBlocked.Instruction)
		}
	}
	outDone := EndNudge(LaneOutreach, "done")
	if outDone.Lane != LaneFind || !strings.Contains(outDone.Prompt, "Apply if packets are still open") {
		t.Fatalf("%#v", outDone)
	}
	outBlocked := EndNudge(LaneOutreach, "blocked")
	for _, want := range []string{"apply", "find", "mailbox", "PDF", "Do not invent a contact"} {
		blob := outBlocked.Prompt + " " + outBlocked.Instruction
		if !strings.Contains(blob, want) {
			t.Fatalf("outreach blocked missing %q in %#v", want, outBlocked)
		}
	}
}

func TestSelectUseSkillsCapsAndDropsOtherLanes(t *testing.T) {
	skills := []UseCandidate{
		{ID: "1", Slug: "job-apply", Name: "Job apply", Platform: "acme"},
		{ID: "2", Slug: "greenhouse", Name: "Greenhouse", Platform: "acme"},
		{ID: "3", Slug: "lever", Name: "Lever", Tags: "acme"},
		{ID: "4", Slug: "ashby", Name: "Ashby", Body: "acme"},
	}
	recs := []UseCandidate{
		{ID: "r1", Origin: "memory", Status: "pending", Body: "unrelated"},
		{ID: "r2", Origin: "memory", Status: "pending", Body: "acme portal"},
		{ID: "r3", Origin: "tool", Status: "pending", Body: "acme"},
	}
	got := SelectUseSkills(LaneFind, "Acme", "", skills, recs)
	if len(got) != 2 || got[0].Slug != "greenhouse" || got[1].Slug != "lever" {
		t.Fatalf("%#v", got)
	}
	got = SelectUseSkills(LaneFind, "Acme", "greenhouse", []UseCandidate{
		{ID: "2", Slug: "greenhouse", Name: "Greenhouse"},
	}, recs)
	if len(got) != 2 || got[0].Kind != "skill" || got[1].Kind != "recording" || got[1].ID != "r2" {
		t.Fatalf("%#v", got)
	}
	got = SelectUseSkills(LaneApply, "Acme", "", []UseCandidate{
		{ID: "1", Slug: "job-apply", Name: "Apply", Platform: "acme"},
		{ID: "9", Slug: "job-discovery", Platform: "acme"},
	}, nil)
	if len(got) != 1 || got[0].Slug != "job-apply" {
		t.Fatalf("%#v", got)
	}
	got = SelectUseSkills(LaneOutreach, "", "gmail", nil, []UseCandidate{
		{ID: "r4", Origin: "memory", Status: "pending", SkillID: "gmail-flow"},
	})
	if len(got) != 1 || got[0].ID != "r4" {
		t.Fatalf("%#v", got)
	}
}

func TestEndNodesMatchNudge(t *testing.T) {
	checks := []struct {
		lane, id, outcome string
	}{
		{LaneFind, "f-done", "done"},
		{LaneFind, "f-block", "blocked"},
		{LaneApply, "a-done", "done"},
		{LaneApply, "a-block", "blocked"},
		{LaneApply, "a-empty", "blocked"},
		{LaneOutreach, "o-done", "done"},
		{LaneOutreach, "o-block", "blocked"},
		{LaneOutreach, "o-none", "blocked"},
	}
	for _, tc := range checks {
		rec := ShippedRecipe(tc.lane)
		var instr string
		for _, n := range rec.Nodes {
			if n.ID == tc.id {
				instr = n.Instruction
			}
		}
		nudge := EndNudge(tc.lane, tc.outcome)
		if instr == "" || !strings.Contains(instr, nudge.Instruction) {
			t.Fatalf("%s missing %q in %q", tc.id, nudge.Instruction, instr)
		}
	}
}

func assertEnterInstruction(t *testing.T, text string, got AskDecision) {
	t.Helper()
	for _, want := range []string{
		"Do not ask which loop",
		"report_capabilities",
		"set_session_lanes to include " + got.Lane,
		"evaluate_lane",
		"start_loop",
		"Load only " + got.SkillsNow[0] + " now",
		"skills_later",
		"only when that recipe step says so",
		"Do not ask permission to start the loop",
	} {
		if !strings.Contains(got.Instruction, want) {
			t.Fatalf("%q missing %q in %q", text, want, got.Instruction)
		}
	}
	if got.Lane == LaneFind && !strings.Contains(got.Instruction, "indeed") {
		t.Fatal(got.Instruction)
	}
	if got.Lane == LaneOutreach && !strings.Contains(got.Instruction, "gmail") {
		t.Fatal(got.Instruction)
	}
	if got.Lane == LaneApply && !strings.Contains(got.Instruction, "not an MCP") {
		t.Fatal(got.Instruction)
	}
}

func TestDiscoveryConstraints(t *testing.T) {
	for text, want := range map[string]string{
		"Discovery only. No applications or outreach. Find 100 Apply Ready roles, Bengaluru onsite/hybrid or India-eligible remote, originally posted within 14 days, unpublished pay allowed. Parallel research, no recommendations before review.": "find",
		"Create boards for my jobs: Remote, Fortune and Normal": "board_admin",
		"List jobs on the Remote board":                         "board_read",
		"Do not apply or send outreach":                         "blocked",
	} {
		d := RouteAsk(text)
		if d.Lane != want && !strings.Contains(d.Instruction, want) {
			t.Errorf("%s -> %s %s", text, d.Lane, d.Instruction)

		}
	}
}
func TestNamedBoardLookup(t *testing.T) {
	for _, ask := range []string{"show my A-List board", "fetch the Open Source board", "list boards", "get jobs from my outreach board"} {
		d := RouteAsk(ask)
		if !d.Specific || d.EnterLoop || d.AskUser || !strings.Contains(d.Instruction, "boards_only") || !strings.Contains(d.Instruction, "list_jobs") {
			t.Fatalf("%q: %+v", ask, d)
		}
	}
	if d := RouteAsk("don't fetch my A-List board"); d.Specific || d.EnterLoop {
		t.Fatal(d)
	}
}

func TestTrackingCommands(t *testing.T) {
	for ask, tool := range map[string]string{"create an A-List board": "manage_board", "pin job 3 to my board": "manage_board", "link this person to job 3": "update_person", "list contacts": "list_people"} {
		d := RouteAsk(ask)
		if !d.Specific || d.EnterLoop || !strings.Contains(d.Instruction, tool) {
			t.Fatal(ask, d)
		}
	}
}
