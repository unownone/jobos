package httpapi

import (
	"fmt"
	"math"
	"strings"

	"github.com/gin-gonic/gin"
)

func annotateTools(tools []gin.H) []gin.H {
	for i, tool := range tools {
		name, _ := tool["name"].(string)
		readOnly := strings.HasPrefix(name, "list_") || strings.HasPrefix(name, "get_") || strings.HasPrefix(name, "read_") ||
			name == "whoami" || name == "meta" || name == "evaluate_lane" || name == "ask_session_lanes" || name == "route_ask" ||
			name == "candidate_status" || name == "onboarding" || name == "recall_memory" || name == "dashboard" || name == "hygiene" || name == "a2a_directory" ||
			name == "normalize_hit"
		destructive := strings.HasPrefix(name, "delete_") || name == "revoke_invite" || name == "disable_agent" ||
			name == "vacuum" || name == "decline_recording" || name == "stop_job"
		tool["annotations"] = gin.H{
			"readOnlyHint":    readOnly,
			"destructiveHint": destructive,
			"idempotentHint":  readOnly || strings.HasPrefix(name, "update_") || name == "patch_skill" || name == "identify",
		}
		tools[i] = tool
	}
	return tools
}

func validateToolArgs(name string, args map[string]any) string {
	if args == nil {
		args = map[string]any{}
	}
	for key := range args {
		switch strings.ToLower(key) {
		case "password", "passwd", "current_password", "recovery", "recovery_code":
			return "passwords are not accepted as tool arguments"
		}
	}
	var schema gin.H
	for _, tool := range toolCatalog() {
		if tool["name"] == name {
			schema, _ = tool["inputSchema"].(gin.H)
			break
		}
	}
	if schema == nil {
		return "unknown tool " + name
	}
	props, _ := schema["properties"].(gin.H)
	if props == nil {
		props = gin.H{}
	}
	additional, _ := schema["additionalProperties"].(bool)
	for key, value := range args {
		spec, ok := props[key]
		if !ok {
			if !additional {
				return "unknown argument: " + key
			}
			continue
		}
		if msg := checkSchema(spec, value); msg != "" {
			return key + ": " + msg
		}
	}
	return ""
}

func checkSchema(spec any, value any) string {
	body, _ := spec.(gin.H)
	if body == nil {
		if mapped, ok := spec.(map[string]any); ok {
			body = gin.H(mapped)
		}
	}
	if body == nil {
		return ""
	}
	want, _ := body["type"].(string)
	switch want {
	case "string":
		text, ok := value.(string)
		if !ok {
			return "must be a string"
		}
		if min, ok := asInt(body["minLength"]); ok && len(text) < min {
			return fmt.Sprintf("must be at least %d characters", min)
		}
		if max, ok := asInt(body["maxLength"]); ok && len(text) > max {
			return fmt.Sprintf("must be at most %d characters", max)
		}
		if msg := enumOK(body["enum"], text); msg != "" {
			return msg
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return "must be a boolean"
		}
	case "integer":
		n, ok := asNumber(value)
		if !ok || n != math.Trunc(n) {
			return "must be an integer"
		}
	case "array":
		if _, ok := value.([]any); !ok {
			return "must be an array"
		}
	case "object":
		if _, ok := value.(map[string]any); !ok {
			return "must be an object"
		}
	}
	return ""
}

func enumOK(raw any, value string) string {
	switch list := raw.(type) {
	case []string:
		if len(list) == 0 {
			return ""
		}
		for _, item := range list {
			if item == value {
				return ""
			}
		}
		return "is not an allowed value"
	case []any:
		if len(list) == 0 {
			return ""
		}
		for _, item := range list {
			if strAny(item) == value {
				return ""
			}
		}
		return "is not an allowed value"
	default:
		return ""
	}
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}

func asNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case jsonNumber:
		return 0, false
	default:
		return 0, false
	}
}

// jsonNumber keeps the number helper from importing encoding/json for one case.
type jsonNumber interface{ Float64() (float64, error) }
