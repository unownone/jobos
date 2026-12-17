package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/unownone/jobos/server/internal/store"
	"sort"
	"strings"
	"time"
)

type command struct {
	Key        string     `json:"operation_key"`
	RunID      string     `json:"run_id"`
	JobID      string     `json:"job_id"`
	Target     int        `json:"target"`
	Sources    []string   `json:"sources"`
	Brief      brief      `json:"brief"`
	Source     string     `json:"source"`
	Worker     string     `json:"worker"`
	Epoch      int        `json:"epoch"`
	Cursor     string     `json:"cursor"`
	Records    []evidence `json:"records"`
	Stage      string     `json:"stage"`
	Reclassify bool       `json:"reclassify"`
	Failure    string     `json:"failure"`
	Done       bool       `json:"done"`
	Exhausted  bool       `json:"exhausted"`
	Name       string     `json:"name"`
	Board      string     `json:"board_id"`
	IDs        []string   `json:"job_ids"`
	Rule       bool       `json:"classify"`
	Remove     bool       `json:"remove"`
	Preview    string     `json:"preview"`
}
type receipt struct {
	Digest string
	Result gin.H
}
type workspace struct {
	Runs     map[string]*run
	Boards   map[string]*board
	Receipts map[string]receipt
	Revision int
}

func digestOf(v any) string { b, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func readWorkspace(data []byte) (workspace, error) {
	w := workspace{Runs: map[string]*run{}, Boards: map[string]*board{}, Receipts: map[string]receipt{}}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &w); err != nil {
			return w, err
		}
	}
	return w, nil
}
func readOp(op string) bool {
	return strings.HasPrefix(op, "get_") || strings.HasPrefix(op, "list_") || strings.HasPrefix(op, "preview_")
}
func workflow(ctx context.Context, db store.Store, a, actor, op string, in command, now func() time.Time) (gin.H, error) {
	if op == "get_capabilities" {
		return gin.H{"schema_version": 2, "native_boards": true, "durable_runs": true, "discovery_execution": false}, nil
	}
	write := !readOp(op)
	if a == "" || write && (in.Key == "" || actor == "") {
		return nil, errString("workspace, authenticated actor and operation_key required")
	}
	var res gin.H
	load := op == "checkpoint_run" || strings.Contains(op, "board")
	err := db.Workflow(ctx, a, write, load, func(raw []byte, jobs map[string]store.Job, delta *store.BoardDelta) ([]byte, []store.WorkflowMutation, error) {
		// Sample after the store acquired its locks, including on a contended lease renewal.
		t := now().UTC()
		w, err := readWorkspace(raw)
		if err != nil {
			return nil, nil, err
		}
		hash := digestOf([]any{op, in})
		if rec, ok := w.Receipts[in.Key]; write && ok {
			if rec.Digest != hash {
				return nil, nil, errString("operation_key conflict")
			}
			res = rec.Result
			res["replayed"] = true
			if op == "assign_jobs_to_boards" {
				res["changed"] = 0
				res["changed_ids"] = []string{}
			}
			return raw, nil, nil
		}
		var dirty []store.WorkflowMutation
		if strings.Contains(op, "board") {
			res, err = w.boardCommand(op, in, jobs, delta)
		} else {
			res, dirty, err = w.runCommand(op, a, actor, in, jobs, t)
		}
		if err != nil || !write {
			return nil, nil, err
		}
		res["receipt"] = in.Key
		w.Receipts[in.Key] = receipt{hash, res}
		data, err := json.Marshal(w)
		return data, dirty, err
	})
	return res, err
}
func (s *Server) workflowAPI(c *gin.Context) {
	p := principalFrom(c)
	op := c.Param("op")
	args := map[string]any{}
	if c.Request.Method == "GET" {
		if !readOp(op) {
			fail(c, 405, "POST required")
			return
		}
		for k := range c.Request.URL.Query() {
			args[k] = c.Query(k)
		}
	} else if c.ShouldBindJSON(&args) != nil {
		fail(c, 422, "JSON required")
		return
	}
	if !workflowAllowed(p.Role, op) {
		fail(c, 403, "insufficient role")
		return
	}
	result, err := s.workflowTool(c, p.AccountID, p.UserID, op, args)
	if err != nil {
		fail(c, 409, err.Error())
		return
	}
	c.JSON(200, result)
}
func (s *Server) workflowTool(c *gin.Context, a, actor, op string, args map[string]any) (gin.H, error) {
	if _, ok := workflowFields[op]; !ok {
		return nil, errString("unsupported operation")
	}
	for _, field := range strings.Fields(workflowFields[op]) {
		if !strings.HasSuffix(field, "?") && args[field] == nil {
			return nil, errString("missing " + field)
		}
	}
	if msg := validateToolArgs(op, args); msg != "" {
		return nil, errString(msg)
	}
	var in command
	if err := json.Unmarshal(mustJSON(args), &in); err != nil {
		return nil, err
	}
	res, err := workflow(c.Request.Context(), s.DB, a, actor, op, in, time.Now)
	if err == nil && (op == "checkpoint_run" || op == "assign_jobs_to_boards" || op == "create_board") {
		s.invalidateJobs(c, a)
		s.RT.Publish(a, "job", gin.H{"action": "refresh"})
	}
	return res, err
}

var workflowFields = map[string]string{
	"get_capabilities": "", "list_runs": "", "get_run": "run_id job_id?",
	"start_run": "target sources brief", "revise_run": "run_id brief", "pause_run": "run_id", "cancel_run": "run_id", "resume_run": "run_id",
	"claim_partition": "run_id source worker", "heartbeat_partition": "run_id source epoch",
	"checkpoint_run": "run_id source epoch cursor? records? stage? reclassify? failure? done? exhausted?",
	"list_boards":    "", "create_board": "name", "preview_board_assignment": "board_id? job_ids? classify? remove? run_id?",
	"assign_jobs_to_boards": "board_id? job_ids? classify? remove? run_id? preview",
}

func workflowCatalog() []gin.H {
	var tools []gin.H
	for op, fields := range workflowFields {
		props := gin.H{}
		required := []string{}
		if !readOp(op) {
			fields += " operation_key"
		}
		for _, field := range strings.Fields(fields) {
			k := strings.TrimSuffix(field, "?")
			if field == k {
				required = append(required, k)
			}
			spec := gin.H{"type": "string"}
			switch k {
			case "target", "epoch":
				spec["type"] = "integer"
			case "brief":
				spec = objectSchema("profile_version city country days allow_unpublished requirements")
			case "sources", "job_ids":
				spec = gin.H{"type": "array", "items": gin.H{"type": "string"}}
			case "records":
				spec = gin.H{"type": "array", "items": objectSchema("source checked_at employer req_id title canonical_url apply_url expires_at original_date first_seen repost_date date_quality apply_check mode eligible_countries city level requirements experience availability fit pay_status guaranteed_cash vested_public_rsus variable_bonus illiquid_options large_public")}
			case "done", "exhausted", "classify", "remove", "reclassify":
				spec["type"] = "boolean"
			}
			props[k] = spec
		}
		tools = append(tools, gin.H{"name": op, "description": "jobOS v2 " + strings.ReplaceAll(op, "_", " ") + ". Discovery never grants permission to submit or send.", "inputSchema": gin.H{"type": "object", "properties": props, "additionalProperties": false, "required": required}})
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i]["name"].(string) < tools[j]["name"].(string) })
	return tools
}
func objectSchema(keys string) gin.H {
	props := gin.H{}
	for _, k := range strings.Fields(keys) {
		typ := "string"
		switch k {
		case "days":
			typ = "integer"
		case "allow_unpublished":
			typ = "boolean"
		case "eligible_countries":
			props[k] = gin.H{"type": "array", "items": gin.H{"type": "string"}}
			continue
		}
		props[k] = gin.H{"type": typ}
	}
	return gin.H{"type": "object", "properties": props, "additionalProperties": false}
}

func workflowAllowed(role, op string) bool {
	return readOp(op) || role == "admin" || role == "discovery" || role == "maintenance" && strings.Contains(op, "board")
}
