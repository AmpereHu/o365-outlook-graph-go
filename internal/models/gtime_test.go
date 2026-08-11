package models

import (
	"encoding/json"
	"testing"
)

// These cases were verified against pydantic v2 directly (see CLAUDE.md
// query item #9) rather than assumed:
//   - 7-digit (100ns tick) fractions are truncated, not rounded, to
//     microseconds.
//   - Non-zero fractions render as exactly 6 zero-padded digits.
//   - A zero fraction renders with no fractional part at all.
func TestGraphTime_JSONRoundTrip(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"7-digit truncates down", `"2026-06-01T10:00:00.1234567Z"`, `"2026-06-01T10:00:00.123456Z"`},
		{"7-digit truncates, not rounds, near a boundary", `"2026-06-01T10:00:00.9999995Z"`, `"2026-06-01T10:00:00.999999Z"`},
		{"zero fraction omitted", `"2026-06-01T10:00:00Z"`, `"2026-06-01T10:00:00Z"`},
		{"6-digit already exact", `"2026-06-01T10:00:00.100000Z"`, `"2026-06-01T10:00:00.100000Z"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var gt GraphTime
			if err := json.Unmarshal([]byte(c.input), &gt); err != nil {
				t.Fatal(err)
			}
			out, err := json.Marshal(gt)
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != c.want {
				t.Errorf("got %s, want %s", out, c.want)
			}
		})
	}
}

func TestGraphTime_NilPointerMarshalsNull(t *testing.T) {
	type wrapper struct {
		T *GraphTime `json:"t"`
	}
	out, err := json.Marshal(wrapper{T: nil})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"t":null}` {
		t.Errorf("got %s, want {\"t\":null}", out)
	}
}
