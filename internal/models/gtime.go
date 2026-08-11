package models

import (
	"fmt"
	"time"
)

// GraphTime wraps time.Time to match pydantic v2's datetime JSON contract
// exactly: Graph often returns 7-digit (100ns tick) fractional seconds,
// which pydantic silently truncates (not rounds) to microsecond precision;
// on the way out, it renders exactly 6 zero-padded fractional digits when
// non-zero, and omits the fraction entirely when it's exactly zero. Both
// behaviors were verified against pydantic v2 directly (see CLAUDE.md
// query item #9) rather than assumed.
type GraphTime struct {
	time.Time
}

// NewGraphTime truncates t to microsecond precision, matching Python
// datetime's native resolution.
func NewGraphTime(t time.Time) GraphTime {
	return GraphTime{t.UTC().Truncate(time.Microsecond)}
}

func (t *GraphTime) UnmarshalJSON(b []byte) error {
	s := string(b)
	if s == "null" || s == `""` {
		*t = GraphTime{}
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	parsed, err := parseGraphTimeString(s)
	if err != nil {
		return err
	}
	*t = parsed
	return nil
}

// parseGraphTimeString parses an already-unquoted Graph timestamp string
// (used when the caller decoded the surrounding JSON generically into
// map[string]any, so the value arrives as a plain Go string rather than
// raw JSON bytes).
func parseGraphTimeString(s string) (GraphTime, error) {
	parsed, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return GraphTime{}, fmt.Errorf("parse Graph timestamp %q: %w", s, err)
	}
	return NewGraphTime(parsed), nil
}

func (t GraphTime) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}
	u := t.Time.UTC()
	micro := u.Nanosecond() / 1000
	if micro == 0 {
		return []byte(`"` + u.Format("2006-01-02T15:04:05") + `Z"`), nil
	}
	return []byte(fmt.Sprintf(`"%s.%06dZ"`, u.Format("2006-01-02T15:04:05"), micro)), nil
}
