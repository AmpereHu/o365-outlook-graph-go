package config

import (
	"os"

	"github.com/pelletier/go-toml/v2"
)

// tomlSectionMap mirrors config.py's _TOML_SECTION_MAP: [section] name ->
// {toml key -> Settings field name (snake_case)}.
var tomlSectionMap = map[string]map[string]string{
	"auth": {
		"mode":                "auth_mode",
		"tenant_id":           "tenant_id",
		"client_id":           "client_id",
		"client_secret":       "client_secret",
		"client_cert_path":    "client_cert_path",
		"mailbox_user":        "mailbox_user",
		"token_cache_backend": "token_cache_backend",
	},
	"api":   {"key": "api_key"},
	"graph": {"base": "graph_base"},
}

// loadTOMLFlat reads path and flattens [auth]/[api]/[graph] sections into
// Settings-field-name keys, mirroring config.py's _flatten_toml. The
// top-level "rules" key is skipped (rules.go reads the same file
// separately). Unmapped top-level keys pass through verbatim, matching
// Python's tolerant behavior (unknown keys are simply ignored downstream).
func loadTOMLFlat(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return flattenTOML(raw), nil
}

func flattenTOML(data map[string]any) map[string]any {
	flat := make(map[string]any)
	for key, value := range data {
		if key == "rules" {
			continue
		}
		if sectionMap, isSection := tomlSectionMap[key]; isSection {
			if sub, ok := value.(map[string]any); ok {
				for subKey, subValue := range sub {
					fieldName, ok := sectionMap[subKey]
					if !ok {
						fieldName = subKey
					}
					flat[fieldName] = subValue
				}
				continue
			}
		}
		flat[key] = value
	}
	return flat
}
