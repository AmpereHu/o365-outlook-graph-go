package models

// Helpers for pulling typed values out of a decoded Graph JSON object
// (map[string]any, where encoding/json decodes numbers as float64 and a
// missing key or explicit JSON null both come back as a nil interface).
// Mirrors the small amount of defensive obj.get(...) coercion scattered
// through models/*.py's from_graph constructors.

func graphStr(v any) string {
	s, _ := v.(string)
	return s
}

func graphStrPtr(v any) *string {
	s, ok := v.(string)
	if !ok || s == "" {
		return nil
	}
	return &s
}

func graphBool(v any) bool {
	b, _ := v.(bool)
	return b
}

func graphInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return 0
	}
}

func graphIntPtr(v any) *int {
	switch n := v.(type) {
	case float64:
		i := int(n)
		return &i
	case int:
		return &n
	default:
		return nil
	}
}
