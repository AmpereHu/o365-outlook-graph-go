package services

import (
	"testing"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

func TestNormalizeSubject(t *testing.T) {
	cases := map[string]string{
		"RE: 報價單":                 "報價單",
		"re:FW: Fwd: 報價單":         "報價單",
		"回覆: 轉寄：報價單":              "報價單",
		"回复：转发: 答复: 答覆:x":         "x",
		"  RE :  Weekly   sync  ": "Weekly sync",
		"Release: notes":          "Release: notes",
		"RE:":                     "",
		"":                        "",
	}
	for in, want := range cases {
		if got := NormalizeSubject(in); got != want {
			t.Errorf("NormalizeSubject(%q) = %q, want %q", in, got, want)
		}
	}
}

func record(t *testing.T, id, subject string, from *models.EmailAddress, to, cc []models.EmailAddress, at string) models.MessageRecord {
	t.Helper()
	rec := models.MessageRecord{ID: id, From: from, To: to, Cc: cc, Folder: "Inbox"}
	if subject != "" {
		rec.Subject = &subject
	}
	if at != "" {
		rec.ReceivedDateTime = gtime(t, at)
	}
	if rec.To == nil {
		rec.To = []models.EmailAddress{}
	}
	if rec.Cc == nil {
		rec.Cc = []models.EmailAddress{}
	}
	return rec
}

func ptrAddr(name, address string) *models.EmailAddress {
	a := addr(name, address)
	return &a
}

func TestContactsAggregator(t *testing.T) {
	agg := NewContactsAggregator()
	// m1: Alice -> Bob (Bob listed twice in To), cc Carol
	agg.Add(record(t, "m1", "x", ptrAddr("Alice", "ALICE@acme.com"),
		[]models.EmailAddress{addr("Bob", "bob@example.com"), addr("Bobby", "BOB@example.com")},
		[]models.EmailAddress{addr("Carol", "carol@example.com")}, "2026-01-02T00:00:00Z"))
	// m2: Bob -> Alice ("A. Smith" display name)
	agg.Add(record(t, "m2", "y", ptrAddr("Bob", "bob@example.com"),
		[]models.EmailAddress{addr("A. Smith", "alice@acme.com")}, nil, "2026-01-05T00:00:00Z"))
	// m3: draft without sender, To Alice with the newer name again
	agg.Add(record(t, "m3", "z", nil,
		[]models.EmailAddress{addr("A. Smith", "alice@acme.com"), addr("", "")}, nil, "2026-01-01T00:00:00Z"))

	if agg.Messages() != 3 {
		t.Errorf("Messages() = %d, want 3", agg.Messages())
	}
	rows := agg.Rows()
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3: %+v", len(rows), rows)
	}

	alice := rows[0]
	if alice.Address != "alice@acme.com" || alice.Name != "A. Smith" ||
		alice.FromCount != 1 || alice.ToCount != 2 || alice.CcCount != 0 || alice.Total != 3 {
		t.Errorf("alice row = %+v", alice)
	}
	if !alice.FirstSeen.Time.Equal(gtime(t, "2026-01-01T00:00:00Z").Time) || !alice.LastSeen.Time.Equal(gtime(t, "2026-01-05T00:00:00Z").Time) {
		t.Errorf("alice seen range = %v..%v", alice.FirstSeen, alice.LastSeen)
	}

	bob := rows[1]
	// Bob appears twice in m1's To but counts once (the "Bobby" duplicate is
	// skipped entirely), so "Bob" is the only display name seen.
	if bob.Address != "bob@example.com" || bob.Name != "Bob" || bob.FromCount != 1 || bob.ToCount != 1 || bob.Total != 2 {
		t.Errorf("bob row = %+v", bob)
	}

	carol := rows[2]
	if carol.Address != "carol@example.com" || carol.CcCount != 1 || carol.Total != 1 {
		t.Errorf("carol row = %+v", carol)
	}
}

func TestContactsAggregator_TieSortsByAddress(t *testing.T) {
	agg := NewContactsAggregator()
	agg.Add(record(t, "m1", "x", ptrAddr("Zed", "zed@example.com"), []models.EmailAddress{addr("Amy", "amy@example.com")}, nil, ""))
	rows := agg.Rows()
	if rows[0].Address != "amy@example.com" || rows[1].Address != "zed@example.com" {
		t.Errorf("tie order = %s, %s", rows[0].Address, rows[1].Address)
	}
	if rows[0].FirstSeen != nil || rows[0].LastSeen != nil {
		t.Error("missing timestamps should leave first/last seen nil")
	}
}

func TestContactsAggregator_EmptyIsNonNil(t *testing.T) {
	if rows := NewContactsAggregator().Rows(); rows == nil || len(rows) != 0 {
		t.Errorf("Rows() = %#v, want empty non-nil", rows)
	}
}

func TestSubjectsAggregator(t *testing.T) {
	agg := NewSubjectsAggregator()
	agg.Add(record(t, "m1", "Quarterly report", nil, nil, nil, "2026-01-01T00:00:00Z"))
	agg.Add(record(t, "m2", "RE: quarterly REPORT", nil, nil, nil, "2026-01-03T00:00:00Z"))
	agg.Add(record(t, "m3", "FW: Quarterly Report", nil, nil, nil, "2026-01-02T00:00:00Z"))
	agg.Add(record(t, "m4", "", nil, nil, nil, "2026-01-04T00:00:00Z"))
	agg.Add(record(t, "m5", "RE:", nil, nil, nil, ""))
	agg.Add(record(t, "m6", "Alpha", nil, nil, nil, ""))

	if agg.Messages() != 6 {
		t.Errorf("Messages() = %d, want 6", agg.Messages())
	}
	rows := agg.Rows()
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3: %+v", len(rows), rows)
	}
	// Display text comes from the most recent message in the group (m2).
	if rows[0].Subject != "quarterly REPORT" || rows[0].Count != 3 {
		t.Errorf("rows[0] = %+v", rows[0])
	}
	if !rows[0].FirstSeen.Time.Equal(gtime(t, "2026-01-01T00:00:00Z").Time) || !rows[0].LastSeen.Time.Equal(gtime(t, "2026-01-03T00:00:00Z").Time) {
		t.Errorf("rows[0] seen range = %v..%v", rows[0].FirstSeen, rows[0].LastSeen)
	}
	// Empty and prefix-only subjects collapse into NoSubject (count 2).
	if rows[1].Subject != NoSubject || rows[1].Count != 2 {
		t.Errorf("rows[1] = %+v", rows[1])
	}
	if rows[2].Subject != "Alpha" || rows[2].Count != 1 {
		t.Errorf("rows[2] = %+v", rows[2])
	}
}
