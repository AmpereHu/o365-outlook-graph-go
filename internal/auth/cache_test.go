package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/AzureAD/microsoft-authentication-library-for-go/apps/cache"
)

// fakeSerializer is a minimal cache.Serializer test double so FileCache can
// be exercised without a real MSAL app.
type fakeSerializer struct {
	data []byte
}

func (f *fakeSerializer) Marshal() ([]byte, error) { return f.data, nil }
func (f *fakeSerializer) Unmarshal(b []byte) error { f.data = append([]byte(nil), b...); return nil }

var _ cache.Marshaler = (*fakeSerializer)(nil)
var _ cache.Unmarshaler = (*fakeSerializer)(nil)

func TestFileCache_ReplaceOnMissingFileAndDir_IsNotAnError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "does-not-exist-yet", "token_cache.bin")
	fc := NewFileCache(path)

	fs := &fakeSerializer{}
	if err := fc.Replace(context.Background(), fs, cache.ReplaceHints{}); err != nil {
		t.Fatalf("Replace on missing file/dir should be a no-op, got: %v", err)
	}
}

func TestFileCache_ExportThenReplace_RoundTrips(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token_cache.bin")
	fc := NewFileCache(path)

	want := []byte(`{"AccessToken":{},"Account":{},"RefreshToken":{},"IdToken":{},"AppMetadata":{}}`)
	if err := fc.Export(context.Background(), &fakeSerializer{data: want}, cache.ExportHints{}); err != nil {
		t.Fatalf("Export failed: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("expected cache file to exist: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("expected 0600 permissions, got %o", info.Mode().Perm())
	}

	fs2 := &fakeSerializer{}
	if err := fc.Replace(context.Background(), fs2, cache.ReplaceHints{}); err != nil {
		t.Fatalf("Replace failed: %v", err)
	}
	if string(fs2.data) != string(want) {
		t.Errorf("round-trip mismatch: got %s, want %s", fs2.data, want)
	}
}

func TestFileCache_Export_SkipsWriteWhenContentUnchanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token_cache.bin")
	fc := NewFileCache(path)

	data := []byte(`{"AccessToken":{}}`)
	if err := fc.Export(context.Background(), &fakeSerializer{data: data}, cache.ExportHints{}); err != nil {
		t.Fatal(err)
	}
	first, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	// Exporting identical content again should be a no-op (mirrors msal's
	// has_state_changed): the file's mtime must not change.
	if err := fc.Export(context.Background(), &fakeSerializer{data: data}, cache.ExportHints{}); err != nil {
		t.Fatal(err)
	}
	second, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !first.ModTime().Equal(second.ModTime()) {
		t.Error("Export rewrote the file even though content was unchanged")
	}
}

func TestFileCache_Export_AbandonsWriteWhenFileChangedSinceLastReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token_cache.bin")
	fc := NewFileCache(path)

	original := []byte(`{"AccessToken":{},"marker":"original"}`)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}

	// Simulate a Replace() having read the original content.
	fs := &fakeSerializer{}
	if err := fc.Replace(context.Background(), fs, cache.ReplaceHints{}); err != nil {
		t.Fatal(err)
	}

	// Another process writes a newer version in the meantime.
	external := []byte(`{"AccessToken":{},"marker":"written-by-another-process"}`)
	if err := os.WriteFile(path, external, 0o600); err != nil {
		t.Fatal(err)
	}

	// Our Export should detect the on-disk change and refuse to clobber it.
	ours := []byte(`{"AccessToken":{},"marker":"ours"}`)
	if err := fc.Export(context.Background(), &fakeSerializer{data: ours}, cache.ExportHints{}); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(external) {
		t.Errorf("Export clobbered a newer external write: got %s, want %s (the external write)", got, external)
	}
}

func TestFileCache_Clear_RemovesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token_cache.bin")
	fc := NewFileCache(path)

	if err := fc.Export(context.Background(), &fakeSerializer{data: []byte("{}")}, cache.ExportHints{}); err != nil {
		t.Fatal(err)
	}
	if err := fc.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected file to be removed, stat err = %v", err)
	}

	// Clearing an already-absent cache must not error.
	if err := fc.Clear(); err != nil {
		t.Errorf("Clear on already-missing file should be a no-op, got: %v", err)
	}
}

func TestFileCache_EvictAccessTokens(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token_cache.bin")
	fc := NewFileCache(path)

	data := []byte(`{"AccessToken":{"k":{"secret":"x"}},"RefreshToken":{"k":{"secret":"y"}}}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := fc.EvictAccessTokens(); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["AccessToken"]; ok {
		t.Error("AccessToken section should have been evicted")
	}
	if _, ok := m["RefreshToken"]; !ok {
		t.Error("RefreshToken section should be preserved")
	}
}

// TestFileCache_ConcurrentAccess_NoCorruption simulates the real-world
// scenario plan §9.2 calls out: `o365mail serve` running long-lived while
// CLI commands run concurrently against the same token cache file. Each
// goroutine gets its own *FileCache pointed at the same path (rather than
// sharing one Go-level instance) so the only thing coordinating them is
// the OS flock on token_cache.bin.lock — exactly as it would be across
// separate real processes, not just separate goroutines in one.
func TestFileCache_ConcurrentAccess_NoCorruption(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token_cache.bin")

	const workers = 10
	const perWorker = 100 // 10 * 100 = 1000 total Export/Replace cycles

	var wg sync.WaitGroup
	errCh := make(chan error, workers*perWorker)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			fc := NewFileCache(path)
			for i := 0; i < perWorker; i++ {
				data := []byte(fmt.Sprintf(`{"AccessToken":{"w%d_%d":{"secret":"x"}}}`, worker, i))
				if err := fc.Export(context.Background(), &fakeSerializer{data: data}, cache.ExportHints{}); err != nil {
					errCh <- fmt.Errorf("worker %d export %d: %w", worker, i, err)
					return
				}
				var fs fakeSerializer
				if err := fc.Replace(context.Background(), &fs, cache.ReplaceHints{}); err != nil {
					errCh <- fmt.Errorf("worker %d replace %d: %w", worker, i, err)
					return
				}
				// The actual corruption check: whatever is currently on
				// disk must always be valid, complete JSON. A torn/partial
				// write from an unsynchronized concurrent Export would
				// fail to parse here.
				if len(fs.data) > 0 {
					var probe map[string]any
					if err := json.Unmarshal(fs.data, &probe); err != nil {
						errCh <- fmt.Errorf("worker %d iter %d: corrupted cache content: %v (%q)", worker, i, err, fs.data)
						return
					}
				}
			}
		}(w)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}

	finalData, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(finalData) > 0 {
		var probe map[string]any
		if err := json.Unmarshal(finalData, &probe); err != nil {
			t.Fatalf("final cache file is corrupted: %v", err)
		}
	}
}
