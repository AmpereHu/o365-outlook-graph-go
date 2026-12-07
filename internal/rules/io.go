package rules

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// ruleFile is the top-level rule file shape shared by YAML/JSON:
// {"version": 1, "rules": [...]}. Mirrors rules_io.py's load_rules.
type ruleFile struct {
	Version int                 `json:"version" yaml:"version"`
	Rules   []models.SearchRule `json:"rules" yaml:"rules"`
}

// LoadRules loads a rule file, dispatching on extension exactly like
// rules_io.py's load_rules (.yaml/.yml/.json/.toml).
func LoadRules(path string) ([]models.SearchRule, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".toml":
		return loadRulesTOML(path)
	case ".yaml", ".yml":
		return loadRulesYAML(path)
	case ".json":
		return loadRulesJSON(path)
	default:
		return nil, apperr.NewUsageError("不支援的規則檔副檔名：%s（請用 .yaml/.yml/.json/.toml）", ext)
	}
}

// SelectRule finds a rule by name, mirroring rules_io.py's select_rule
// (KeyError -> NOT_FOUND in Python's exit-code contract).
func SelectRule(rulesList []models.SearchRule, name string) (models.SearchRule, error) {
	for _, r := range rulesList {
		if r.Name != nil && *r.Name == name {
			return r, nil
		}
	}
	return models.SearchRule{}, apperr.NewNotFoundError("%s", name)
}

func loadRulesYAML(path string) ([]models.SearchRule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rf ruleFile
	if err := yaml.Unmarshal(data, &rf); err != nil {
		return nil, apperr.NewUsageError("規則檔格式錯誤：%v", err)
	}
	if rf.Rules == nil {
		return nil, apperr.NewUsageError("規則檔格式錯誤：頂層需為含 `rules` 清單的物件。")
	}
	return rf.Rules, nil
}

func loadRulesJSON(path string) ([]models.SearchRule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rf ruleFile
	if err := json.Unmarshal(data, &rf); err != nil {
		return nil, apperr.NewUsageError("規則檔格式錯誤：%v", err)
	}
	if rf.Rules == nil {
		return nil, apperr.NewUsageError("規則檔格式錯誤：頂層需為含 `rules` 清單的物件。")
	}
	return rf.Rules, nil
}

// loadRulesTOML handles [[rules]] arrays (e.g. inside o365mail.toml).
// go-toml/v2 decodes unquoted TOML local dates (`after = 2026-01-01`) as
// toml.LocalDate rather than a Go string, so — unlike YAML/JSON, whose
// values are always plain text/quoted strings — this path needs a generic
// decode + manual field-by-field conversion rather than a direct struct
// tag mapping.
func loadRulesTOML(path string) ([]models.SearchRule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return nil, apperr.NewUsageError("規則檔格式錯誤：%v", err)
	}
	rawRules, ok := raw["rules"].([]any)
	if !ok {
		return nil, apperr.NewUsageError("規則檔格式錯誤：頂層需為含 `rules` 清單的物件。")
	}
	out := make([]models.SearchRule, 0, len(rawRules))
	for _, item := range rawRules {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, ruleFromTOMLMap(m))
	}
	return out, nil
}

func ruleFromTOMLMap(m map[string]any) models.SearchRule {
	r := models.SearchRule{}
	r.Name = strPtr(m, "name")
	r.Text = strPtr(m, "text")
	r.Sender = strPtr(m, "sender")
	r.Recipient = strPtr(m, "recipient")
	r.SubjectContains = strPtr(m, "subject_contains")
	r.BodyContains = strPtr(m, "body_contains")
	r.AttachmentName = strPtr(m, "attachment_name")
	r.Folder = strPtr(m, "folder")
	r.HasAttachments = boolPtr(m, "has_attachments")
	r.IsRead = boolPtr(m, "is_read")
	if top, ok := intVal(m, "top"); ok {
		r.Top = &top
	}
	if mr, ok := intVal(m, "max_results"); ok {
		r.MaxResults = &mr
	}
	r.OrderDesc = boolPtr(m, "order_desc")
	if recv, ok := m["received"].(map[string]any); ok {
		dr := models.DateRange{
			After:  dateStrPtr(recv, "after"),
			Before: dateStrPtr(recv, "before"),
		}
		r.Received = &dr
	}
	return r
}

func strPtr(m map[string]any, key string) *string {
	if v, ok := m[key].(string); ok {
		return &v
	}
	return nil
}

func boolPtr(m map[string]any, key string) *bool {
	if v, ok := m[key].(bool); ok {
		return &v
	}
	return nil
}

func intVal(m map[string]any, key string) (int, bool) {
	switch v := m[key].(type) {
	case int64:
		return int(v), true
	case int:
		return v, true
	}
	return 0, false
}

// dateStrPtr converts a TOML date-like value (toml.LocalDate, time.Time,
// or a plain quoted string) to a "YYYY-MM-DD" string pointer.
func dateStrPtr(m map[string]any, key string) *string {
	v, ok := m[key]
	if !ok {
		return nil
	}
	var s string
	switch t := v.(type) {
	case string:
		s = t
	case fmt.Stringer:
		s = t.String()
	default:
		return nil
	}
	return &s
}
