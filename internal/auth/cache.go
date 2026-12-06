package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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

	// Refresh-token candidate state, rebuilt on every Replace. See
	// selectRefreshTokens for why MSAL Go is shown one RT per account.
	chosenRT        []string          // keys handed to MSAL by the last Replace
	heldRT          map[string]heldRT // keys kept back from MSAL by the last Replace
	rejectedRT      map[string]bool   // keys whose silent redemption failed in this Token call
	loadedRTSecrets map[string]bool   // every RT secret present in the file at the last Replace

	logger *slog.Logger
}

// heldRT is a refresh token entry kept out of MSAL's view, written back
// verbatim on Export.
type heldRT struct {
	raw  json.RawMessage
	home string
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
	c.chosenRT, c.heldRT, c.loadedRTSecrets = nil, nil, nil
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

	return u.Unmarshal(c.selectRefreshTokens(data))
}

// rtFields are the refresh token fields candidate selection looks at.
type rtFields struct {
	HomeAccountID string `json:"home_account_id"`
	ClientID      string `json:"client_id"`
	Secret        string `json:"secret"`
	LastMod       string `json:"last_modification_time"`
}

// selectRefreshTokens returns data with at most one refresh token per
// (home_account_id, client_id): the newest by last_modification_time
// (missing = 0, ties by key) that is not in rejectedRT. The rest are kept
// in heldRT and restored by Export. Caller holds c.mu.
//
// Why: Python msal and MSAL Go key the same RT differently (Python puts the
// scope target in the key), so a cache shared by both ends up holding two
// RTs for one account. MSAL Go returns the first match while ranging over
// a Go map — a random pick — and never tries another, so once one of them
// is revoked (e.g. AADSTS700082, 90 days inactive) about half of all silent
// calls fail. Python msal instead tries every matching RT newest-first
// (msal/application.py _acquire_token_silent_by_finding_specific_refresh_token);
// showing MSAL Go a single, deliberately ordered candidate and letting
// DeviceCodeProvider.Token fall through to the next one gives Go the same
// behavior.
func (c *FileCache) selectRefreshTokens(data []byte) []byte {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return data // not ours to judge; let MSAL report it
	}
	var rts map[string]json.RawMessage
	if err := json.Unmarshal(doc["RefreshToken"], &rts); err != nil || len(rts) == 0 {
		return data
	}

	fields := make(map[string]rtFields, len(rts))
	groups := map[string][]string{}
	c.loadedRTSecrets = make(map[string]bool, len(rts))
	for k, raw := range rts {
		var f rtFields
		_ = json.Unmarshal(raw, &f) // an unparsable entry just sorts last
		fields[k] = f
		if f.Secret != "" {
			c.loadedRTSecrets[f.Secret] = true
		}
		g := f.HomeAccountID + "\x00" + f.ClientID
		groups[g] = append(groups[g], k)
	}

	held := map[string]heldRT{}
	for _, keys := range groups {
		sort.Slice(keys, func(i, j int) bool {
			ti, tj := lastModOf(fields[keys[i]]), lastModOf(fields[keys[j]])
			if ti != tj {
				return ti > tj
			}
			return keys[i] < keys[j]
		})
		pick := ""
		for _, k := range keys {
			if !c.rejectedRT[k] {
				pick = k
				break
			}
		}
		if pick != "" {
			c.chosenRT = append(c.chosenRT, pick)
		}
		for _, k := range keys {
			if k != pick {
				held[k] = heldRT{raw: rts[k], home: fields[k].HomeAccountID}
				delete(rts, k)
			}
		}
	}
	if len(held) == 0 {
		return data
	}
	c.heldRT = held

	out, err := marshalWithRTs(doc, rts)
	if err != nil {
		c.chosenRT, c.heldRT = nil, nil
		return data
	}
	return out
}

func lastModOf(f rtFields) int64 {
	n, _ := strconv.ParseInt(f.LastMod, 10, 64)
	return n
}

func marshalWithRTs(doc map[string]json.RawMessage, rts map[string]json.RawMessage) ([]byte, error) {
	b, err := json.Marshal(rts)
	if err != nil {
		return nil, err
	}
	doc["RefreshToken"] = b
	return json.Marshal(doc)
}

// reconcileRefreshTokens prepares MSAL's export for disk. Caller holds c.mu.
//   - RTs issued in this process (secret not in the file at the last Replace)
//     get last_modification_time = now, as Python msal writes it, so both
//     sides rank them newest; MSAL Go never sets the field.
//   - RTs held back by the last Replace are restored unless MSAL wrote that
//     key itself or the account is gone (RemoveAccount / logout). Python msal
//     never deletes an RT that failed, and neither do we.
func (c *FileCache) reconcileRefreshTokens(data []byte, now time.Time) []byte {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return data
	}
	var rts map[string]json.RawMessage
	if raw, ok := doc["RefreshToken"]; ok {
		if err := json.Unmarshal(raw, &rts); err != nil {
			return data
		}
	}
	if rts == nil {
		rts = map[string]json.RawMessage{}
	}

	changed := false
	stamp, _ := json.Marshal(strconv.FormatInt(now.Unix(), 10))
	for k, raw := range rts {
		var entry map[string]json.RawMessage
		if err := json.Unmarshal(raw, &entry); err != nil {
			continue
		}
		if _, ok := entry["last_modification_time"]; ok {
			continue
		}
		var secret string
		_ = json.Unmarshal(entry["secret"], &secret)
		if secret == "" || c.loadedRTSecrets[secret] {
			continue
		}
		entry["last_modification_time"] = stamp
		b, err := json.Marshal(entry)
		if err != nil {
			continue
		}
		rts[k] = b
		changed = true
	}

	if len(c.heldRT) > 0 {
		var accounts map[string]struct {
			HomeAccountID string `json:"home_account_id"`
		}
		_ = json.Unmarshal(doc["Account"], &accounts)
		live := map[string]bool{}
		for _, a := range accounts {
			live[a.HomeAccountID] = true
		}
		for k, h := range c.heldRT {
			if _, ok := rts[k]; ok || !live[h.home] {
				continue
			}
			rts[k] = h.raw
			changed = true
		}
	}

	if !changed {
		return data
	}
	out, err := marshalWithRTs(doc, rts)
	if err != nil {
		return data
	}
	return out
}

// ResetRefreshTokenRejections forgets which refresh tokens failed. Called at
// the start of each DeviceCodeProvider.Token so a transient failure never
// sidelines an RT for the life of a long-running process (serve).
func (c *FileCache) ResetRefreshTokenRejections() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rejectedRT = nil
}

// RejectChosenRefreshTokens marks the refresh tokens the last Replace
// handed to MSAL as failed, so the next Replace offers the next candidate.
// It reports whether any candidate is left to try.
func (c *FileCache) RejectChosenRefreshTokens() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.chosenRT) == 0 {
		return false
	}
	if c.rejectedRT == nil {
		c.rejectedRT = map[string]bool{}
	}
	for _, k := range c.chosenRT {
		c.rejectedRT[k] = true
	}
	for k := range c.heldRT {
		if !c.rejectedRT[k] {
			return true
		}
	}
	return false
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

	c.mu.Lock()
	defer c.mu.Unlock()

	data = c.reconcileRefreshTokens(data, time.Now())
	sum := sha256.Sum256(data)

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
