package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveConfigFile_Priority(t *testing.T) {
	// Resolve symlinks up front (macOS: t.TempDir() lives under /var, which
	// is a symlink to /private/var; os.Getwd() after os.Chdir returns the
	// resolved, non-symlinked form). Building expected paths from the same
	// resolved base avoids spurious mismatches against ResolveConfigFile's
	// os.Getwd()-derived result.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cwdFile := filepath.Join(dir, DefaultConfigFilename)
	if err := os.WriteFile(cwdFile, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(dir, "env.toml")
	if err := os.WriteFile(envFile, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	overrideFile := filepath.Join(dir, "override.toml")
	if err := os.WriteFile(overrideFile, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}

	restoreWD := chdir(t, dir)
	defer restoreWD()

	t.Run("none set falls back to CWD", func(t *testing.T) {
		configFileOverride = ""
		t.Setenv(ConfigFileEnvVar, "")
		if got := ResolveConfigFile(); got != cwdFile {
			t.Errorf("got %q, want %q", got, cwdFile)
		}
	})

	t.Run("env var wins over CWD", func(t *testing.T) {
		configFileOverride = ""
		t.Setenv(ConfigFileEnvVar, envFile)
		if got := ResolveConfigFile(); got != envFile {
			t.Errorf("got %q, want %q", got, envFile)
		}
	})

	t.Run("--config override wins over env var", func(t *testing.T) {
		t.Setenv(ConfigFileEnvVar, envFile)
		if err := SetConfigFile(overrideFile); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = SetConfigFile("") }()
		if got := ResolveConfigFile(); got != overrideFile {
			t.Errorf("got %q, want %q", got, overrideFile)
		}
	})

	t.Run("no config file anywhere yields empty string", func(t *testing.T) {
		configFileOverride = ""
		t.Setenv(ConfigFileEnvVar, "")
		emptyDir := t.TempDir()
		restore := chdir(t, emptyDir)
		defer restore()
		if got := ResolveConfigFile(); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})
}

func TestSetConfigFile_MissingPathIsUsageError(t *testing.T) {
	defer func() { _ = SetConfigFile("") }()
	err := SetConfigFile(filepath.Join(t.TempDir(), "does-not-exist.toml"))
	if err == nil {
		t.Fatal("expected error for missing config file")
	}
}

func TestLoadTOMLFlat_SectionMapping(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "o365mail.toml")
	content := `
[auth]
mode = "delegated"
tenant_id = "11111111-2222-3333-4444-555555555555"
client_id = "66666666-7777-8888-9999-000000000000"

[api]
key = "secret-key"

[graph]
base = "https://graph.microsoft.com/beta"

[[rules]]
name = "should-be-skipped"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	flat, err := loadTOMLFlat(path)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"auth_mode":  "delegated",
		"tenant_id":  "11111111-2222-3333-4444-555555555555",
		"client_id":  "66666666-7777-8888-9999-000000000000",
		"api_key":    "secret-key",
		"graph_base": "https://graph.microsoft.com/beta",
	}
	for k, want := range want {
		got, ok := flat[k]
		if !ok {
			t.Errorf("missing flattened key %q", k)
			continue
		}
		if got != want {
			t.Errorf("flat[%q] = %v, want %v", k, got, want)
		}
	}
	if _, ok := flat["rules"]; ok {
		t.Error("rules key should be skipped by flattenTOML")
	}
}

func TestLoad_PriorityArgsOverEnvOverTOML(t *testing.T) {
	dir := t.TempDir()
	restore := chdir(t, dir)
	defer restore()
	configFileOverride = ""

	tomlPath := filepath.Join(dir, DefaultConfigFilename)
	content := "[auth]\ntenant_id = \"from-toml\"\nclient_id = \"from-toml\"\n"
	if err := os.WriteFile(tomlPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("TOML value used when nothing else set", func(t *testing.T) {
		// t.Setenv(key, "") would set the var to an empty string, which is
		// a *present* (if empty) env var and would legitimately win over
		// TOML per the priority order — not what this subtest is after.
		// Ensure it's genuinely absent instead.
		unsetenv(t, "O365MAIL_TENANT_ID")
		s, err := Load(Settings{})
		if err != nil {
			t.Fatal(err)
		}
		if s.TenantID != "from-toml" {
			t.Errorf("TenantID = %q, want from-toml", s.TenantID)
		}
	})

	t.Run("env var overrides TOML", func(t *testing.T) {
		t.Setenv("O365MAIL_TENANT_ID", "from-env")
		s, err := Load(Settings{})
		if err != nil {
			t.Fatal(err)
		}
		if s.TenantID != "from-env" {
			t.Errorf("TenantID = %q, want from-env", s.TenantID)
		}
	})

	t.Run("explicit init value overrides everything", func(t *testing.T) {
		t.Setenv("O365MAIL_TENANT_ID", "from-env")
		s, err := Load(Settings{TenantID: "from-args"})
		if err != nil {
			t.Fatal(err)
		}
		if s.TenantID != "from-args" {
			t.Errorf("TenantID = %q, want from-args", s.TenantID)
		}
	})
}

func TestLoad_EnvLookupIsCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	restore := chdir(t, dir)
	defer restore()
	configFileOverride = ""

	t.Setenv("o365mail_client_id", "lowercase-env-value")
	s, err := Load(Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if s.ClientID != "lowercase-env-value" {
		t.Errorf("ClientID = %q, want lowercase-env-value (pydantic-settings env lookup is case-insensitive)", s.ClientID)
	}
}

func TestLoad_Defaults(t *testing.T) {
	dir := t.TempDir()
	restore := chdir(t, dir)
	defer restore()
	configFileOverride = ""

	s, err := Load(Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if s.AuthMode != "delegated" {
		t.Errorf("AuthMode = %q, want delegated", s.AuthMode)
	}
	if s.TokenCacheBackend != "file" {
		t.Errorf("TokenCacheBackend = %q, want file", s.TokenCacheBackend)
	}
	if s.GraphBase != "https://graph.microsoft.com/v1.0" {
		t.Errorf("GraphBase = %q, want default", s.GraphBase)
	}
}

// unsetenv ensures key is absent from the environment for the duration of
// the test, restoring whatever it was afterwards. Unlike t.Setenv(key,
// ""), this makes os.LookupEnv report "not present" rather than "present
// with an empty value" — the two are different inputs to Load()'s
// case-insensitive env scan.
func unsetenv(t *testing.T, key string) {
	t.Helper()
	orig, wasSet := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if wasSet {
			_ = os.Setenv(key, orig)
		}
	})
}

// chdir changes the working directory for the duration of a test and
// returns a func to restore it.
func chdir(t *testing.T, dir string) func() {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	return func() { _ = os.Chdir(orig) }
}
