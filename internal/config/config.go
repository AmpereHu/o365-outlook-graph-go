// Package config resolves application settings from CLI flags, environment
// variables (prefix O365MAIL_), o365mail.toml, and .env — in that priority
// order, mirroring the Python config.py exactly (including its quirks) so
// the two binaries can share the same config file and env vars.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// EnvPrefix is prepended to every Settings field's upper-cased name.
	EnvPrefix = "O365MAIL_"
	// ConfigFileEnvVar lets services that can't pass a CLI flag (e.g. a
	// launchd-started `serve`) point at a config file.
	ConfigFileEnvVar = "O365MAIL_CONFIG_FILE"
	// DefaultConfigFilename is looked for in the current working directory
	// when nothing else specifies a config file.
	DefaultConfigFilename = "o365mail.toml"
)

// Settings mirrors o365mail/config.py's Settings model field-for-field.
type Settings struct {
	AuthMode          string
	TenantID          string
	ClientID          string
	ClientSecret      string
	ClientCertPath    string
	MailboxUser       string
	TokenCacheBackend string
	APIKey            string
	GraphBase         string
}

// defaults matches the pydantic field defaults in config.py.
func defaults() Settings {
	return Settings{
		AuthMode:          "delegated",
		TokenCacheBackend: "file",
		GraphBase:         "https://graph.microsoft.com/v1.0",
	}
}

var configFileOverride string // set via --config; empty means "no override"

// SetConfigFile records an explicit --config path (highest priority in
// ResolveConfigFile). It mirrors config.py's set_config_file: a path that
// doesn't exist is a hard error so the CLI can map it to ExitCode USAGE.
func SetConfigFile(path string) error {
	if path == "" {
		configFileOverride = ""
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return fmt.Errorf("設定檔不存在：%s", path)
	}
	configFileOverride = path
	return nil
}

// ResolveConfigFile mirrors config.py's resolve_config_file(): --config
// override, then O365MAIL_CONFIG_FILE, then ./o365mail.toml in CWD. Returns
// "" when none apply (equivalent to Python's None).
func ResolveConfigFile() string {
	if configFileOverride != "" {
		return configFileOverride
	}
	if envPath := os.Getenv(ConfigFileEnvVar); envPath != "" {
		return envPath
	}
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	candidate := filepath.Join(cwd, DefaultConfigFilename)
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		return candidate
	}
	return ""
}

// Load resolves Settings using the same priority order as Python's
// settings_customise_sources: init/CLI args > env vars > o365mail.toml > .env.
// initValues carries CLI-flag-derived overrides (only non-empty string
// fields are treated as "explicitly set", matching Typer's None-default
// semantics for the fields this package cares about).
func Load(initValues Settings) (Settings, error) {
	s := defaults()

	// Lowest priority first, so higher-priority sources overwrite.
	if dotenvVals, err := loadDotenv(".env"); err == nil {
		applyEnvMap(&s, dotenvVals)
	} else if !os.IsNotExist(err) {
		return Settings{}, fmt.Errorf("讀取 .env 失敗：%w", err)
	}

	if tomlPath := ResolveConfigFile(); tomlPath != "" {
		flat, err := loadTOMLFlat(tomlPath)
		if err != nil {
			return Settings{}, fmt.Errorf("讀取設定檔失敗：%w", err)
		}
		applyFieldMap(&s, flat)
	}

	// Real environment variables (case-insensitive lookup, matching
	// pydantic-settings which lower-cases env names before matching).
	applyEnvMap(&s, caseInsensitiveEnviron())

	applyNonEmpty(&s, initValues)

	return s, nil
}

// fieldEnvNames maps each Settings field to its O365MAIL_ env var suffix.
var fieldEnvNames = map[string]string{
	"AuthMode":          "AUTH_MODE",
	"TenantID":          "TENANT_ID",
	"ClientID":          "CLIENT_ID",
	"ClientSecret":      "CLIENT_SECRET",
	"ClientCertPath":    "CLIENT_CERT_PATH",
	"MailboxUser":       "MAILBOX_USER",
	"TokenCacheBackend": "TOKEN_CACHE_BACKEND",
	"APIKey":            "API_KEY",
	"GraphBase":         "GRAPH_BASE",
}

func applyEnvMap(s *Settings, env map[string]string) {
	for field, suffix := range fieldEnvNames {
		key := strings.ToLower(EnvPrefix + suffix)
		if v, ok := env[key]; ok {
			setField(s, field, v)
		}
	}
}

// caseInsensitiveEnviron returns the current process environment as a map
// keyed by lower-cased variable name, matching pydantic-settings' behavior
// of lower-casing env var names before comparison (unlike a naive
// os.Getenv, which is case-sensitive on POSIX).
func caseInsensitiveEnviron() map[string]string {
	out := make(map[string]string)
	for _, kv := range os.Environ() {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) != 2 {
			continue
		}
		out[strings.ToLower(parts[0])] = parts[1]
	}
	return out
}

func setField(s *Settings, field, value string) {
	switch field {
	case "AuthMode":
		s.AuthMode = value
	case "TenantID":
		s.TenantID = value
	case "ClientID":
		s.ClientID = value
	case "ClientSecret":
		s.ClientSecret = value
	case "ClientCertPath":
		s.ClientCertPath = value
	case "MailboxUser":
		s.MailboxUser = value
	case "TokenCacheBackend":
		s.TokenCacheBackend = value
	case "APIKey":
		s.APIKey = value
	case "GraphBase":
		s.GraphBase = value
	}
}

// fieldSnakeNames maps each Settings field to the snake_case name used by
// the flattened TOML map (toml.go's flattenTOML) — i.e. the pydantic field
// name. Deliberately an explicit table rather than a derived
// PascalCase->snake_case conversion: Go field names like TenantID/APIKey
// contain multi-letter acronyms that a naive "insert _ before each
// uppercase rune" converter mangles (TenantID -> tenant_i_d, not
// tenant_id).
var fieldSnakeNames = map[string]string{
	"AuthMode":          "auth_mode",
	"TenantID":          "tenant_id",
	"ClientID":          "client_id",
	"ClientSecret":      "client_secret",
	"ClientCertPath":    "client_cert_path",
	"MailboxUser":       "mailbox_user",
	"TokenCacheBackend": "token_cache_backend",
	"APIKey":            "api_key",
	"GraphBase":         "graph_base",
}

// applyFieldMap applies a flattened TOML map (already mapped from
// [section].key to Settings field names by toml.go's flattenTOML) onto s.
func applyFieldMap(s *Settings, flat map[string]any) {
	for field, snake := range fieldSnakeNames {
		if v, ok := flat[snake]; ok {
			setField(s, field, toStringValue(v))
		}
	}
}

func applyNonEmpty(s *Settings, override Settings) {
	if override.AuthMode != "" {
		s.AuthMode = override.AuthMode
	}
	if override.TenantID != "" {
		s.TenantID = override.TenantID
	}
	if override.ClientID != "" {
		s.ClientID = override.ClientID
	}
	if override.ClientSecret != "" {
		s.ClientSecret = override.ClientSecret
	}
	if override.ClientCertPath != "" {
		s.ClientCertPath = override.ClientCertPath
	}
	if override.MailboxUser != "" {
		s.MailboxUser = override.MailboxUser
	}
	if override.TokenCacheBackend != "" {
		s.TokenCacheBackend = override.TokenCacheBackend
	}
	if override.APIKey != "" {
		s.APIKey = override.APIKey
	}
	if override.GraphBase != "" {
		s.GraphBase = override.GraphBase
	}
}

func toStringValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case int:
		return strconv.Itoa(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", t)
	}
}
