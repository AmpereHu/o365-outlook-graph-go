package services

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSafeFilename_AvoidsWindowsReservedNames is a 1:1 port of
// test_services.py's test_safe_filename_avoids_windows_reserved_names.
func TestSafeFilename_AvoidsWindowsReservedNames(t *testing.T) {
	cases := map[string]string{
		"CON.txt":     "_CON.txt",
		"nul":         "_nul",
		"com1.pdf":    "_com1.pdf",
		"LPT9":        "_LPT9",
		"console.txt": "console.txt", // not reserved despite the CON prefix
		"report.pdf":  "report.pdf",
	}
	for in, want := range cases {
		if got := SafeFilename(in); got != want {
			t.Errorf("SafeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSafeFilename_PathTraversal is a port of
// test_download_attachment_sanitizes_filename's expectation that
// "../../etc/passwd" resolves to just "passwd".
func TestSafeFilename_PathTraversal(t *testing.T) {
	if got := SafeFilename("../../etc/passwd"); got != "passwd" {
		t.Errorf("SafeFilename(traversal) = %q, want passwd", got)
	}
}

func TestSafeFilename_ControlAndUnsafeChars(t *testing.T) {
	if got := SafeFilename("a<b>c:d\"e?f*g|h.txt"); got != "a_b_c_d_e_f_g_h.txt" {
		t.Errorf("got %q", got)
	}
	if got := SafeFilename("a\x00b\x1fc.txt"); got != "a_b_c.txt" {
		t.Errorf("got %q", got)
	}
}

func TestSafeFilename_EmptyFallsBackToAttachment(t *testing.T) {
	if got := SafeFilename("..."); got != "attachment" {
		t.Errorf("SafeFilename(all dots) = %q, want attachment", got)
	}
}

func TestUniquePath_AvoidsOverwrite(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "report.pdf")
	if err := os.WriteFile(existing, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := uniquePath(existing)
	want := filepath.Join(dir, "report(1).pdf")
	if got != want {
		t.Errorf("uniquePath = %q, want %q", got, want)
	}
}

func TestUniquePath_NoCollisionReturnsAsIs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.pdf")
	if got := uniquePath(path); got != path {
		t.Errorf("uniquePath = %q, want %q", got, path)
	}
}
