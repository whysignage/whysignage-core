package triggers

import (
	"fmt"
	"strconv"
	"strings"
)

// LookupPath resolves either a direct key or a dot-separated nested path inside row.
func LookupPath(row map[string]any, dottedPath string) (any, bool) {
	if row == nil || strings.TrimSpace(dottedPath) == "" {
		return nil, false
	}
	path := strings.TrimSpace(dottedPath)
	if v, ok := row[path]; ok {
		return v, true
	}
	var cur any = row
	for _, seg := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[seg]
		if !exists {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

// EvaluateFeedCondition checks whether at least one parsed feed row satisfies expr (e.g. "current.temperature_2m > 32" or "title contains allerta").
// Empty expr matches the first row when rows is non-empty.
func EvaluateFeedCondition(rows []map[string]any, expr string) (bool, map[string]any) {
	if len(rows) == 0 {
		return false, nil
	}
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return true, rows[0]
	}

	field, op, want, ok := parseConditionExpr(trimmed)
	if !ok {
		return false, nil
	}
	for _, row := range rows {
		val, exists := LookupPath(row, field)
		if !exists || val == nil {
			continue
		}
		if matchConditionValue(val, op, want) {
			return true, row
		}
	}
	return false, nil
}

func parseConditionExpr(expr string) (field, op, want string, ok bool) {
	lower := strings.ToLower(expr)
	if idx := strings.Index(lower, " contains "); idx > 0 {
		field = strings.TrimSpace(expr[:idx])
		want = trimQuotes(strings.TrimSpace(expr[idx+len(" contains "):]))
		return field, "contains", want, field != "" && want != ""
	}
	for _, cand := range []string{">=", "<=", "!=", "==", "=", ">", "<"} {
		if idx := strings.Index(expr, cand); idx > 0 {
			field = strings.TrimSpace(expr[:idx])
			want = trimQuotes(strings.TrimSpace(expr[idx+len(cand):]))
			return field, cand, want, field != "" && want != ""
		}
	}
	return "", "", "", false
}

func trimQuotes(s string) string {
	if len(s) >= 2 {
		if (s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func matchConditionValue(actual any, op, want string) bool {
	actualStr := strings.TrimSpace(fmt.Sprint(actual))
	switch op {
	case "contains":
		return strings.Contains(strings.ToLower(actualStr), strings.ToLower(want))
	case ">", ">=", "<", "<=":
		aNum, okA := toFloat64(actual, actualStr)
		wNum, errW := strconv.ParseFloat(want, 64)
		if !okA || errW != nil {
			return false
		}
		switch op {
		case ">":
			return aNum > wNum
		case ">=":
			return aNum >= wNum
		case "<":
			return aNum < wNum
		case "<=":
			return aNum <= wNum
		}
	case "==", "=":
		if aNum, okA := toFloat64(actual, actualStr); okA {
			if wNum, errW := strconv.ParseFloat(want, 64); errW == nil {
				return aNum == wNum
			}
		}
		return strings.EqualFold(actualStr, want)
	case "!=":
		if aNum, okA := toFloat64(actual, actualStr); okA {
			if wNum, errW := strconv.ParseFloat(want, 64); errW == nil {
				return aNum != wNum
			}
		}
		return !strings.EqualFold(actualStr, want)
	}
	return false
}

func toFloat64(v any, s string) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}
