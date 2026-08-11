package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// unsafeSegment mirrors fetch.py's _UNSAFE.
var unsafeSegment = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// maxSegmentLen mirrors fetch.py's _MAX_SEGMENT_LEN: Graph message IDs can
// run 150+ chars; Windows without long-path support hits MAX_PATH (260)
// on the full path, so per-message directory names are truncated (with a
// content hash suffix to keep them collision-free) rather than used raw.
const maxSegmentLen = 60

// FetchResult is one message's attachment download outcome, mirroring
// fetch.py's FetchResult dataclass.
type FetchResult struct {
	MessageID string
	Subject   *string
	Saved     []string
}

type FetchTarget struct {
	Summary    models.EmailSummary
	Attachment models.AttachmentMeta
}

// IterFetchTargets mirrors fetch.py's iter_fetch_targets: search, then for
// each message list attachments and filter (skip inline unless
// includeInline, skip reference attachments which have no bytes, and when
// nameContains is set keep only attachments whose name contains it,
// case-insensitively).
func IterFetchTargets(ctx context.Context, client *graphx.Client, rule models.SearchRule, strictFolder, recursive bool, nameContains string, includeInline bool) ([]FetchTarget, error) {
	needle := strings.ToLower(nameContains)

	summaries, err := SearchEmails(ctx, rule, client, strictFolder, recursive)
	if err != nil {
		return nil, err
	}

	var targets []FetchTarget
	for _, summary := range summaries {
		metas, err := ListAttachments(ctx, client, summary.ID)
		if err != nil {
			return nil, err
		}
		for _, meta := range metas {
			if meta.IsInline && !includeInline {
				continue
			}
			if meta.Kind == models.AttachmentKindReference {
				continue
			}
			if needle != "" {
				name := ""
				if meta.Name != nil {
					name = *meta.Name
				}
				if !strings.Contains(strings.ToLower(name), needle) {
					continue
				}
			}
			targets = append(targets, FetchTarget{Summary: summary, Attachment: meta})
		}
	}
	return targets, nil
}

// FetchToDir searches for messages matching rule and downloads their
// matching attachments into destDir, mirroring fetch.py's fetch_to_dir.
// Each message gets its own subdirectory (named via SafeSegment) unless
// flat is true, in which case every attachment lands directly in destDir.
func FetchToDir(ctx context.Context, client *graphx.Client, rule models.SearchRule, destDir string, strictFolder, recursive bool, nameContains string, includeInline, flat bool) ([]FetchResult, error) {
	targets, err := IterFetchTargets(ctx, client, rule, strictFolder, recursive, nameContains, includeInline)
	if err != nil {
		return nil, err
	}

	// by_message is a Python dict, which preserves insertion order — order
	// tracks that ordering explicitly since Go maps make no such guarantee.
	order := make([]string, 0)
	byMessage := make(map[string]*FetchResult)

	for _, t := range targets {
		targetDir := destDir
		if !flat {
			targetDir = filepath.Join(destDir, SafeSegment(t.Summary.ID))
		}
		path, err := DownloadAttachment(ctx, client, t.Summary.ID, t.Attachment, targetDir)
		if err != nil {
			return nil, err
		}
		result, ok := byMessage[t.Summary.ID]
		if !ok {
			result = &FetchResult{MessageID: t.Summary.ID, Subject: t.Summary.Subject, Saved: make([]string, 0)}
			byMessage[t.Summary.ID] = result
			order = append(order, t.Summary.ID)
		}
		result.Saved = append(result.Saved, path)
	}

	out := make([]FetchResult, 0, len(order))
	for _, id := range order {
		out = append(out, *byMessage[id])
	}
	return out, nil
}

// SafeSegment converts a message ID into a string safe to use as a
// directory name (or ZIP entry path segment), mirroring fetch.py's
// safe_segment. value is always ASCII in practice (Graph message IDs are
// base64url-ish), so len() here needs no rune-vs-byte distinction the way
// folder display names might.
func SafeSegment(value string) string {
	cleaned := unsafeSegment.ReplaceAllString(value, "_")
	cleaned = strings.Trim(cleaned, "_")
	if cleaned == "" {
		cleaned = "message"
	}
	if len(cleaned) > maxSegmentLen {
		sum := sha256.Sum256([]byte(value))
		digest := hex.EncodeToString(sum[:])[:8]
		cleaned = cleaned[:maxSegmentLen-9] + "_" + digest
	}
	return cleaned
}
