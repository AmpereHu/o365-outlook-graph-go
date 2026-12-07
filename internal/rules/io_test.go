package rules

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadRules_YAML_UnquotedDateScalar(t *testing.T) {
	// yaml.v3 resolves an unquoted `after: 2026-01-01` as an implicit
	// !!timestamp node; this test pins down that decoding it into
	// DateRange.After (*string) still yields the literal "2026-01-01"
	// text rather than erroring or mangling the value — verified
	// empirically rather than assumed (see CLAUDE.md).
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.yaml")
	content := `
version: 1
rules:
  - name: invoices-from-acme
    sender: billing@acme.com
    subject_contains: invoice
    received:
      after: 2026-01-01
    has_attachments: true
    folder: inbox
    max_results: 100
  - name: urgent-unread
    text: urgent OR critical
    is_read: false
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := LoadRules(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d rules, want 2", len(got))
	}

	r0 := got[0]
	if r0.Name == nil || *r0.Name != "invoices-from-acme" {
		t.Errorf("name = %v", r0.Name)
	}
	if r0.Received == nil || r0.Received.After == nil {
		t.Fatal("received.after should be set")
	}
	if *r0.Received.After != "2026-01-01" {
		t.Errorf("received.after = %q, want 2026-01-01", *r0.Received.After)
	}
	if r0.Received.Before != nil {
		t.Errorf("received.before should be nil, got %v", *r0.Received.Before)
	}
	if r0.MaxResults == nil || *r0.MaxResults != 100 {
		t.Errorf("max_results = %v, want 100", r0.MaxResults)
	}
	// Neither rule sets order_desc — must default to true (pydantic's
	// order_desc: bool = True), not Go's bool zero-value false.
	if !r0.EffectiveOrderDesc() {
		t.Error("EffectiveOrderDesc() should default to true when order_desc is absent from the file")
	}
	if r0.EffectiveTop() != 25 {
		t.Errorf("EffectiveTop() = %d, want 25 (absent from file)", r0.EffectiveTop())
	}

	r1 := got[1]
	if r1.Text == nil || *r1.Text != "urgent OR critical" {
		t.Errorf("text = %v", r1.Text)
	}
	if r1.IsRead == nil || *r1.IsRead != false {
		t.Errorf("is_read = %v, want false", r1.IsRead)
	}
}

func TestLoadRules_ExampleFileParses(t *testing.T) {
	// Exercise the actual shipped rules.example.yaml, not just an inline
	// fixture — catches drift if the example file's shape changes.
	path := findRepoFile(t, "rules.example.yaml")
	got, err := LoadRules(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("expected at least one rule in rules.example.yaml")
	}
}

func TestSelectRule_NotFound(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.yaml")
	content := "version: 1\nrules:\n  - name: a\n    sender: a@b.com\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := LoadRules(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SelectRule(list, "does-not-exist"); err == nil {
		t.Fatal("expected error for unknown rule name")
	}
}

func TestLoadRules_JSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.json")
	content := `{"version":1,"rules":[{"name":"a","sender":"a@b.com","received":{"after":"2026-01-01","before":null}}]}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRules(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Received == nil || *got[0].Received.After != "2026-01-01" {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestLoadRules_TOML_UnquotedLocalDate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.toml")
	content := `
[[rules]]
name = "invoices-from-acme"
sender = "billing@acme.com"
has_attachments = true
received = { after = 2026-01-01 }
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRules(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d rules, want 1", len(got))
	}
	if got[0].Received == nil || got[0].Received.After == nil || *got[0].Received.After != "2026-01-01" {
		t.Fatalf("received.after not parsed correctly: %+v", got[0].Received)
	}
}

func TestLoadRules_UnsupportedExtension(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.txt")
	if err := os.WriteFile(path, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRules(path); err == nil {
		t.Fatal("expected error for unsupported extension")
	}
}

// findRepoFile locates a file relative to the repo root by walking up from
// the test's working directory (which go test sets to the package dir).
func findRepoFile(t *testing.T, name string) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		candidate := filepath.Join(dir, name)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not find %s by walking up from package dir", name)
		}
		dir = parent
	}
}

func TestLoadRules_TOML_Recipient(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "o365mail.toml")
	content := `
[[rules]]
name = "to-bob"
recipient = "bob@example.com"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRules(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Recipient == nil || *got[0].Recipient != "bob@example.com" {
		t.Fatalf("recipient not loaded: %+v", got)
	}
}

func TestLoadRules_YAMLAndJSON_Recipient(t *testing.T) {
	files := map[string]string{
		"rules.yaml": "rules:\n  - name: to-bob\n    recipient: bob@example.com\n",
		"rules.json": `{"rules":[{"name":"to-bob","recipient":"bob@example.com"}]}`,
	}
	for name, content := range files {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := LoadRules(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(got) != 1 || got[0].Recipient == nil || *got[0].Recipient != "bob@example.com" {
			t.Fatalf("%s: recipient not loaded: %+v", name, got)
		}
	}
}
