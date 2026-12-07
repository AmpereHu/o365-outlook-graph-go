package models

// DateRange mirrors models/rule.py's DateRange. after is inclusive (>=),
// before is exclusive (<). Dates are plain "YYYY-MM-DD" (no time
// component), so a simple string is used rather than GraphTime.
type DateRange struct {
	After  *string `json:"after"`  // "YYYY-MM-DD" or nil
	Before *string `json:"before"` // "YYYY-MM-DD" or nil
}

// SearchRule mirrors models/rule.py's SearchRule field-for-field, including
// JSON field names (used by POST /v1/messages/search's body and rule
// files). Field order matches the Python model for byte-level golden
// parity where practical.
//
// Top and OrderDesc are pointers even though pydantic declares them as
// plain `int`/`bool` with defaults (25 / true), specifically so decoders
// (YAML/JSON/TOML rule files, and later the REST API's request body) can
// tell "field absent, use the pydantic default" apart from "field
// explicitly set to Go's zero value" (0 / false) — collapsing that
// distinction is not academic here: an omitted order_desc must still mean
// true, and Go's bool zero value is false, so treating "absent" as
// "false" would silently invert filter-mode's sort behavior for every
// rule file that (like both example files) never mentions order_desc.
// Use EffectiveTop()/EffectiveOrderDesc() rather than reading the pointers
// directly.
type SearchRule struct {
	Name   *string `json:"name" yaml:"name,omitempty"`
	Text   *string `json:"text" yaml:"text,omitempty"`
	Sender *string `json:"sender" yaml:"sender,omitempty"`
	// Recipient is a Go-only extension (no Python counterpart): matches
	// messages whose To or Cc contains this exact address.
	Recipient       *string    `json:"recipient" yaml:"recipient,omitempty"`
	SubjectContains *string    `json:"subject_contains" yaml:"subject_contains,omitempty"`
	BodyContains    *string    `json:"body_contains" yaml:"body_contains,omitempty"`
	AttachmentName  *string    `json:"attachment_name" yaml:"attachment_name,omitempty"`
	Received        *DateRange `json:"received" yaml:"received,omitempty"`
	HasAttachments  *bool      `json:"has_attachments" yaml:"has_attachments,omitempty"`
	IsRead          *bool      `json:"is_read" yaml:"is_read,omitempty"`
	Folder          *string    `json:"folder" yaml:"folder,omitempty"`
	Top             *int       `json:"top" yaml:"top,omitempty"`
	MaxResults      *int       `json:"max_results" yaml:"max_results,omitempty"`
	OrderDesc       *bool      `json:"order_desc" yaml:"order_desc,omitempty"`
}

// DefaultTop mirrors models/rule.py's SearchRule.top default.
const DefaultTop = 25

// EffectiveTop returns the pydantic-equivalent value: the explicit Top if
// set, else DefaultTop.
func (r SearchRule) EffectiveTop() int {
	if r.Top != nil {
		return *r.Top
	}
	return DefaultTop
}

// EffectiveOrderDesc returns the pydantic-equivalent value: the explicit
// OrderDesc if set, else true.
func (r SearchRule) EffectiveOrderDesc() bool {
	if r.OrderDesc != nil {
		return *r.OrderDesc
	}
	return true
}

// NewSearchRule returns a zero-value SearchRule (all fields absent),
// matching pydantic's SearchRule() with all-default construction — use
// EffectiveTop()/EffectiveOrderDesc() to read the defaulted values.
func NewSearchRule() SearchRule {
	return SearchRule{}
}

// RuleStrategy mirrors models/rule.py's RuleStrategy StrEnum.
type RuleStrategy string

const (
	StrategySearch RuleStrategy = "search"
	StrategyFilter RuleStrategy = "filter"
)

// GraphQuery is compile_rule's output: ready-to-send Graph query
// parameters. Mirrors models/rule.py's GraphQuery dataclass.
type GraphQuery struct {
	Strategy       RuleStrategy
	PathSuffix     string
	Params         []QueryParam // ordered, not a map — see graphx/query.go
	Headers        map[string]string
	MaxResults     *int
	ClientSortDesc bool
}

// QueryParam is a single ordered key/value pair. rule_compiler.py inserts
// $select, $top, ($search|$filter), $orderby in that exact order; Python's
// dict preserves insertion order and httpx's query encoder follows it, so
// Go needs an ordered structure rather than a map to reproduce the same
// query string byte-for-byte (see graphx/query.go).
type QueryParam struct {
	Key   string
	Value string
}
