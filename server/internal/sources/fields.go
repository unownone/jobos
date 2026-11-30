package sources

import (
	"strconv"
	"strings"
)

func str(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	switch v := m[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return ""
	}
}

func firstStr(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if v := str(m, key); v != "" {
			return v
		}
	}
	return ""
}

// firstURL returns the first nonempty string, including the first nonempty
// entry when the field is an array. The string is kept as written, query included.
func firstURL(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, key := range keys {
		switch v := m[key].(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		case []any:
			for _, item := range v {
				text, ok := item.(string)
				if !ok {
					continue
				}
				if s := strings.TrimSpace(text); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func obj(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	child, _ := m[key].(map[string]any)
	return child
}

func employmentOf(v any) string {
	switch t := v.(type) {
	case string:
		text := strings.TrimSpace(t)
		if text == "" {
			return "unknown"
		}
		return text
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			text, ok := item.(string)
			text = strings.TrimSpace(text)
			if ok && text != "" {
				parts = append(parts, text)
			}
		}
		if len(parts) == 0 {
			return "unknown"
		}
		return strings.Join(parts, ", ")
	default:
		return "unknown"
	}
}

func workplaceLabel(raw string) string {
	text := strings.ToLower(strings.TrimSpace(raw))
	text = strings.ReplaceAll(text, "_", "-")
	text = strings.ReplaceAll(text, " ", "")
	switch text {
	case "on-site", "onsite":
		return "on-site"
	case "remote", "fully", "telecommute":
		return "remote"
	case "hybrid":
		return "hybrid"
	case "unspecified":
		return "unspecified"
	case "none":
		return "on-site"
	default:
		return ""
	}
}

func setWorkplace(hit *Hit, raw string) {
	if label := workplaceLabel(raw); label != "" {
		hit.Workplace = label
	}
}

func rangePay(min, max float64, currency, period string) string {
	text := trimNum(min) + "-" + trimNum(max)
	if currency = strings.TrimSpace(currency); currency != "" {
		text += " " + currency
	}
	if period = strings.TrimSpace(period); period != "" {
		text += " / " + period
	}
	return text
}

func trimNum(n float64) string {
	if n == float64(int64(n)) {
		return strconv.FormatInt(int64(n), 10)
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

func employerPay(hit *Hit, pay string) {
	pay = strings.TrimSpace(pay)
	if pay == "" {
		return
	}
	hit.Pay = pay
	hit.SalaryPresent = !strings.Contains(strings.ToLower(pay), "est.")
}

func boolFalse(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	value, ok := m[key].(bool)
	return ok && !value
}
