package services

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// unsafeChars mirrors attachments.py's _UNSAFE_CHARS.
var unsafeChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)

// reservedNames mirrors attachments.py's _RESERVED_NAMES (Windows
// reserved device names, checked case-insensitively).
var reservedNames = buildReservedNames()

func buildReservedNames() map[string]bool {
	m := map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}
	for i := 1; i <= 9; i++ {
		n := strconv.Itoa(i)
		m["COM"+n] = true
		m["LPT"+n] = true
	}
	return m
}

// ListAttachments lists a message's attachment metadata, mirroring
// attachments.py's list_attachments.
func ListAttachments(ctx context.Context, client *graphx.Client, messageID string) ([]models.AttachmentMeta, error) {
	url := graphx.AttachmentsURL(client.ResourceBase(), messageID)
	obj, err := client.GetJSON(ctx, url, nil, nil)
	if err != nil {
		return nil, err
	}
	items, _ := obj["value"].([]any)
	out := make([]models.AttachmentMeta, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, models.AttachmentMetaFromGraph(m))
		}
	}
	return out, nil
}

// DownloadAttachment streams a single attachment's bytes to destDir,
// mirroring attachments.py's download_attachment. Returns the actual path
// written (which may differ from the sanitized name if it collided with
// an existing file — see uniquePath).
func DownloadAttachment(ctx context.Context, client *graphx.Client, messageID string, attachment models.AttachmentMeta, destDir string) (string, error) {
	url := graphx.AttachmentValueURL(client.ResourceBase(), messageID, attachment.ID)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	name := attachment.ID
	if attachment.Name != nil && *attachment.Name != "" {
		name = *attachment.Name
	}
	target := uniquePath(filepath.Join(destDir, SafeFilename(name)))

	body, err := client.GetBytes(ctx, url, nil)
	if err != nil {
		return "", err
	}
	defer body.Close() //nolint:errcheck

	f, err := os.Create(target)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck
	if _, err := io.Copy(f, body); err != nil {
		return "", err
	}
	return target, nil
}

// ReadAttachmentBytes reads an attachment fully into memory, mirroring
// attachments.py's read_attachment_bytes (used when the caller needs the
// content in memory, e.g. to add it to a ZIP).
func ReadAttachmentBytes(ctx context.Context, client *graphx.Client, messageID string, attachment models.AttachmentMeta) ([]byte, error) {
	url := graphx.AttachmentValueURL(client.ResourceBase(), messageID, attachment.ID)
	body, err := client.GetBytes(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	defer body.Close() //nolint:errcheck
	return io.ReadAll(body)
}

// DownloadAll downloads every downloadable attachment on a message,
// mirroring attachments.py's download_all. Reference attachments have no
// bytes and are always skipped; inline attachments are skipped unless
// includeInline is true.
func DownloadAll(ctx context.Context, client *graphx.Client, messageID, destDir string, includeInline bool) ([]string, error) {
	metas, err := ListAttachments(ctx, client, messageID)
	if err != nil {
		return nil, err
	}
	saved := make([]string, 0, len(metas))
	for _, meta := range metas {
		if meta.IsInline && !includeInline {
			continue
		}
		if meta.Kind == models.AttachmentKindReference {
			continue
		}
		path, err := DownloadAttachment(ctx, client, messageID, meta, destDir)
		if err != nil {
			return nil, err
		}
		saved = append(saved, path)
	}
	return saved, nil
}

// SafeFilename sanitizes an attachment name for safe use as a filesystem
// path component, mirroring attachments.py's _safe_filename (exported
// there as safe_filename): strips any directory components, replaces
// filesystem-unsafe/control characters with "_", strips leading/trailing
// dots and spaces, and guards against Windows reserved device names (CON,
// NUL, COM1, ... — even with an extension, e.g. "CON.txt" — by prefixing
// an underscore).
//
// filepath.Base is used rather than a hand-rolled split so the directory-
// component stripping is OS-aware exactly like Python's pathlib.Path(name)
// .name is (POSIX: only "/" is a separator; Windows: both "/" and "\\"
// are) — each cross-compiled binary then matches the Python behavior of
// the OS it actually runs on.
func SafeFilename(name string) string {
	base := filepath.Base(name)
	base = unsafeChars.ReplaceAllString(base, "_")
	base = strings.Trim(base, ". ")
	if base == "" || base == "." || base == string(filepath.Separator) {
		base = "attachment"
	}
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if reservedNames[strings.ToUpper(stem)] {
		base = "_" + base
	}
	return base
}

// uniquePath mirrors attachments.py's _unique_path: if path already
// exists, append "(1)", "(2)", ... before the extension until a free name
// is found.
func uniquePath(path string) string {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for counter := 1; ; counter++ {
		candidate := stem + "(" + strconv.Itoa(counter) + ")" + ext
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}
