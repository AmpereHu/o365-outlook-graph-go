package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

const scanTestBase = "https://graph.microsoft.com/v1.0"

type scanStubProvider struct{}

func (scanStubProvider) Token(context.Context, bool) (string, error) { return "test-token", nil }
func (scanStubProvider) ResourceBase() string                        { return "/me" }

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func folderObj(id, name, parent string, children, total int) map[string]any {
	return map[string]any{
		"id": id, "displayName": name, "parentFolderId": parent,
		"childFolderCount": children, "totalItemCount": total, "unreadItemCount": 0,
	}
}

func msgObj(id, fromAddr string, to ...string) map[string]any {
	recips := make([]any, 0, len(to))
	for _, a := range to {
		recips = append(recips, map[string]any{"emailAddress": map[string]any{"name": "", "address": a}})
	}
	return map[string]any{
		"id": id, "conversationId": "c-" + id, "subject": "subject " + id,
		"from":             map[string]any{"emailAddress": map[string]any{"name": "", "address": fromAddr}},
		"toRecipients":     recips,
		"ccRecipients":     []any{},
		"receivedDateTime": "2026-01-02T03:04:05Z",
	}
}

func page(t *testing.T, next string, items ...map[string]any) []byte {
	t.Helper()
	body := map[string]any{"value": items}
	if next != "" {
		body["@odata.nextLink"] = next
	}
	return mustJSON(t, body)
}

// newScanFixture registers this mailbox:
//
//	Inbox (f-inbox, 2 msgs over two pages) └─ Acme (f-acme, 1)
//	Sent Items (f-sent, 1)
//	Junk Email (f-junk, 1)                  ← excluded by default
//	Deleted Items (f-deleted, 1) └─ Old (f-old, 1) ← excluded by default
//	Archive (f-empty, 0)                    ← skipped: empty
//
// Routes are matched in registration order by URL substring, so the more
// specific ones (nextLink pages, child lists) are registered first.
func newScanFixture(t *testing.T) (*graphx.StubTransport, *graphx.Client) {
	t.Helper()
	stub := graphx.NewStub()

	stub.On(http.MethodGet, "skiptoken=inbox2").Respond(200, page(t, "", msgObj("m2", "carol@example.com", "me@acme.com")), nil)
	stub.On(http.MethodGet, "/me/mailFolders/f-inbox/messages").Respond(200,
		page(t, scanTestBase+"/me/mailFolders/f-inbox/messages?$skiptoken=inbox2", msgObj("m1", "alice@acme.com", "me@acme.com")), nil)
	stub.On(http.MethodGet, "/me/mailFolders/f-acme/messages").Respond(200, page(t, "", msgObj("m3", "bob@example.org", "me@acme.com")), nil)
	stub.On(http.MethodGet, "/me/mailFolders/f-sent/messages").Respond(200, page(t, "", msgObj("m4", "me@acme.com", "dave@example.com")), nil)
	stub.On(http.MethodGet, "/me/mailFolders/f-junk/messages").Respond(200, page(t, "", msgObj("j1", "spam@example.org", "me@acme.com")), nil)
	stub.On(http.MethodGet, "/me/mailFolders/f-deleted/messages").Respond(200, page(t, "", msgObj("d1", "old@example.org", "me@acme.com")), nil)
	stub.On(http.MethodGet, "/me/mailFolders/f-old/messages").Respond(200, page(t, "", msgObj("d2", "old@example.org", "me@acme.com")), nil)

	stub.On(http.MethodGet, "/me/mailFolders/f-inbox/childFolders").Respond(200, page(t, "", folderObj("f-acme", "Acme", "f-inbox", 0, 1)), nil)
	stub.On(http.MethodGet, "/me/mailFolders/f-deleted/childFolders").Respond(200, page(t, "", folderObj("f-old", "Old", "f-deleted", 0, 1)), nil)

	stub.On(http.MethodGet, "/me/mailFolders/junkemail").Respond(200, mustJSON(t, map[string]any{"id": "f-junk"}), nil)
	stub.On(http.MethodGet, "/me/mailFolders/deleteditems").Respond(200, mustJSON(t, map[string]any{"id": "f-deleted"}), nil)
	stub.On(http.MethodGet, "/me/mailFolders/inbox").Respond(200, mustJSON(t, map[string]any{"id": "f-inbox"}), nil)

	stub.On(http.MethodGet, "/me/mailFolders?").Respond(200, page(t, "",
		folderObj("f-inbox", "Inbox", "f-root", 1, 2),
		folderObj("f-sent", "Sent Items", "f-root", 0, 1),
		folderObj("f-junk", "Junk Email", "f-root", 0, 1),
		folderObj("f-deleted", "Deleted Items", "f-root", 1, 1),
		folderObj("f-empty", "Archive", "f-root", 0, 0),
	), nil)

	client := graphx.NewClient(scanStubProvider{}, scanTestBase, stub.Client())
	client.SetRetryTimingForTest(func(time.Duration) {}, func() float64 { return 0 })
	return stub, client
}

func collect(t *testing.T, client *graphx.Client, rule models.SearchRule, opts ScanOptions) ([]models.MessageRecord, int) {
	t.Helper()
	var got []models.MessageRecord
	n, err := ScanMessages(context.Background(), client, rule, opts, func(r models.MessageRecord) error {
		got = append(got, r)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got, n
}

func idsAndFolders(recs []models.MessageRecord) string {
	parts := make([]string, 0, len(recs))
	for _, r := range recs {
		parts = append(parts, r.ID+"@"+r.Folder)
	}
	return strings.Join(parts, " ")
}

func TestScanMessages_DefaultExcludesJunkDeletedAndEmpty(t *testing.T) {
	stub, client := newScanFixture(t)
	recs, n := collect(t, client, models.NewSearchRule(), ScanOptions{Strict: true})

	if got, want := idsAndFolders(recs), "m1@Inbox m2@Inbox m3@Inbox/Acme m4@Sent Items"; got != want {
		t.Errorf("records = %q, want %q", got, want)
	}
	if n != 4 {
		t.Errorf("n = %d, want 4", n)
	}
	for _, req := range stub.Requests {
		u := req.URL.String()
		for _, banned := range []string{"f-junk/messages", "f-deleted/messages", "f-old/messages", "f-empty/messages"} {
			if strings.Contains(u, banned) {
				t.Errorf("unexpected request %s", u)
			}
		}
	}
}

func TestScanMessages_SendsScanSelectTopAndNoOrderby(t *testing.T) {
	stub, client := newScanFixture(t)
	sender := "alice@acme.com"
	collect(t, client, models.SearchRule{Sender: &sender}, ScanOptions{Strict: true})

	var first *http.Request
	for _, req := range stub.Requests {
		if strings.Contains(req.URL.Path, "/f-inbox/messages") && req.URL.Query().Get("$select") != "" {
			first = req
			break
		}
	}
	if first == nil {
		t.Fatal("no first-page request for f-inbox")
	}
	q := first.URL.Query()
	if q.Get("$select") != ScanSelectFields {
		t.Errorf("$select = %q", q.Get("$select"))
	}
	if q.Get("$top") != "1000" {
		t.Errorf("$top = %q", q.Get("$top"))
	}
	if q.Get("$filter") != "from/emailAddress/address eq 'alice@acme.com'" {
		t.Errorf("$filter = %q", q.Get("$filter"))
	}
	if q.Has("$orderby") {
		t.Errorf("$orderby should be absent, got %q", q.Get("$orderby"))
	}
}

func TestScanMessages_AllFoldersIncludesJunkAndDeletedSubtree(t *testing.T) {
	_, client := newScanFixture(t)
	recs, _ := collect(t, client, models.NewSearchRule(), ScanOptions{Strict: true, AllFolders: true})
	want := "m1@Inbox m2@Inbox m3@Inbox/Acme m4@Sent Items j1@Junk Email d1@Deleted Items d2@Deleted Items/Old"
	if got := idsAndFolders(recs); got != want {
		t.Errorf("records = %q, want %q", got, want)
	}
}

func TestScanMessages_FolderWellKnownRecursive(t *testing.T) {
	_, client := newScanFixture(t)
	folder := "inbox"
	recs, _ := collect(t, client, models.SearchRule{Folder: &folder}, ScanOptions{Strict: true, Recursive: true})
	if got, want := idsAndFolders(recs), "m1@Inbox m2@Inbox m3@Inbox/Acme"; got != want {
		t.Errorf("records = %q, want %q", got, want)
	}
	recs, _ = collect(t, client, models.SearchRule{Folder: &folder}, ScanOptions{Strict: true})
	if got, want := idsAndFolders(recs), "m1@Inbox m2@Inbox"; got != want {
		t.Errorf("non-recursive records = %q, want %q", got, want)
	}
}

func TestScanMessages_LimitStopsAcrossFolders(t *testing.T) {
	stub, client := newScanFixture(t)
	recs, n := collect(t, client, models.NewSearchRule(), ScanOptions{Strict: true, Limit: 3})
	if got, want := idsAndFolders(recs), "m1@Inbox m2@Inbox m3@Inbox/Acme"; got != want || n != 3 {
		t.Errorf("records = %q (n=%d), want %q", got, n, want)
	}
	for _, req := range stub.Requests {
		if strings.Contains(req.URL.String(), "f-sent/messages") {
			t.Error("f-sent should not be queried after the limit is reached")
		}
	}
}

func TestScanMessages_DomainFiltersClientSide(t *testing.T) {
	_, client := newScanFixture(t)
	recs, n := collect(t, client, models.NewSearchRule(), ScanOptions{Strict: true, Domain: "example.com"})
	if got, want := idsAndFolders(recs), "m2@Inbox m4@Sent Items"; got != want || n != 2 {
		t.Errorf("records = %q (n=%d), want %q", got, n, want)
	}
}

func TestScanMessages_RecipientFilteredClientSideInFilterMode(t *testing.T) {
	stub, client := newScanFixture(t)
	to := "DAVE@example.com"
	recs, n := collect(t, client, models.SearchRule{Recipient: &to}, ScanOptions{Strict: true})
	if got, want := idsAndFolders(recs), "m4@Sent Items"; got != want || n != 1 {
		t.Errorf("records = %q (n=%d), want %q", got, n, want)
	}
	for _, req := range stub.Requests {
		if req.URL.Query().Has("$search") {
			t.Errorf("scan must stay in filter-mode, got $search in %s", req.URL.String())
		}
	}
}

func TestScanMessages_ReportsProgressWithEstimate(t *testing.T) {
	_, client := newScanFixture(t)
	var calls [][2]int
	collect(t, client, models.NewSearchRule(), ScanOptions{Strict: true, Progress: func(done, est int) {
		calls = append(calls, [2]int{done, est})
	}})
	if len(calls) != 1 || calls[0] != [2]int{4, 4} {
		t.Errorf("progress calls = %v, want [[4 4]]", calls)
	}
}

func TestScanMessages_ProgressCountsRecordsReadNotMatched(t *testing.T) {
	_, client := newScanFixture(t)
	to := "dave@example.com"
	var calls [][2]int
	_, n := collect(t, client, models.SearchRule{Recipient: &to}, ScanOptions{Strict: true, Progress: func(done, est int) {
		calls = append(calls, [2]int{done, est})
	}})
	if n != 1 {
		t.Errorf("returned count = %d, want 1 (matched)", n)
	}
	if len(calls) != 1 || calls[0] != [2]int{4, 4} {
		t.Errorf("progress calls = %v, want [[4 4]] (records read, not matched)", calls)
	}
}

func TestScanMessages_RejectsFullTextRules(t *testing.T) {
	stub, client := newScanFixture(t)
	text := "invoice"
	_, err := ScanMessages(context.Background(), client, models.SearchRule{Text: &text}, ScanOptions{Strict: true},
		func(models.MessageRecord) error { return nil })
	var ue *apperr.UsageError
	if !errors.As(err, &ue) {
		t.Fatalf("err = %v, want *apperr.UsageError", err)
	}
	for _, req := range stub.Requests {
		if strings.Contains(req.URL.Path, "/messages") {
			t.Errorf("no /messages request expected, got %s", req.URL.String())
		}
	}
}
