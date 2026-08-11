package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/AzureAD/microsoft-authentication-library-for-go/apps/cache"
	"github.com/gofrs/flock"
)

const (
	cacheFileName = "token_cache.bin"
	lockFileName  = "token_cache.lock"
)

// DefaultCachePath returns ~/.o365mail/token_cache.bin, mirroring
// auth/cache.py's DEFAULT_CACHE_PATH.
func DefaultCachePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".o365mail", cacheFileName), nil
}

// FileCache implements MSAL Go's cache.ExportReplace against a single file,
// shared with the Python o365mail CLI's msal.SerializableTokenCache. See
// CLAUDE.md "已驗證的關鍵事實" for the compatibility findings this
// implementation relies on (Phase 0 spike, 2026-08-11): MSAL Go and Python
// msal can read/write the same file; MSAL Go's Export drops the
// Python-only cosmetic fields Account.account_source and
// RefreshToken.last_modification_time on entries it rewrites, which is
// harmless (Python's acquire_token_silent works fine without them).
type FileCache struct {
	path     string
	lockPath string

	mu       sync.Mutex
	lastHash [32]byte
	lastMod  time.Time
	lastSize int64

	logger *slog.Logger
}

// NewFileCache builds a FileCache rooted at path (use DefaultCachePath()
// for the normal, Python-shared location).
func NewFileCache(path string) *FileCache {
	return &FileCache{
		path:     path,
		lockPath: path + ".lock",
		logger:   slog.Default(),
	}
}

// Replace implements cache.ExportReplace. Mirrors TokenCacheStore.__init__'s
// deserialize-if-exists behavior.
func (c *FileCache) Replace(_ context.Context, u cache.Unmarshaler, _ cache.ReplaceHints) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Check existence before ever touching the lock file: on a fresh
	// install ~/.o365mail/ doesn't exist yet, and creating the lock file
	// would otherwise fail with ENOENT (no parent directory) even though
	// "no cache yet" is a perfectly normal, non-error state here — mirrors
	// Python's TokenCacheStore.__init__, which only calls path.exists().
	if _, err := os.Stat(c.path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	fl := flock.New(c.lockPath)
	if err := fl.Lock(); err != nil {
		return fmt.Errorf("lock token cache: %w", err)
	}
	defer fl.Unlock() //nolint:errcheck

	info, err := os.Stat(c.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	data, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}

	c.lastHash = sha256.Sum256(data)
	c.lastMod = info.ModTime()
	c.lastSize = info.Size()

	return u.Unmarshal(data)
}

// Export implements cache.ExportReplace. Mirrors TokenCacheStore.save():
// skip if content unchanged (has_state_changed equivalent), atomic write
// via temp file + rename, 0600 permissions (POSIX only), rename-with-retry
// for Windows AV lock contention. Additionally guards against clobbering a
// newer write from another process (e.g. the Python launchd service) by
// checking the file's mtime/size haven't moved since our last Replace.
func (c *FileCache) Export(_ context.Context, m cache.Marshaler, _ cache.ExportHints) error {
	data, err := m.Marshal()
	if err != nil {
		return err
	}

	sum := sha256.Sum256(data)

	c.mu.Lock()
	defer c.mu.Unlock()

	if sum == c.lastHash {
		return nil // no state change, matches msal's has_state_changed
	}

	if info, err := os.Stat(c.path); err == nil {
		if !c.lastMod.IsZero() && (!info.ModTime().Equal(c.lastMod) || info.Size() != c.lastSize) {
			c.logger.Warn("token cache changed on disk since last read; skipping write to avoid clobbering a newer refresh token",
				"path", c.path)
			return nil
		}
	}

	fl := flock.New(c.lockPath)
	if err := fl.Lock(); err != nil {
		return fmt.Errorf("lock token cache: %w", err)
	}
	defer fl.Unlock() //nolint:errcheck

	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	tmp := c.path + ".tmp"
	_ = os.Remove(tmp) // best-effort: clear any stale leftover from a crashed prior write
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create temp cache file: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close() //nolint:errcheck
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close() //nolint:errcheck
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}

	if err := renameWithRetry(tmp, c.path); err != nil {
		os.Remove(tmp)
		return err
	}

	c.lastHash = sum
	if info, err := os.Stat(c.path); err == nil {
		c.lastMod = info.ModTime()
		c.lastSize = info.Size()
	}
	return nil
}

// renameWithRetry mirrors TokenCacheStore._replace_with_retry: on Windows,
// os.Rename can transiently fail with ERROR_ACCESS_DENIED while an AV
// scanner or another process holds the destination open.
func renameWithRetry(src, dst string) error {
	delays := []time.Duration{50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond}
	var lastErr error
	for i, delay := range delays {
		if err := os.Rename(src, dst); err != nil {
			lastErr = err
			if i == len(delays)-1 {
				return lastErr
			}
			time.Sleep(delay)
			continue
		}
		return nil
	}
	return lastErr
}

// Clear deletes the cache file, mirroring TokenCacheStore.clear() (used by
// `o365mail logout`).
func (c *FileCache) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	err := os.Remove(c.path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	c.lastHash = [32]byte{}
	c.lastMod = time.Time{}
	c.lastSize = 0
	return nil
}

// Backup copies the current cache file to path+".bak", best-effort. Used
// before the first Export of a session as a safety net (see plan §9.2
// layer 4) — never required for correctness, only for manual recovery.
func (c *FileCache) Backup() error {
	data, err := os.ReadFile(c.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return os.WriteFile(c.path+".bak", data, 0o600)
}

// EvictAccessTokens strips the "AccessToken" section from the cache file on
// disk, forcing the next AcquireTokenSilent to fall back to the refresh
// token. Used to emulate Python msal's acquire_token_silent(force_refresh=True),
// which MSAL Go's AcquireSilentOption set has no equivalent for (see
// CLAUDE.md query item #1). Safe to call even if the file doesn't exist.
func (c *FileCache) EvictAccessTokens() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	data, err := os.ReadFile(c.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("parse token cache for eviction: %w", err)
	}
	if _, ok := m["AccessToken"]; !ok {
		return nil // nothing to evict
	}
	delete(m, "AccessToken")
	out, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	if err := renameWithRetry(tmp, c.path); err != nil {
		os.Remove(tmp)
		return err
	}
	c.lastHash = sha256.Sum256(out)
	return nil
}
