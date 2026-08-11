package services

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// syntheticMessageID is a fabricated Exchange-style message ID used across
// these tests. It deliberately mimics the real thing's structure — the
// "AAMkAD" prefix, >60 chars so truncation kicks in, and a GUID embedded in
// the base64 payload — but decodes to only the documented placeholder GUID
// 11111111-2222-3333-4444-555555555555.
//
// Never paste a real message ID here: Exchange embeds the mailbox's store
// GUID in the base64 payload, so a real one leaks mailbox identity even
// though a plaintext GUID scan over the source finds nothing.
const syntheticMessageID = "AAMkADUxMTExMTExMS0yMjIyLTMzMzMtNDQ0NC01NTU1NTU1NTU1NTUARkBBQkNERUZHSElKS0xNTk9QUVJTVFVWV1hZWltcXV5fYGFiY2RlZmdoaWprbG1ub3BxcnN0dXZ3eHl6ew=="

// TestSafeSegment_CrossCheckWithPython pins Go's output to the literal
// value produced by running the reference Python implementation's
// safe_segment() against syntheticMessageID — not just internal
// self-consistency with a reimplementation of the same formula.
func TestSafeSegment_CrossCheckWithPython(t *testing.T) {
	got := SafeSegment(syntheticMessageID)
	want := "AAMkADUxMTExMTExMS0yMjIyLTMzMzMtNDQ0NC01NTU1NTU1NTU_dd7ab515"
	if got != want {
		t.Errorf("got %q, want %q (from the reference Python safe_segment())", got, want)
	}
}

func TestSafeSegment_ShortValuePassesThrough(t *testing.T) {
	if got := SafeSegment("AAA"); got != "AAA" {
		t.Errorf("got %q, want AAA", got)
	}
}

func TestSafeSegment_UnsafeCharsCollapsedAndTrimmed(t *testing.T) {
	if got := SafeSegment("=abc/def+ghi="); got != "abc_def_ghi" {
		t.Errorf("got %q, want abc_def_ghi", got)
	}
}

func TestSafeSegment_EmptyFallsBackToMessage(t *testing.T) {
	if got := SafeSegment("==="); got != "message" {
		t.Errorf("got %q, want message", got)
	}
}

// TestSafeSegment_LongValueTruncatesWithHashSuffix mirrors fetch.py's
// safe_segment truncation: values over 60 chars are cut to 51 chars plus
// "_" plus the first 8 hex chars of sha256(original value) — verified
// against the exact formula in fetch.py, not just "some hash appended".
func TestSafeSegment_LongValueTruncatesWithHashSuffix(t *testing.T) {
	longID := syntheticMessageID

	got := SafeSegment(longID)

	if len(got) > maxSegmentLen {
		t.Fatalf("SafeSegment result too long: %d chars: %q", len(got), got)
	}
	if !strings.Contains(got, "_") {
		t.Fatalf("expected a hash-separator underscore in %q", got)
	}

	// Recompute what fetch.py's algorithm would produce and compare
	// exactly: cleaned = _UNSAFE.sub("_", value).strip("_"); if too long,
	// cleaned[:51] + "_" + sha256(value).hexdigest()[:8].
	cleanedFull := unsafeSegment.ReplaceAllString(longID, "_")
	cleanedFull = strings.Trim(cleanedFull, "_")
	sum := sha256.Sum256([]byte(longID))
	wantDigest := hex.EncodeToString(sum[:])[:8]
	want := cleanedFull[:maxSegmentLen-9] + "_" + wantDigest

	if got != want {
		t.Errorf("SafeSegment(longID) = %q, want %q", got, want)
	}

	// Two different long IDs sharing the same 51-char prefix must not
	// collide after truncation — that's the entire point of the hash
	// suffix.
	longID2 := longID[:len(longID)-2] + "XY"
	got2 := SafeSegment(longID2)
	if got == got2 {
		t.Error("two distinct long IDs collided after truncation")
	}
}
