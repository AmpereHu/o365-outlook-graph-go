package rules

import (
	"testing"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

func strp(s string) *string { return &s }
func boolp(b bool) *bool    { return &b }
func intp(i int) *int       { return &i }

// These cases are a 1:1 port of tests/unit/test_rule_compiler.py — every
// test function there has a matching case here with the same name.
func TestCompile_SenderOnlyIsFilterMode(t *testing.T) {
	q := Compile(models.SearchRule{Sender: strp("alice@acme.com")})

	if q.Strategy != models.StrategyFilter {
		t.Errorf("strategy = %v, want filter", q.Strategy)
	}
	if q.PathSuffix != "/messages" {
		t.Errorf("path_suffix = %q, want /messages", q.PathSuffix)
	}
	assertParam(t, q, "$filter", "from/emailAddress/address eq 'alice@acme.com'")
	assertParamAbsent(t, q, "$orderby") // from is a navigation property, Graph can't $orderby alongside it
	if !q.ClientSortDesc {
		t.Error("client_sort_desc should be true")
	}
	assertParam(t, q, "$select", SelectFields)
	assertParamAbsent(t, q, "$search")
	if len(q.Headers) != 0 {
		t.Errorf("headers = %v, want empty", q.Headers)
	}
}

func TestCompile_SubjectContainsFilter(t *testing.T) {
	q := Compile(models.SearchRule{SubjectContains: strp("invoice")})
	if q.Strategy != models.StrategyFilter {
		t.Errorf("strategy = %v, want filter", q.Strategy)
	}
	assertParam(t, q, "$filter", "contains(subject,'invoice')")
}

func TestCompile_TextForcesSearchModeWithoutOrderby(t *testing.T) {
	q := Compile(models.SearchRule{Text: strp("urgent OR critical")})
	if q.Strategy != models.StrategySearch {
		t.Errorf("strategy = %v, want search", q.Strategy)
	}
	assertParam(t, q, "$search", `"urgent OR critical"`)
	if q.Headers["ConsistencyLevel"] != "eventual" {
		t.Errorf("ConsistencyLevel header = %q, want eventual", q.Headers["ConsistencyLevel"])
	}
	assertParamAbsent(t, q, "$orderby")
	assertParamAbsent(t, q, "$filter")
}

func TestCompile_BodyContainsForcesSearchMode(t *testing.T) {
	q := Compile(models.SearchRule{Sender: strp("a@b.com"), BodyContains: strp("contract")})
	if q.Strategy != models.StrategySearch {
		t.Errorf("strategy = %v, want search", q.Strategy)
	}
	assertParam(t, q, "$search", `"from:a@b.com AND body:contract"`)
}

func TestCompile_AttachmentNameForcesSearchMode(t *testing.T) {
	q := Compile(models.SearchRule{AttachmentName: strp("invoice.pdf")})
	if q.Strategy != models.StrategySearch {
		t.Errorf("strategy = %v, want search", q.Strategy)
	}
	assertParam(t, q, "$search", `"attachment:invoice.pdf"`)
	if q.Headers["ConsistencyLevel"] != "eventual" {
		t.Error("expected ConsistencyLevel: eventual header")
	}
	assertParamAbsent(t, q, "$orderby")
}

func TestCompile_AttachmentNameCombinedWithSender(t *testing.T) {
	q := Compile(models.SearchRule{Sender: strp("a@b.com"), AttachmentName: strp("report.xlsx")})
	if q.Strategy != models.StrategySearch {
		t.Errorf("strategy = %v, want search", q.Strategy)
	}
	assertParam(t, q, "$search", `"from:a@b.com AND attachment:report.xlsx"`)
}

func TestCompile_DateRangeFilter(t *testing.T) {
	q := Compile(models.SearchRule{Received: &models.DateRange{After: strp("2026-01-01"), Before: strp("2026-02-01")}})
	assertParam(t, q, "$filter", "receivedDateTime ge 2026-01-01T00:00:00Z and receivedDateTime lt 2026-02-01T00:00:00Z")
	assertParam(t, q, "$orderby", "receivedDateTime desc") // date-only filter can coexist with server-side $orderby
	if q.ClientSortDesc {
		t.Error("client_sort_desc should be false")
	}
}

func TestCompile_SenderWithDateBlocksServerOrderby(t *testing.T) {
	// Reproduces the reported crash combination: from + after + has_attachments + folder.
	q := Compile(models.SearchRule{
		Sender:         strp("billing@acme.com"),
		Received:       &models.DateRange{After: strp("2026-06-25")},
		HasAttachments: boolp(true),
		Folder:         strp("proj-a406"),
	})
	if q.Strategy != models.StrategyFilter {
		t.Errorf("strategy = %v, want filter", q.Strategy)
	}
	assertParamAbsent(t, q, "$orderby")
	if !q.ClientSortDesc {
		t.Error("client_sort_desc should be true")
	}
}

func TestCompile_HasAttachmentsBlocksServerOrderby(t *testing.T) {
	q := Compile(models.SearchRule{HasAttachments: boolp(true)})
	assertParamAbsent(t, q, "$orderby")
	if !q.ClientSortDesc {
		t.Error("client_sort_desc should be true")
	}
}

func TestCompile_DateRangeSearchModeUsesKQL(t *testing.T) {
	q := Compile(models.SearchRule{Text: strp("hi"), Received: &models.DateRange{After: strp("2026-01-01")}})
	assertParam(t, q, "$search", `"received>=2026-01-01 AND hi"`)
}

func TestCompile_HasAttachmentsAndIsRead(t *testing.T) {
	q := Compile(models.SearchRule{HasAttachments: boolp(true), IsRead: boolp(false)})
	assertParam(t, q, "$filter", "hasAttachments eq true and isRead eq false")
}

func TestCompile_FolderChangesPathSuffix(t *testing.T) {
	q := Compile(models.SearchRule{Sender: strp("a@b.com"), Folder: strp("inbox")})
	if q.PathSuffix != "/mailFolders/inbox/messages" {
		t.Errorf("path_suffix = %q, want /mailFolders/inbox/messages", q.PathSuffix)
	}
}

func TestCompile_SingleQuoteEscaping(t *testing.T) {
	q := Compile(models.SearchRule{Sender: strp("o'brien@x.com")})
	assertParam(t, q, "$filter", "from/emailAddress/address eq 'o''brien@x.com'")
}

func TestCompile_TopClamped(t *testing.T) {
	cases := []struct {
		top      int
		expected string
	}{
		{5000, "1000"},
		{0, "1"},
		{25, "25"},
	}
	for _, c := range cases {
		q := Compile(models.SearchRule{Sender: strp("a@b.com"), Top: intp(c.top)})
		assertParam(t, q, "$top", c.expected)
	}
}

func TestCompile_MaxResultsPassedThrough(t *testing.T) {
	q := Compile(models.SearchRule{Sender: strp("a@b.com"), MaxResults: intp(42)})
	if q.MaxResults == nil || *q.MaxResults != 42 {
		t.Errorf("max_results = %v, want 42", q.MaxResults)
	}
}

// TestCompile_DefaultTopAndOrderDesc guards the EffectiveTop/EffectiveOrderDesc
// pointer-default machinery specifically: a rule that never sets Top/OrderDesc
// must behave exactly as pydantic's top=25, order_desc=true defaults would.
func TestCompile_DefaultTopAndOrderDesc(t *testing.T) {
	q := Compile(models.SearchRule{Sender: strp("a@b.com")})
	assertParam(t, q, "$top", "25")
	// order_desc defaults to true, and sender blocks server $orderby, so
	// this must resolve to client-side sorting, not "no sort at all".
	if !q.ClientSortDesc {
		t.Error("order_desc should default to true, forcing client_sort_desc when blocked")
	}
}

// TestCompile_FilterModeWithCJKFolderAndSubject covers the rule shape the
// primary downstream API consumer sends to POST /v1/messages/search:
// sender + subject_contains (含中文與全形冒號) + has_attachments + a
// nested CJK folder path. This is the exact combination that used to crash
// Graph with "The restriction or sort order is too complex for this
// operation" before _filter_blocks_orderby existed — the single
// highest-value case in this whole test file.
func TestCompile_FilterModeWithCJKFolderAndSubject(t *testing.T) {
	q := Compile(models.SearchRule{
		Sender:          strp("billing@acme.com"),
		SubjectContains: strp("月結報表：Acme"),
		HasAttachments:  boolp(true),
		Folder:          strp("收件匣/客戶/Acme"),
	})

	if q.Strategy != models.StrategyFilter {
		t.Fatalf("strategy = %v, want filter", q.Strategy)
	}
	if q.PathSuffix != "/mailFolders/收件匣/客戶/Acme/messages" {
		t.Errorf("path_suffix = %q", q.PathSuffix)
	}
	assertParam(t, q, "$filter",
		"from/emailAddress/address eq 'billing@acme.com' and contains(subject,'月結報表：Acme') and hasAttachments eq true")
	assertParamAbsent(t, q, "$orderby")
	assertParamAbsent(t, q, "$search")
	if !q.ClientSortDesc {
		t.Error("client_sort_desc should be true — this exact shape used to crash Graph before that flag existed")
	}
}

func assertParam(t *testing.T, q models.GraphQuery, key, want string) {
	t.Helper()
	for _, p := range q.Params {
		if p.Key == key {
			if p.Value != want {
				t.Errorf("params[%q] = %q, want %q", key, p.Value, want)
			}
			return
		}
	}
	t.Errorf("params[%q] missing, want %q", key, want)
}

func assertParamAbsent(t *testing.T, q models.GraphQuery, key string) {
	t.Helper()
	for _, p := range q.Params {
		if p.Key == key {
			t.Errorf("params[%q] = %q, want absent", key, p.Value)
		}
	}
}

func TestCompile_RecipientOnlyIsSearchMode(t *testing.T) {
	// Graph rejects toRecipients/any(...) in $filter (verified against a
	// real mailbox 2026-12-07), so --to always compiles to KQL.
	q := Compile(models.SearchRule{Recipient: strp("bob@example.com")})
	if q.Strategy != models.StrategySearch {
		t.Errorf("strategy = %v, want search", q.Strategy)
	}
	assertParam(t, q, "$search", `"(to:bob@example.com OR cc:bob@example.com)"`)
	if q.Headers["ConsistencyLevel"] != "eventual" {
		t.Errorf("ConsistencyLevel header = %q, want eventual", q.Headers["ConsistencyLevel"])
	}
	assertParamAbsent(t, q, "$filter")
	assertParamAbsent(t, q, "$orderby")
	assertParam(t, q, "$select", SelectFields)
}

func TestCompile_RecipientWithSenderAndSubjectUsesKQL(t *testing.T) {
	q := Compile(models.SearchRule{Sender: strp("alice@acme.com"), Recipient: strp("bob@example.com"), SubjectContains: strp("報價")})
	assertParam(t, q, "$search", `"from:alice@acme.com AND (to:bob@example.com OR cc:bob@example.com) AND subject:報價"`)
	assertParamAbsent(t, q, "$filter")
}

func TestCompile_RecipientInSearchModeUsesKQL(t *testing.T) {
	q := Compile(models.SearchRule{Sender: strp("alice@acme.com"), Recipient: strp("bob@example.com"), SubjectContains: strp("invoice"), Text: strp("urgent")})
	if q.Strategy != models.StrategySearch {
		t.Errorf("strategy = %v, want search", q.Strategy)
	}
	assertParam(t, q, "$search", `"from:alice@acme.com AND (to:bob@example.com OR cc:bob@example.com) AND subject:invoice AND urgent"`)
	assertParamAbsent(t, q, "$filter")
}
