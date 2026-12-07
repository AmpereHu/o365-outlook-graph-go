package services

import (
	"errors"
	"testing"
	"time"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

func addr(name, address string) models.EmailAddress {
	return models.EmailAddress{Name: &name, Address: &address}
}

func gtime(t *testing.T, s string) *models.GraphTime {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	g := models.NewGraphTime(parsed)
	return &g
}

func sampleRecord(t *testing.T) models.MessageRecord {
	subject := "RE: Quarterly Report"
	from := addr("Alice", "ALICE@acme.com")
	return models.MessageRecord{
		ID:               "m1",
		Subject:          &subject,
		From:             &from,
		To:               []models.EmailAddress{addr("Bob", "bob@example.com")},
		Cc:               []models.EmailAddress{addr("Carol", "carol@example.org")},
		ReceivedDateTime: gtime(t, "2026-03-10T08:00:00Z"),
		Folder:           "Inbox",
	}
}

func TestRecordFilter_Match(t *testing.T) {
	rec := sampleRecord(t)
	after, _ := ParseDateBound("2026-03-10")
	before, _ := ParseDateBound("2026-03-10")
	cases := []struct {
		name string
		f    RecordFilter
		want bool
	}{
		{"empty filter matches", RecordFilter{}, true},
		{"from case-insensitive", RecordFilter{From: "alice@acme.com"}, true},
		{"from mismatch", RecordFilter{From: "bob@example.com"}, false},
		{"to matches To", RecordFilter{To: "BOB@example.com"}, true},
		{"to matches Cc", RecordFilter{To: "carol@example.org"}, true},
		{"to mismatch", RecordFilter{To: "alice@acme.com"}, false},
		{"subject contains case-insensitive", RecordFilter{SubjectContains: "quarterly"}, true},
		{"subject mismatch", RecordFilter{SubjectContains: "invoice"}, false},
		{"domain on from", RecordFilter{Domain: "acme.com"}, true},
		{"domain on cc with @", RecordFilter{Domain: "@example.org"}, true},
		{"domain suffix only on @ boundary", RecordFilter{Domain: "me.com"}, false},
		{"after inclusive", RecordFilter{After: after}, true},
		{"before exclusive", RecordFilter{Before: before}, false},
	}
	for _, c := range cases {
		if got := c.f.Match(rec); got != c.want {
			t.Errorf("%s: Match = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRecordFilter_DateBoundExcludesMissingTimestamp(t *testing.T) {
	rec := sampleRecord(t)
	rec.ReceivedDateTime = nil
	after, _ := ParseDateBound("2026-01-01")
	if (RecordFilter{After: after}).Match(rec) {
		t.Error("record without timestamp should not match a date bound")
	}
}

func TestParseDateBound(t *testing.T) {
	got, err := ParseDateBound("2026-03-10")
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	_, err = ParseDateBound("2026/03/10")
	var usage *apperr.UsageError
	if !errors.As(err, &usage) {
		t.Errorf("bad format should be UsageError, got %v", err)
	}
}
