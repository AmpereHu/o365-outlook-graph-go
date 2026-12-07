package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleJSONL = `{"id":"m1","conversation_id":"c1","subject":"RE: 報價單","from":{"name":"Alice","address":"ALICE@acme.com"},"to":[{"name":"Bob","address":"bob@example.com"}],"cc":[],"received_date_time":"2026-01-02T03:04:05Z","folder":"Inbox"}
{"id":"m2","conversation_id":"c1","subject":"報價單","from":{"name":"Bob","address":"bob@example.com"},"to":[{"name":"Alice","address":"alice@acme.com"}],"cc":[{"name":"Carol","address":"carol@example.com"}],"received_date_time":"2026-01-01T00:00:00Z","folder":"Sent Items"}
`

// runCLI executes the root command in-process and returns the exit code,
// resetting the package-level flag state the real binary only sets once.
func runCLI(t *testing.T, args ...string) int {
	t.Helper()
	finalExitCode = int(ExitOK)
	jsonFlag = false
	configFlag = ""
	t.Cleanup(func() { jsonFlag = false; finalExitCode = int(ExitOK) })

	root := newRootCmd()
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		return int(ExitUsage)
	}
	return finalExitCode
}

func writeSample(t *testing.T) (dir, input string) {
	t.Helper()
	dir = t.TempDir()
	input = filepath.Join(dir, "mails.jsonl")
	if err := os.WriteFile(input, []byte(sampleJSONL), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, input
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestContacts_InputToCSV(t *testing.T) {
	dir, input := writeSample(t)
	out := filepath.Join(dir, "contacts.csv")
	if code := runCLI(t, "contacts", "--input", input, "--out", out); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	want := "\uFEFFaddress,name,from_count,to_count,cc_count,total,first_seen,last_seen\n" +
		"alice@acme.com,Alice,1,1,0,2,2026-01-01T00:00:00Z,2026-01-02T03:04:05Z\n" +
		"bob@example.com,Bob,1,1,0,2,2026-01-01T00:00:00Z,2026-01-02T03:04:05Z\n" +
		"carol@example.com,Carol,0,0,1,1,2026-01-01T00:00:00Z,2026-01-01T00:00:00Z\n"
	if got := readFile(t, out); got != want {
		t.Errorf("csv =\n%s\nwant\n%s", got, want)
	}
}

func TestContacts_InputFilterTo(t *testing.T) {
	dir, input := writeSample(t)
	out := filepath.Join(dir, "contacts.json")
	if code := runCLI(t, "contacts", "--input", input, "--to", "carol@example.com", "--out", out); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(readFile(t, out)), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 { // only m2: bob (from), alice (to), carol (cc)
		t.Fatalf("rows = %d: %v", len(rows), rows)
	}
	for _, r := range rows {
		if r["total"].(float64) != 1 {
			t.Errorf("row %v should have total 1", r)
		}
	}
}

func TestSubjects_InputToJSON(t *testing.T) {
	dir, input := writeSample(t)
	out := filepath.Join(dir, "subjects.json")
	if code := runCLI(t, "subjects", "--input", input, "--out", out); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(readFile(t, out)), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["subject"] != "報價單" || rows[0]["count"].(float64) != 2 ||
		rows[0]["first_seen"] != "2026-01-01T00:00:00Z" || rows[0]["last_seen"] != "2026-01-02T03:04:05Z" {
		t.Errorf("rows = %v", rows)
	}
}

func TestScanCommands_UsageErrors(t *testing.T) {
	dir, input := writeSample(t)
	cases := map[string][]string{
		"input with folder":          {"contacts", "--input", input, "--folder", "inbox"},
		"input with limit":           {"subjects", "--input", input, "--limit", "5"},
		"input with all-folders":     {"contacts", "--input", input, "--all-folders"},
		"recursive without folder":   {"contacts", "--input", input, "--recursive"},
		"bad out extension":          {"contacts", "--input", input, "--out", filepath.Join(dir, "x.txt")},
		"bad date":                   {"subjects", "--input", input, "--after", "2026/01/01"},
		"missing input file":         {"contacts", "--input", filepath.Join(dir, "nope.jsonl")},
		"export json without out":    {"export", "--json"},
		"out parent dir missing":     {"contacts", "--input", input, "--out", filepath.Join(dir, "missing", "x.csv")},
		"export out parent missing":  {"export", "--out", filepath.Join(dir, "missing", "x.jsonl")},
		"export recursive no folder": {"export", "--recursive", "--out", filepath.Join(dir, "x.jsonl")},
	}
	for name, args := range cases {
		if code := runCLI(t, args...); code != int(ExitUsage) {
			t.Errorf("%s: exit = %d, want %d", name, code, ExitUsage)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "x.txt")); !os.IsNotExist(err) {
		t.Error("bad-extension run must not create the output file")
	}
}

func TestContacts_InputHumanTableToStdout(t *testing.T) {
	_, input := writeSample(t)
	r, w, _ := os.Pipe()
	orig := os.Stdout
	os.Stdout = w
	code := runCLI(t, "contacts", "--input", input)
	w.Close()
	os.Stdout = orig
	got, _ := io.ReadAll(r)
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if out := string(got); !strings.Contains(out, "alice@acme.com") || !strings.Contains(out, "address") {
		t.Errorf("table output = %q", out)
	}
}
