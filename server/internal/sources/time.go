package sources

import (
	"math"
	"strconv"
	"strings"
	"time"
)

var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05",
	"2006-01-02",
	"Mon, 02 Jan 2006 15:04:05 MST",
	"Mon, 02 Jan 2006 15:04:05 -0700",
}

func iso(v any) (string, bool) {
	parsed, ok := parseTime(v)
	if !ok {
		return "", false
	}
	return parsed.UTC().Format(time.RFC3339), true
}

func parseTime(v any) (time.Time, bool) {
	text, ok := v.(string)
	if !ok {
		return time.Time{}, false
	}
	text = strings.TrimSpace(text)
	if text == "" || relativeClock(text) {
		return time.Time{}, false
	}
	for _, layout := range timeLayouts {
		parsed, err := time.Parse(layout, text)
		if err == nil {
			return parsed.UTC(), true
		}
	}
	return time.Time{}, false
}

func relativeClock(text string) bool {
	low := strings.ToLower(text)
	return strings.Contains(low, "posted") || strings.Contains(low, "ago") || strings.Contains(low, "today") || strings.Contains(low, "yesterday")
}

func firstISO(m map[string]any, keys ...string) (string, bool) {
	for _, key := range keys {
		if when, ok := iso(m[key]); ok {
			return when, true
		}
	}
	return "", false
}

// leverCreated accepts only a 13-digit createdAt. Any other integer stays unknown.
func leverCreated(v any) (string, bool) {
	switch n := v.(type) {
	case float64:
		if n != math.Trunc(n) || n < 0 {
			return "", false
		}
		whole := int64(n)
		if digits(whole) != 13 {
			return "", false
		}
		return time.UnixMilli(whole).UTC().Format(time.RFC3339), true
	case string:
		text := strings.TrimSpace(n)
		if len(text) != 13 {
			return "", false
		}
		whole, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return "", false
		}
		return time.UnixMilli(whole).UTC().Format(time.RFC3339), true
	default:
		return "", false
	}
}

// epochSeconds reads a unix timestamp. 13-digit values are milliseconds.
func epochSeconds(v any) (string, bool) {
	n, ok := num(v)
	if !ok || n != math.Trunc(n) || n <= 0 {
		return "", false
	}
	whole := int64(n)
	var parsed time.Time
	switch digits(whole) {
	case 10:
		parsed = time.Unix(whole, 0)
	case 13:
		parsed = time.UnixMilli(whole)
	default:
		return "", false
	}
	return parsed.UTC().Format(time.RFC3339), true
}

func digits(n int64) int {
	if n < 0 {
		n = -n
	}
	count := 1
	for n >= 10 {
		n /= 10
		count++
	}
	return count
}

func num(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func firstNum(m map[string]any, keys ...string) (float64, bool) {
	if m == nil {
		return 0, false
	}
	for _, key := range keys {
		if n, ok := num(m[key]); ok {
			return n, true
		}
	}
	return 0, false
}
