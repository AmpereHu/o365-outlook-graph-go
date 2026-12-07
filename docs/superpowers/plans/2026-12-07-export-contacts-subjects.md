# `search --to` 與 export／contacts／subjects Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 新增 `search --to` 收件人篩選，以及 `export`（JSONL 匯出）、`contacts`（地址彙整）、`subjects`（主旨彙整）三個指令，讓 AI Agent 能一次取得整個信箱的收寄件人與主旨資料。

**Architecture:** `rules.Compile` 新增 `Recipient` 編譯；`services.ScanMessages` 逐資料夾分頁掃描、每筆以 callback 交出 `models.MessageRecord`；`services` 內的純函式彙整器（contacts／subjects）與 `RecordFilter` 同時服務「直接掃信箱」與「`--input` JSONL 離線」兩種來源；`cli` 只做旗標、檔案輸出與呈現。

**Tech Stack:** Go 1.27、cobra、標準函式庫 `encoding/csv`／`encoding/json`／`regexp`、既有 `graphx.StubTransport` 測試替身。

**Spec:** `docs/superpowers/specs/2026-12-07-export-contacts-subjects-design.md`

## Global Constraints

- JSON struct tag 一律**不用** `omitempty`；序列化成陣列的 slice 一律以 `make([]T, 0)` 建構（不可為 nil）。
- 分層：`internal/services/*`、`internal/models/*` **絕不** import `internal/cli/*` 或 `internal/httpapi/*`。
- `search` 既有輸出欄位與 `rules.SelectFields` 不可改動。
- 測試資料只用 `acme.com`／`example.com` 網域、短合成 ID（如 `f-inbox`、`m1`）；**不可**貼真實 email、租戶 ID、GUID、message ID、資料夾名稱。
- 每個任務結束前：`gofmt -l .` 無輸出、`go vet ./...` 通過、`go test -race ./...` 通過。計畫中的程式碼排版不一定符合 gofmt（如 map literal 對齊），新增／修改檔案後先跑 `gofmt -w <檔案>`。
- git 指令一律加 `rtk` 前綴（例：`rtk git add …`、`rtk git commit …`）。
- commit 訊息結尾必須是 session 提供的 Co-Authored-By 行（Claude Opus 5.5 的 noreply 位址）。本檔不寫出該 email（denylist 會擋非假網域的 email），各任務的 commit 指令以 `$CO_AUTHOR` 代入：在**同一個** shell 指令裡先設定 `CO_AUTHOR='Co-Authored-By: …'` 再 commit。
- 在 `feat/export-contacts-subjects` 分支工作，**不要 push**。
- 實機驗證只輸出 `ok`／`count`／錯誤碼等摘要，不得把信件內容、地址印到終端或寫進 repo；暫存檔放 repo 外的暫存目錄（下文以 `$SCRATCH` 表示）。

---

## File Structure

| 檔案 | 動作 | 職責 |
|---|---|---|
| `internal/models/rule.go` | 修改 | `SearchRule.Recipient` |
| `internal/rules/compile.go` | 修改 | `Recipient` → search-mode KQL |
| `internal/rules/io.go` | 修改 | TOML 規則讀 `recipient` |
| `internal/cli/flags.go`、`internal/cli/search.go` | 修改 | `search --to` |
| `internal/models/export.go` | 新增 | `MessageRecord`、`MessageRecordFromGraph` |
| `internal/services/filter.go` | 新增 | `RecordFilter`、`ParseDateBound` |
| `internal/services/aggregate.go` | 新增 | `NormalizeSubject`、`ContactsAggregator`、`SubjectsAggregator` |
| `internal/services/records.go` | 新增 | `ReadRecords`（JSONL） |
| `internal/services/scan.go` | 新增 | `ScanMessages`、`ScanOptions`、`ScanSelectFields` |
| `internal/cli/tabular.go` | 新增 | CSV（BOM）／JSON 陣列輸出、檔案摘要 |
| `internal/cli/scanflags.go` | 新增 | 三指令共用旗標、驗證、資料來源 |
| `internal/cli/export.go`、`contacts.go`、`subjects.go` | 新增 | 指令 |
| `internal/cli/root.go` | 修改 | 註冊三指令 |
| `README.md`、`CLAUDE.md` | 修改 | 文件 |

---

### Task 1: `SearchRule.Recipient` 與 `search --to`

**Files:**
- Modify: `internal/models/rule.go`（`SearchRule` struct）
- Modify: `internal/rules/compile.go`（`Compile` 的 `useSearch`、`buildKQL`）
- Modify: `internal/rules/io.go`（`ruleFromTOMLMap`）
- Modify: `internal/cli/flags.go`（`searchOptions`、`ruleFromOptions`）
- Modify: `internal/cli/search.go`（`newSearchCmd`）
- Test: `internal/rules/compile_test.go`、`internal/rules/io_test.go`

**Interfaces:**
- Produces: `models.SearchRule.Recipient *string`（JSON／YAML 鍵 `recipient`）；`rules.Compile` 對 `Recipient` 的編譯結果。

- [ ] **Step 1: 寫失敗的 compile 測試**

附加到 `internal/rules/compile_test.go` 檔尾（`assertParam` 之前或之後皆可）：

```go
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
```

- [ ] **Step 2: 寫失敗的 TOML 規則測試**

附加到 `internal/rules/io_test.go`：

```go
func TestLoadRules_TOML_Recipient(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "o365mail.toml")
	content := `
[[rules]]
name = "to-bob"
recipient = "bob@example.com"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRules(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Recipient == nil || *got[0].Recipient != "bob@example.com" {
		t.Fatalf("recipient not loaded: %+v", got)
	}
}

func TestLoadRules_YAMLAndJSON_Recipient(t *testing.T) {
	files := map[string]string{
		"rules.yaml": "rules:\n  - name: to-bob\n    recipient: bob@example.com\n",
		"rules.json": `{"rules":[{"name":"to-bob","recipient":"bob@example.com"}]}`,
	}
	for name, content := range files {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := LoadRules(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(got) != 1 || got[0].Recipient == nil || *got[0].Recipient != "bob@example.com" {
			t.Fatalf("%s: recipient not loaded: %+v", name, got)
		}
	}
}
```

- [ ] **Step 3: 確認測試失敗**

Run: `go test ./internal/rules/ 2>&1 | tail -20`
Expected: 編譯失敗，`unknown field Recipient in struct literal`。

- [ ] **Step 4: 新增欄位**

`internal/models/rule.go`，在 `Sender` 那一行之後插入：

```go
	// Recipient is a Go-only extension (no Python counterpart): matches
	// messages whose To or Cc contains this exact address.
	Recipient       *string    `json:"recipient" yaml:"recipient,omitempty"`
```

（執行 `gofmt -w internal/models/rule.go` 讓欄位對齊。）

- [ ] **Step 5: 編譯邏輯**

`internal/rules/compile.go`：

`Compile` 的 `useSearch` 改為（`Recipient` 觸發 search-mode）：

```go
	useSearch := str(rule.Text) != "" || str(rule.BodyContains) != "" || str(rule.AttachmentName) != "" ||
		str(rule.Recipient) != ""
```

並在該行上方加註解：

```go
	// Recipient forces search-mode: Graph rejects toRecipients/any(...) in
	// $filter ("The query filter contains one or more invalid nodes."), so
	// --to is only expressible as KQL.
```

`buildKQL` 中，在 `from:` 那段之後插入：

```go
	if v := str(rule.Recipient); v != "" {
		terms = append(terms, fmt.Sprintf("(to:%s OR cc:%s)", v, v))
	}
```

`buildFilter` 與 `filterBlocksOrderby` **不**處理 `Recipient`（search-mode 不會走到它們）。

- [ ] **Step 6: TOML 讀取**

`internal/rules/io.go` 的 `ruleFromTOMLMap`，在 `r.Sender = strPtr(m, "sender")` 之後加：

```go
	r.Recipient = strPtr(m, "recipient")
```

- [ ] **Step 7: `search --to` 旗標**

`internal/cli/flags.go`：`searchOptions` 在 `Sender *string` 後加 `Recipient *string`；`ruleFromOptions` 在 `if opts.Sender != nil {…}` 後加：

```go
	if opts.Recipient != nil {
		base.Recipient = opts.Recipient
	}
```

`internal/cli/search.go`：
- 變數宣告第一行改為 `from, to, subject, text, attachmentName string`
- 在 `if cmd.Flags().Changed("from") {…}` 後加：

```go
			if cmd.Flags().Changed("to") {
				opts.Recipient = &to
			}
```

- 在 `--from` 旗標註冊之後加：

```go
	cmd.Flags().StringVar(&to, "to", "", "收件人或副本 email（精確比對）")
```

- [ ] **Step 8: 跑測試**

Run: `go test ./internal/rules/ ./internal/cli/ ./internal/models/ && gofmt -l . && go vet ./...`
Expected: 全部 PASS，gofmt 無輸出。

- [ ] **Step 9: 全套測試**

Run: `go test -race ./... 2>&1 | tail -15`
Expected: 全部 `ok`（既有 Python 對照測試不受影響，因 `Recipient` 預設 nil）。

- [ ] **Step 10: Commit**

```bash
rtk git add internal/models/rule.go internal/rules/compile.go internal/rules/io.go internal/rules/compile_test.go internal/rules/io_test.go internal/cli/flags.go internal/cli/search.go
rtk git commit -m "feat(search): add --to recipient filter (To or Cc)

$CO_AUTHOR"
```

---

### Task 2: 實機驗證 `any()` 收件人篩選（關卡，無程式碼）

**狀態：已執行（2026-12-07）**：filter-mode `any()` 被 Graph 拒絕，KQL 可用；使用者選擇混合做法，Task 1／6 已依此修訂。

**目的：** spec §9 風險。Graph 文件未明確保證 message 的 `toRecipients/any()` 可用；若被拒，**停止後續任務並回報使用者**（退路 KQL `recipients:` 需使用者決定）。

**Files:** 無（只建 scratchpad 暫存執行檔）。

- [ ] **Step 1: 建暫存執行檔**

```bash
cd "$REPO"  # repo 根目錄
go build -o $SCRATCH/o365mail-dev ./cmd/o365mail
```

- [ ] **Step 2: 取本人地址（不印出）並測四種組合**

必須在 repo 根目錄執行（`o365mail.toml` 在此）。只印摘要：

```bash
cd "$REPO"  # repo 根目錄
BIN=$SCRATCH/o365mail-dev
ME=$($BIN whoami --json | jq -r '.data.mail // .data.userPrincipalName')
test -n "$ME" && echo "got self address" || echo "NO ADDRESS"
for args in "--to $ME" "--to $ME --after 2026-01-01" "--to $ME --subject a" "--to $ME --text the"; do
  printf '%-28s ' "$(echo "$args" | sed "s/$ME/<me>/")"
  $BIN search $args --limit 3 --json | jq -c '{ok, count, err: .error.code, msg: (.error.message // "" | .[0:80])}'
done
```

Expected：四行皆 `"ok":true`，且第一行 `count` ≥ 1。

- [ ] **Step 3: 判定**

- 全部 `ok:true` → 繼續 Task 3。
- 任何 filter-mode 列（前三列）回 `GRAPH` 錯誤（如 `InefficientFilter`、`ErrorInvalidProperty`）→ **停止**，把該列輸出（已去識別化）回報使用者，詢問是否改採 KQL `recipients:` 退路。
- 第四列（search-mode）失敗但前三列成功 → 回報使用者，其餘任務可繼續。

- [ ] **Step 4: 清掉暫存執行檔**

```bash
rm -f $SCRATCH/o365mail-dev
```

---

### Task 3: `MessageRecord` 與 `RecordFilter`

**Files:**
- Create: `internal/models/export.go`
- Create: `internal/services/filter.go`
- Test: `internal/models/export_test.go`、`internal/services/filter_test.go`

**Interfaces:**
- Produces:
  - `models.MessageRecord{ID string; ConversationID *string; Subject *string; From *EmailAddress; To []EmailAddress; Cc []EmailAddress; ReceivedDateTime *GraphTime; Folder string}`
  - `models.MessageRecordFromGraph(obj map[string]any, folder string) (MessageRecord, error)`
  - `services.RecordFilter{From, To, SubjectContains, Domain string; After, Before *time.Time}`、`(RecordFilter) Match(models.MessageRecord) bool`
  - `services.ParseDateBound(s string) (*time.Time, error)`（格式錯 → `*apperr.UsageError`）

- [ ] **Step 1: 寫失敗的 models 測試**

`internal/models/export_test.go`：

```go
package models

import (
	"encoding/json"
	"testing"
)

func TestMessageRecordFromGraph_MapsFieldsAndKeyOrder(t *testing.T) {
	obj := map[string]any{
		"id":             "m1",
		"conversationId": "c1",
		"subject":        "RE: 報價",
		"from":           map[string]any{"emailAddress": map[string]any{"name": "Alice", "address": "alice@acme.com"}},
		"toRecipients": []any{
			map[string]any{"emailAddress": map[string]any{"name": "Bob", "address": "bob@example.com"}},
		},
		"receivedDateTime": "2026-01-02T03:04:05.1234567Z",
	}
	rec, err := MessageRecordFromGraph(obj, "Inbox/Acme")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"m1","conversation_id":"c1","subject":"RE: 報價","from":{"name":"Alice","address":"alice@acme.com"},"to":[{"name":"Bob","address":"bob@example.com"}],"cc":[],"received_date_time":"2026-01-02T03:04:05.123456Z","folder":"Inbox/Acme"}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

func TestMessageRecordFromGraph_MissingFromIsNull(t *testing.T) {
	rec, err := MessageRecordFromGraph(map[string]any{"id": "m2"}, "Drafts")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rec)
	want := `{"id":"m2","conversation_id":null,"subject":null,"from":null,"to":[],"cc":[],"received_date_time":null,"folder":"Drafts"}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

func TestMessageRecord_JSONRoundTrip(t *testing.T) {
	line := `{"id":"m1","conversation_id":"c1","subject":"x","from":{"name":"A","address":"a@acme.com"},"to":[],"cc":[{"name":"B","address":"b@example.com"}],"received_date_time":"2026-01-02T03:04:05Z","folder":"Inbox"}`
	var rec MessageRecord
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rec)
	if string(b) != line {
		t.Errorf("got  %s\nwant %s", b, line)
	}
}
```

- [ ] **Step 2: 寫失敗的 filter 測試**

`internal/services/filter_test.go`：

```go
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
```

- [ ] **Step 3: 確認失敗**

Run: `go test ./internal/models/ ./internal/services/ 2>&1 | tail -10`
Expected: 編譯失敗，`undefined: MessageRecordFromGraph`／`undefined: RecordFilter`。

- [ ] **Step 4: 實作 `internal/models/export.go`**

```go
package models

// MessageRecord is one line of `o365mail export`'s JSONL output and the
// unit consumed by contacts/subjects aggregation. Go-only extension (no
// Python counterpart). Field order is the JSONL key order; To/Cc are
// always non-nil so they serialize as `[]`, never `null`.
type MessageRecord struct {
	ID               string         `json:"id"`
	ConversationID   *string        `json:"conversation_id"`
	Subject          *string        `json:"subject"`
	From             *EmailAddress  `json:"from"`
	To               []EmailAddress `json:"to"`
	Cc               []EmailAddress `json:"cc"`
	ReceivedDateTime *GraphTime     `json:"received_date_time"`
	Folder           string         `json:"folder"`
}

// MessageRecordFromGraph builds a MessageRecord from a Graph message
// object selected with services.ScanSelectFields. folder is the folder's
// display path (or its ID when the path is unknown).
func MessageRecordFromGraph(obj map[string]any, folder string) (MessageRecord, error) {
	rec := MessageRecord{
		ID:             graphStr(obj["id"]),
		ConversationID: graphStrPtr(obj["conversationId"]),
		Subject:        graphStrPtr(obj["subject"]),
		To:             recipientsFromGraphAny(obj["toRecipients"]),
		Cc:             recipientsFromGraphAny(obj["ccRecipients"]),
		Folder:         folder,
	}
	if from, ok := obj["from"].(map[string]any); ok {
		rec.From = EmailAddressFromGraph(from)
	}
	if raw, ok := obj["receivedDateTime"].(string); ok && raw != "" {
		gt, err := parseGraphTimeString(raw)
		if err != nil {
			return MessageRecord{}, err
		}
		rec.ReceivedDateTime = &gt
	}
	return rec, nil
}
```

- [ ] **Step 5: 實作 `internal/services/filter.go`**

```go
package services

import (
	"strings"
	"time"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// RecordFilter is the client-side equivalent of the search flags, applied
// to MessageRecords read from an export file (--input) and, for Domain
// only, to records streamed from a live scan. Empty fields are ignored.
// Address and subject comparisons are case-insensitive.
type RecordFilter struct {
	From            string     // sender address, exact
	To              string     // To or Cc address, exact
	SubjectContains string     // substring of subject
	Domain          string     // any of from/to/cc ends with "@"+Domain
	After           *time.Time // received >= After
	Before          *time.Time // received < Before
}

// ParseDateBound parses a "YYYY-MM-DD" flag value as UTC midnight, the
// same instant rules.Compile's fmtDate sends to Graph.
func ParseDateBound(s string) (*time.Time, error) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil, apperr.NewUsageError("日期格式錯誤（需為 YYYY-MM-DD）：%s", s)
	}
	return &t, nil
}

// Match reports whether rec satisfies every non-empty criterion.
func (f RecordFilter) Match(rec models.MessageRecord) bool {
	if f.From != "" && (rec.From == nil || !addressEquals(rec.From, f.From)) {
		return false
	}
	if f.To != "" && !anyAddressEquals(rec.To, f.To) && !anyAddressEquals(rec.Cc, f.To) {
		return false
	}
	if f.SubjectContains != "" {
		subject := ""
		if rec.Subject != nil {
			subject = *rec.Subject
		}
		if !strings.Contains(strings.ToLower(subject), strings.ToLower(f.SubjectContains)) {
			return false
		}
	}
	if f.After != nil || f.Before != nil {
		if rec.ReceivedDateTime == nil {
			return false
		}
		at := rec.ReceivedDateTime.Time
		if f.After != nil && at.Before(*f.After) {
			return false
		}
		if f.Before != nil && !at.Before(*f.Before) {
			return false
		}
	}
	if f.Domain != "" && !recordHasDomain(rec, f.Domain) {
		return false
	}
	return true
}

func normalizedAddress(a *models.EmailAddress) string {
	if a == nil || a.Address == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(*a.Address))
}

func addressEquals(a *models.EmailAddress, want string) bool {
	return normalizedAddress(a) == strings.ToLower(strings.TrimSpace(want))
}

func anyAddressEquals(list []models.EmailAddress, want string) bool {
	for i := range list {
		if addressEquals(&list[i], want) {
			return true
		}
	}
	return false
}

func recordHasDomain(rec models.MessageRecord, domain string) bool {
	suffix := "@" + strings.ToLower(strings.TrimPrefix(strings.TrimSpace(domain), "@"))
	if strings.HasSuffix(normalizedAddress(rec.From), suffix) {
		return true
	}
	for _, list := range [][]models.EmailAddress{rec.To, rec.Cc} {
		for i := range list {
			if strings.HasSuffix(normalizedAddress(&list[i]), suffix) {
				return true
			}
		}
	}
	return false
}
```

- [ ] **Step 6: 跑測試**

Run: `go test ./internal/models/ ./internal/services/ && gofmt -l . && go vet ./...`
Expected: PASS，gofmt 無輸出。若 `TestMessageRecordFromGraph_MapsFieldsAndKeyOrder` 的時間字串不符，以 `GraphTime.MarshalJSON` 實際行為為準修正**測試期望值**（7 位小數截成 6 位）。

- [ ] **Step 7: Commit**

```bash
rtk git add internal/models/export.go internal/models/export_test.go internal/services/filter.go internal/services/filter_test.go
rtk git commit -m "feat(models): add MessageRecord and client-side RecordFilter

$CO_AUTHOR"
```

---

### Task 4: 彙整器（contacts／subjects）

**Files:**
- Create: `internal/services/aggregate.go`
- Test: `internal/services/aggregate_test.go`

**Interfaces:**
- Consumes: `models.MessageRecord`（Task 3）；測試沿用 Task 3 的 `addr`、`gtime` helper（同 package）。
- Produces:
  - `services.NoSubject = "(無主旨)"`、`services.NormalizeSubject(s string) string`
  - `services.ContactRow{Address, Name string; FromCount, ToCount, CcCount, Total int; FirstSeen, LastSeen *models.GraphTime}`
  - `services.NewContactsAggregator() *ContactsAggregator`；方法 `Add(models.MessageRecord)`、`Messages() int`、`Rows() []ContactRow`
  - `services.SubjectRow{Subject string; Count int; FirstSeen, LastSeen *models.GraphTime}`
  - `services.NewSubjectsAggregator() *SubjectsAggregator`；方法 `Add`、`Messages`、`Rows() []SubjectRow`

- [ ] **Step 1: 寫失敗測試**

`internal/services/aggregate_test.go`：

```go
package services

import (
	"testing"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

func TestNormalizeSubject(t *testing.T) {
	cases := map[string]string{
		"RE: 報價單":               "報價單",
		"re:FW: Fwd: 報價單":       "報價單",
		"回覆: 轉寄：報價單":           "報價單",
		"回复：转发: 答复: 答覆:x":     "x",
		"  RE :  Weekly   sync  ": "Weekly sync",
		"Release: notes":         "Release: notes",
		"RE:":                    "",
		"":                       "",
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
```

- [ ] **Step 2: 確認失敗**

Run: `go test ./internal/services/ -run 'Normalize|Aggregator' 2>&1 | tail -5`
Expected: 編譯失敗，`undefined: NormalizeSubject`。

- [ ] **Step 3: 實作 `internal/services/aggregate.go`**

```go
package services

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// NoSubject is the display text for messages whose subject is empty after
// normalization.
const NoSubject = "(無主旨)"

// subjectPrefix matches one leading reply/forward marker, ASCII or CJK,
// with a half- or full-width colon. "Release:" does not match because the
// colon must follow the marker (plus optional spaces) directly.
var subjectPrefix = regexp.MustCompile(`(?i)^\s*(?:re|fw|fwd|回覆|回复|轉寄|转发|答覆|答复)\s*[:：]\s*`)

// NormalizeSubject strips every stacked reply/forward prefix and collapses
// whitespace. Returns "" when nothing is left.
func NormalizeSubject(s string) string {
	for {
		loc := subjectPrefix.FindStringIndex(s)
		if loc == nil {
			break
		}
		s = s[loc[1]:]
	}
	return strings.Join(strings.Fields(s), " ")
}

// ContactRow is one address in `o365mail contacts` output.
type ContactRow struct {
	Address   string            `json:"address"`
	Name      string            `json:"name"`
	FromCount int               `json:"from_count"`
	ToCount   int               `json:"to_count"`
	CcCount   int               `json:"cc_count"`
	Total     int               `json:"total"`
	FirstSeen *models.GraphTime `json:"first_seen"`
	LastSeen  *models.GraphTime `json:"last_seen"`
}

type contactRole int

const (
	roleFrom contactRole = iota
	roleTo
	roleCc
)

type nameStat struct {
	count int
	last  time.Time
}

type contactAcc struct {
	row   ContactRow
	names map[string]*nameStat
}

// ContactsAggregator tallies how often each address appears as sender, To
// or Cc. An address repeated within one message's To (or Cc) counts once.
type ContactsAggregator struct {
	byAddr   map[string]*contactAcc
	messages int
}

func NewContactsAggregator() *ContactsAggregator {
	return &ContactsAggregator{byAddr: map[string]*contactAcc{}}
}

func (a *ContactsAggregator) Messages() int { return a.messages }

func (a *ContactsAggregator) Add(rec models.MessageRecord) {
	a.messages++
	if rec.From != nil {
		a.touch(*rec.From, roleFrom, rec.ReceivedDateTime)
	}
	a.touchAll(rec.To, roleTo, rec.ReceivedDateTime)
	a.touchAll(rec.Cc, roleCc, rec.ReceivedDateTime)
}

func (a *ContactsAggregator) touchAll(list []models.EmailAddress, role contactRole, at *models.GraphTime) {
	seen := map[string]bool{}
	for i := range list {
		key := normalizedAddress(&list[i])
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		a.touch(list[i], role, at)
	}
}

func (a *ContactsAggregator) touch(addr models.EmailAddress, role contactRole, at *models.GraphTime) {
	key := normalizedAddress(&addr)
	if key == "" {
		return
	}
	acc, ok := a.byAddr[key]
	if !ok {
		acc = &contactAcc{row: ContactRow{Address: key}, names: map[string]*nameStat{}}
		a.byAddr[key] = acc
	}
	switch role {
	case roleFrom:
		acc.row.FromCount++
	case roleTo:
		acc.row.ToCount++
	case roleCc:
		acc.row.CcCount++
	}
	acc.row.FirstSeen, acc.row.LastSeen = widenSeen(acc.row.FirstSeen, acc.row.LastSeen, at)
	if addr.Name != nil {
		if name := strings.TrimSpace(*addr.Name); name != "" {
			st, ok := acc.names[name]
			if !ok {
				st = &nameStat{}
				acc.names[name] = st
			}
			st.count++
			if t := timeOrZero(at); t.After(st.last) {
				st.last = t
			}
		}
	}
}

// Rows returns one row per address, sorted by Total descending then
// Address ascending. Never nil.
func (a *ContactsAggregator) Rows() []ContactRow {
	rows := make([]ContactRow, 0, len(a.byAddr))
	for _, acc := range a.byAddr {
		row := acc.row
		row.Total = row.FromCount + row.ToCount + row.CcCount
		row.Name = mostUsedName(acc.names)
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Total != rows[j].Total {
			return rows[i].Total > rows[j].Total
		}
		return rows[i].Address < rows[j].Address
	})
	return rows
}

// mostUsedName picks the most frequent display name; ties go to the one
// seen most recently, then to the lexicographically smaller name.
func mostUsedName(names map[string]*nameStat) string {
	best := ""
	var bestStat *nameStat
	for name, st := range names {
		switch {
		case bestStat == nil,
			st.count > bestStat.count,
			st.count == bestStat.count && st.last.After(bestStat.last),
			st.count == bestStat.count && st.last.Equal(bestStat.last) && name < best:
			best, bestStat = name, st
		}
	}
	return best
}

// SubjectRow is one normalized subject in `o365mail subjects` output.
type SubjectRow struct {
	Subject   string            `json:"subject"`
	Count     int               `json:"count"`
	FirstSeen *models.GraphTime `json:"first_seen"`
	LastSeen  *models.GraphTime `json:"last_seen"`
}

type subjectAcc struct {
	row       SubjectRow
	key       string
	displayAt time.Time
}

// SubjectsAggregator groups messages by NormalizeSubject (case-folded).
// The displayed subject is the normalized text of the group's most recent
// message.
type SubjectsAggregator struct {
	byKey    map[string]*subjectAcc
	messages int
}

func NewSubjectsAggregator() *SubjectsAggregator {
	return &SubjectsAggregator{byKey: map[string]*subjectAcc{}}
}

func (a *SubjectsAggregator) Messages() int { return a.messages }

func (a *SubjectsAggregator) Add(rec models.MessageRecord) {
	a.messages++
	raw := ""
	if rec.Subject != nil {
		raw = *rec.Subject
	}
	norm := NormalizeSubject(raw)
	if norm == "" {
		norm = NoSubject
	}
	key := strings.ToLower(norm)
	at := timeOrZero(rec.ReceivedDateTime)

	acc, ok := a.byKey[key]
	if !ok {
		acc = &subjectAcc{row: SubjectRow{Subject: norm}, key: key, displayAt: at}
		a.byKey[key] = acc
	} else if at.After(acc.displayAt) {
		acc.row.Subject, acc.displayAt = norm, at
	}
	acc.row.Count++
	acc.row.FirstSeen, acc.row.LastSeen = widenSeen(acc.row.FirstSeen, acc.row.LastSeen, rec.ReceivedDateTime)
}

// Rows returns one row per group, sorted by Count descending then by the
// case-folded subject ascending. Never nil.
func (a *SubjectsAggregator) Rows() []SubjectRow {
	accs := make([]*subjectAcc, 0, len(a.byKey))
	for _, acc := range a.byKey {
		accs = append(accs, acc)
	}
	sort.Slice(accs, func(i, j int) bool {
		if accs[i].row.Count != accs[j].row.Count {
			return accs[i].row.Count > accs[j].row.Count
		}
		return accs[i].key < accs[j].key
	})
	rows := make([]SubjectRow, 0, len(accs))
	for _, acc := range accs {
		rows = append(rows, acc.row)
	}
	return rows
}

func widenSeen(first, last, at *models.GraphTime) (*models.GraphTime, *models.GraphTime) {
	if at == nil {
		return first, last
	}
	if first == nil || at.Time.Before(first.Time) {
		first = at
	}
	if last == nil || at.Time.After(last.Time) {
		last = at
	}
	return first, last
}

func timeOrZero(at *models.GraphTime) time.Time {
	if at == nil {
		return time.Time{}
	}
	return at.Time
}
```

- [ ] **Step 4: 跑測試**

Run: `go test -race ./internal/services/ && gofmt -l . && go vet ./...`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
rtk git add internal/services/aggregate.go internal/services/aggregate_test.go
rtk git commit -m "feat(services): add contacts and subjects aggregators

$CO_AUTHOR"
```

---

### Task 5: JSONL 讀取（`--input`）

**Files:**
- Create: `internal/services/records.go`
- Test: `internal/services/records_test.go`

**Interfaces:**
- Consumes: `models.MessageRecord`（Task 3）
- Produces: `services.ReadRecords(r io.Reader, fn func(models.MessageRecord) error) error`；格式錯誤 → `*apperr.UsageError`，訊息含行號。

- [ ] **Step 1: 寫失敗測試**

`internal/services/records_test.go`：

```go
package services

import (
	"errors"
	"strings"
	"testing"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

func TestReadRecords_ReadsLinesAndSkipsBlank(t *testing.T) {
	in := `{"id":"m1","conversation_id":null,"subject":"a","from":null,"to":[],"cc":[],"received_date_time":null,"folder":"Inbox"}

{"id":"m2","conversation_id":null,"subject":"b","from":null,"to":[],"cc":[],"received_date_time":null,"folder":"Inbox"}
`
	var ids []string
	err := ReadRecords(strings.NewReader(in), func(r models.MessageRecord) error {
		ids = append(ids, r.ID)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ids, ",") != "m1,m2" {
		t.Errorf("ids = %v", ids)
	}
}

func TestReadRecords_BadLineIsUsageErrorWithLineNumber(t *testing.T) {
	for name, in := range map[string]string{
		"not json":   "{\"id\":\"m1\",\"folder\":\"x\"}\nnot-json\n",
		"missing id": "{\"id\":\"m1\",\"folder\":\"x\"}\n{\"folder\":\"x\"}\n",
	} {
		err := ReadRecords(strings.NewReader(in), func(models.MessageRecord) error { return nil })
		var usage *apperr.UsageError
		if !errors.As(err, &usage) {
			t.Errorf("%s: want UsageError, got %v", name, err)
			continue
		}
		if !strings.Contains(usage.Message, "第 2 行") {
			t.Errorf("%s: message %q should name line 2", name, usage.Message)
		}
	}
}

func TestReadRecords_PropagatesCallbackError(t *testing.T) {
	sentinel := errors.New("stop")
	err := ReadRecords(strings.NewReader(`{"id":"m1","folder":"x"}`+"\n"), func(models.MessageRecord) error { return sentinel })
	if !errors.Is(err, sentinel) {
		t.Errorf("err = %v, want sentinel", err)
	}
}
```

- [ ] **Step 2: 確認失敗**

Run: `go test ./internal/services/ -run ReadRecords 2>&1 | tail -5`
Expected: `undefined: ReadRecords`。

- [ ] **Step 3: 實作 `internal/services/records.go`**

```go
package services

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// maxRecordLine bounds one JSONL line; a record with hundreds of
// recipients stays far below this.
const maxRecordLine = 16 * 1024 * 1024

// ReadRecords streams MessageRecords from `o365mail export` JSONL,
// calling fn once per non-blank line in order. A malformed line (bad JSON
// or no id) aborts with a UsageError naming its 1-based line number;
// errors returned by fn are passed through unchanged.
func ReadRecords(r io.Reader, fn func(models.MessageRecord) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), maxRecordLine)
	line := 0
	for sc.Scan() {
		line++
		text := bytes.TrimSpace(sc.Bytes())
		if len(text) == 0 {
			continue
		}
		var rec models.MessageRecord
		if err := json.Unmarshal(text, &rec); err != nil {
			return apperr.NewUsageError("--input 第 %d 行不是有效的 export 紀錄：%v", line, err)
		}
		if rec.ID == "" {
			return apperr.NewUsageError("--input 第 %d 行缺少 id，不是 export 紀錄。", line)
		}
		if err := fn(rec); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return apperr.NewUsageError("讀取 --input 失敗：%v", err)
	}
	return nil
}
```

- [ ] **Step 4: 跑測試**

Run: `go test -race ./internal/services/ && gofmt -l . && go vet ./...`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
rtk git add internal/services/records.go internal/services/records_test.go
rtk git commit -m "feat(services): read export JSONL for offline aggregation

$CO_AUTHOR"
```

---

### Task 6: `ScanMessages`（直接掃信箱）

**Files:**
- Create: `internal/services/scan.go`
- Test: `internal/services/scan_test.go`

**Interfaces:**
- Consumes: `ListFolders`、`ResolveFolder`、`wellKnownFolders`（`folders.go`，同 package）；`rules.Compile`、`rules.MaxTop`；`models.MessageRecordFromGraph`、`RecordFilter`（Task 3）。
- Produces:
  - `services.ScanSelectFields = "id,conversationId,subject,from,toRecipients,ccRecipients,receivedDateTime"`
  - `services.ScanOptions{Recursive, Strict, AllFolders bool; Domain string; Limit int; Progress func(done, estimated int)}`
  - `services.ScanMessages(ctx context.Context, client *graphx.Client, rule models.SearchRule, opts ScanOptions, emit func(models.MessageRecord) error) (int, error)`：回傳交給 `emit` 的筆數。

- [ ] **Step 1: 寫失敗測試**

`internal/services/scan_test.go`：

```go
package services

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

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
```

- [ ] **Step 2: 確認失敗**

Run: `go test ./internal/services/ -run ScanMessages 2>&1 | tail -5`
Expected: `undefined: ScanMessages`。

- [ ] **Step 3: 實作 `internal/services/scan.go`**

```go
package services

import (
	"context"
	"errors"
	"strings"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/rules"
)

// ScanSelectFields is the $select for export/contacts/subjects scans —
// distinct from rules.SelectFields, which `search` keeps for Python parity.
const ScanSelectFields = "id,conversationId,subject,from,toRecipients,ccRecipients,receivedDateTime"

// progressEvery is how many records pass between progress reports.
const progressEvery = 1000

// excludedByDefault are skipped, with their subfolders, by a full-mailbox
// scan unless ScanOptions.AllFolders is set.
var excludedByDefault = []string{"junkemail", "deleteditems"}

// ScanOptions tunes ScanMessages. Limit <= 0 means unlimited; Progress may
// be nil.
type ScanOptions struct {
	Recursive  bool
	Strict     bool
	AllFolders bool
	Domain     string
	Limit      int
	Progress   func(done, estimated int)
}

type scanTarget struct {
	id    string
	path  string
	count *int
}

// ScanMessages streams every message matching rule, folder by folder, to
// emit as a MessageRecord, and returns how many records emit received.
// With rule.Folder unset it covers the whole mailbox except junk/deleted
// (see ScanOptions.AllFolders); otherwise the resolved folder, plus its
// subtree when Recursive. Folders reporting zero items are skipped. Graph
// is not asked to sort. rule.Recipient and opts.Domain are matched
// client-side. A non-nil error from emit stops the scan and is returned
// as-is.
func ScanMessages(ctx context.Context, client *graphx.Client, rule models.SearchRule, opts ScanOptions, emit func(models.MessageRecord) error) (int, error) {
	folders, err := ListFolders(ctx, client)
	if err != nil {
		return 0, err
	}
	targets, err := scanTargets(ctx, client, folders, rule, opts)
	if err != nil {
		return 0, err
	}

	estimated := 0
	for _, t := range targets {
		if t.count != nil {
			estimated += *t.count
		}
	}

	// --to is matched here rather than by Graph: Graph rejects a recipient
	// $filter, and KQL would cap each folder at 1000 results (compileScan
	// strips Recipient so the scan stays in filter-mode).
	filter := RecordFilter{Domain: opts.Domain}
	if rule.Recipient != nil {
		filter.To = *rule.Recipient
	}
	done, reported := 0, -1
	report := func() {
		if opts.Progress != nil && done != reported {
			opts.Progress(done, estimated)
			reported = done
		}
	}

	for _, t := range targets {
		q := compileScan(rule, t.id)
		url := client.ResourceBase() + q.PathSuffix
		for pr := range client.Paginate(ctx, url, q.Params, q.Headers, nil) {
			if pr.Err != nil {
				return done, pr.Err
			}
			rec, err := models.MessageRecordFromGraph(pr.Item, t.path)
			if err != nil {
				return done, err
			}
			if !filter.Match(rec) {
				continue
			}
			if err := emit(rec); err != nil {
				return done, err
			}
			done++
			if done%progressEvery == 0 {
				report()
			}
			if opts.Limit > 0 && done >= opts.Limit {
				report()
				return done, nil
			}
		}
	}
	report()
	return done, nil
}

// compileScan reuses rules.Compile for the $filter, then swaps in the
// scan's $select, the largest page size, and no ordering. Recipient is
// removed first: in rules.Compile it forces KQL search-mode, which the
// scan avoids by filtering recipients client-side (see ScanMessages).
func compileScan(rule models.SearchRule, folderID string) models.GraphQuery {
	r := rule
	r.Recipient = nil
	r.Folder = &folderID
	top := rules.MaxTop
	r.Top = &top
	r.MaxResults = nil
	noOrder := false
	r.OrderDesc = &noOrder

	q := rules.Compile(r)
	for i := range q.Params {
		if q.Params[i].Key == "$select" {
			q.Params[i].Value = ScanSelectFields
		}
	}
	return q
}

func scanTargets(ctx context.Context, client *graphx.Client, folders []models.MailFolder, rule models.SearchRule, opts ScanOptions) ([]scanTarget, error) {
	byID := make(map[string]models.MailFolder, len(folders))
	children := map[string][]string{}
	for _, f := range folders {
		byID[f.ID] = f
		if f.ParentFolderID != nil {
			children[*f.ParentFolderID] = append(children[*f.ParentFolderID], f.ID)
		}
	}

	var ids []string
	if rule.Folder != nil && *rule.Folder != "" {
		resolved, err := ResolveFolder(ctx, client, *rule.Folder, opts.Strict)
		if err != nil {
			return nil, err
		}
		if wellKnownFolders[strings.ToLower(resolved)] {
			if resolved, err = wellKnownFolderID(ctx, client, resolved); err != nil {
				return nil, err
			}
		}
		ids = []string{resolved}
		if opts.Recursive {
			ids = append(ids, descendantIDs(children, resolved)...)
		}
	} else {
		excluded := map[string]bool{}
		if !opts.AllFolders {
			for _, name := range excludedByDefault {
				id, err := wellKnownFolderID(ctx, client, name)
				var notFound *apperr.NotFoundError
				if errors.As(err, &notFound) {
					continue // mailbox has no such folder: nothing to exclude
				}
				if err != nil {
					return nil, err
				}
				excluded[id] = true
				for _, d := range descendantIDs(children, id) {
					excluded[d] = true
				}
			}
		}
		for _, f := range folders {
			if !excluded[f.ID] {
				ids = append(ids, f.ID)
			}
		}
	}

	targets := make([]scanTarget, 0, len(ids))
	for _, id := range ids {
		t := scanTarget{id: id, path: id}
		if f, ok := byID[id]; ok {
			if f.Path != nil {
				t.path = *f.Path
			}
			t.count = f.TotalItemCount
		}
		if t.count != nil && *t.count == 0 {
			continue
		}
		targets = append(targets, t)
	}
	return targets, nil
}

// descendantIDs walks the already-listed folder tree depth-first.
func descendantIDs(children map[string][]string, id string) []string {
	var out []string
	for _, c := range children[id] {
		out = append(out, c)
		out = append(out, descendantIDs(children, c)...)
	}
	return out
}

// wellKnownFolderID turns a well-known name ("inbox", "junkemail", …) into
// the folder's real ID so it can be matched against ListFolders output.
func wellKnownFolderID(ctx context.Context, client *graphx.Client, name string) (string, error) {
	url := graphx.MailFoldersURL(client.ResourceBase()) + "/" + name
	obj, err := client.GetJSON(ctx, url, graphx.SimpleParams(map[string]string{"$select": "id"}), nil)
	if err != nil {
		return "", err
	}
	id, _ := obj["id"].(string)
	if id == "" {
		return "", apperr.NewNotFoundError("找不到資料夾：%s", name)
	}
	return id, nil
}
```

- [ ] **Step 4: 跑測試**

Run: `go test -race ./internal/services/ && gofmt -l . && go vet ./...`
Expected: PASS。若 `TestScanMessages_SendsScanSelectTopAndNoOrderby` 找不到請求，印出 `stub.Requests` 的 URL 檢查 query 編碼（`$` 會被編為 `%24`，`req.URL.Query()` 會解碼回來）。

- [ ] **Step 5: Commit**

```bash
rtk git add internal/services/scan.go internal/services/scan_test.go
rtk git commit -m "feat(services): scan mailbox folders into MessageRecords

$CO_AUTHOR"
```

---

### Task 7: CLI 共用旗標與表格輸出

**Files:**
- Create: `internal/cli/scanflags.go`
- Create: `internal/cli/tabular.go`
- Test: `internal/cli/tabular_test.go`

**Interfaces:**
- Consumes: `services.ScanMessages`、`ScanOptions`、`ReadRecords`、`RecordFilter`、`ParseDateBound`（Task 3/5/6）；既有 `loadSettings`、`buildClient`、`interactiveByDefault`、`jsonFlag`、`emitSuccess`。
- Produces:
  - `type scanFlags struct{…}`；`(*scanFlags).register(cmd *cobra.Command, withInput bool)`、`validate(cmd *cobra.Command) error`、`forEachRecord(cmd *cobra.Command, fn func(models.MessageRecord) error) (int, error)`；欄位 `out string`
  - `tabularFormatFor(path string) (tabularFormat, error)`、`writeCSV(w io.Writer, headers []string, rows [][]string) error`、`writeTabularFile(path string, headers []string, rows [][]string, data any) error`、`emitFileSummary(command, path string, count, messages int)`、`fmtGraphTime(t *models.GraphTime) string`

- [ ] **Step 1: 寫失敗測試**

`internal/cli/tabular_test.go`：

```go
package cli

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

func TestTabularFormatFor(t *testing.T) {
	if f, err := tabularFormatFor("out/Contacts.CSV"); err != nil || f != formatCSV {
		t.Errorf("csv: %v %v", f, err)
	}
	if f, err := tabularFormatFor("x.json"); err != nil || f != formatJSON {
		t.Errorf("json: %v %v", f, err)
	}
	_, err := tabularFormatFor("x.txt")
	var usage *apperr.UsageError
	if !errors.As(err, &usage) {
		t.Errorf("txt should be UsageError, got %v", err)
	}
}

func TestWriteCSV_BOMHeaderAndQuoting(t *testing.T) {
	var buf bytes.Buffer
	if err := writeCSV(&buf, []string{"subject", "count"}, [][]string{{"報價, 第二版", "2"}}); err != nil {
		t.Fatal(err)
	}
	want := "\uFEFFsubject,count\n\"報價, 第二版\",2\n"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}

func TestFmtGraphTime(t *testing.T) {
	if fmtGraphTime(nil) != "" {
		t.Error("nil should format as empty")
	}
	g := models.NewGraphTime(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if got := fmtGraphTime(&g); got != "2026-01-02T03:04:05Z" {
		t.Errorf("got %q", got)
	}
}
```

- [ ] **Step 2: 確認失敗**

Run: `go test ./internal/cli/ 2>&1 | tail -5`
Expected: `undefined: tabularFormatFor`。

- [ ] **Step 3: 實作 `internal/cli/tabular.go`**

```go
package cli

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

type tabularFormat int

const (
	formatCSV tabularFormat = iota
	formatJSON
)

// utf8BOM makes Excel open UTF-8 CSV (CJK names/subjects) correctly.
const utf8BOM = "\uFEFF"

// tabularFormatFor picks contacts/subjects' --out format from the file
// extension (case-insensitive).
func tabularFormatFor(path string) (tabularFormat, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv":
		return formatCSV, nil
	case ".json":
		return formatJSON, nil
	}
	return 0, apperr.NewUsageError("--out 只支援 .csv 或 .json：%s", path)
}

func writeCSV(w io.Writer, headers []string, rows [][]string) error {
	if _, err := io.WriteString(w, utf8BOM); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(headers); err != nil {
		return err
	}
	return cw.WriteAll(rows) // WriteAll flushes and returns cw.Error()
}

func writeJSONArray(w io.Writer, data any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(data)
}

// writeTabularFile writes rows as CSV, or data as a JSON array, chosen by
// path's extension. Overwrites an existing file.
func writeTabularFile(path string, headers []string, rows [][]string, data any) error {
	format, err := tabularFormatFor(path)
	if err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return apperr.NewUsageError("無法建立輸出檔：%v", err)
	}
	if format == formatCSV {
		err = writeCSV(file, headers, rows)
	} else {
		err = writeJSONArray(file, data)
	}
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return apperr.NewUsageError("寫入輸出檔失敗：%v", err)
	}
	return nil
}

// outputSummary is the --json envelope data after writing --out.
type outputSummary struct {
	Path     string `json:"path"`
	Count    int    `json:"count"`
	Messages int    `json:"messages"`
}

func emitFileSummary(command, path string, count, messages int) {
	if jsonFlag {
		emitSuccess(command, outputSummary{Path: path, Count: count, Messages: messages}, &count)
		return
	}
	fmt.Printf("已輸出 %d 筆 → %s（處理 %d 封信）\n", count, path, messages)
}

// fmtGraphTime renders t exactly as its JSON form, without quotes; "" for
// nil.
func fmtGraphTime(t *models.GraphTime) string {
	if t == nil || t.IsZero() {
		return ""
	}
	b, err := t.MarshalJSON()
	if err != nil {
		return ""
	}
	return strings.Trim(string(b), `"`)
}
```

- [ ] **Step 4: 實作 `internal/cli/scanflags.go`**

```go
package cli

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

// scanFlags are the flags shared by export, contacts and subjects.
type scanFlags struct {
	from, to, subject, after, before string
	folder, domain, input, out       string
	recursive, lenient, allFolders   bool
	quiet                            bool
	limit                            int
}

// offlineIncompatible flags only make sense against Graph.
var offlineIncompatible = []string{"folder", "recursive", "lenient", "all-folders", "limit"}

func (f *scanFlags) register(cmd *cobra.Command, withInput bool) {
	fl := cmd.Flags()
	fl.StringVar(&f.from, "from", "", "寄件者 email（精確比對）")
	fl.StringVar(&f.to, "to", "", "收件人或副本 email（精確比對）")
	fl.StringVar(&f.subject, "subject", "", "主旨包含關鍵字")
	fl.StringVar(&f.after, "after", "", "收信日期下界 YYYY-MM-DD（含）")
	fl.StringVar(&f.before, "before", "", "收信日期上界 YYYY-MM-DD（不含）")
	fl.StringVar(&f.folder, "folder", "", "well-known 名稱、資料夾 ID 或路徑；未指定則掃全信箱")
	fl.BoolVar(&f.recursive, "recursive", false, "連同子／孫資料夾（需搭配 --folder）")
	fl.BoolVar(&f.lenient, "lenient", false, "資料夾同名衝突時取第一個（預設嚴格報錯）")
	fl.BoolVar(&f.allFolders, "all-folders", false, "全信箱掃描時也包含垃圾郵件與刪除的郵件")
	fl.StringVar(&f.domain, "domain", "", "寄件人／收件人／副本任一屬於此網域（如 acme.com）")
	fl.IntVar(&f.limit, "limit", 0, "最多處理幾封（0 為不限）")
	fl.StringVar(&f.out, "out", "", "輸出檔路徑（既有檔案會被覆寫）")
	fl.BoolVar(&f.quiet, "quiet", false, "不在 stderr 顯示進度")
	if withInput {
		fl.StringVar(&f.input, "input", "", "改讀 export 產出的 JSONL 離線彙整（不連 Graph）")
	}
}

// validate checks flag combinations before any Graph or file work.
func (f *scanFlags) validate(cmd *cobra.Command) error {
	if f.input != "" {
		for _, name := range offlineIncompatible {
			if cmd.Flags().Changed(name) {
				return apperr.NewUsageError("--input 不能與 --%s 併用。", name)
			}
		}
	}
	if f.recursive && f.folder == "" {
		return apperr.NewUsageError("--recursive 需搭配 --folder。")
	}
	if f.limit < 0 {
		return apperr.NewUsageError("--limit 不能為負數。")
	}
	_, _, err := f.dateBounds()
	return err
}

func (f *scanFlags) dateBounds() (*time.Time, *time.Time, error) {
	var after, before *time.Time
	var err error
	if f.after != "" {
		if after, err = services.ParseDateBound(f.after); err != nil {
			return nil, nil, err
		}
	}
	if f.before != "" {
		if before, err = services.ParseDateBound(f.before); err != nil {
			return nil, nil, err
		}
	}
	return after, before, nil
}

func (f *scanFlags) liveRule() models.SearchRule {
	rule := models.NewSearchRule()
	if f.from != "" {
		rule.Sender = &f.from
	}
	if f.to != "" {
		rule.Recipient = &f.to
	}
	if f.subject != "" {
		rule.SubjectContains = &f.subject
	}
	if f.folder != "" {
		rule.Folder = &f.folder
	}
	if f.after != "" || f.before != "" {
		dr := models.DateRange{}
		if f.after != "" {
			dr.After = &f.after
		}
		if f.before != "" {
			dr.Before = &f.before
		}
		rule.Received = &dr
	}
	return rule
}

// forEachRecord feeds each matching record to fn — from --input when set,
// else from a live Graph scan — and returns how many records fn received.
func (f *scanFlags) forEachRecord(cmd *cobra.Command, fn func(models.MessageRecord) error) (int, error) {
	if f.input != "" {
		return f.forEachInputRecord(fn)
	}
	settings, err := loadSettings()
	if err != nil {
		return 0, err
	}
	client, err := buildClient(settings, interactiveByDefault())
	if err != nil {
		return 0, err
	}
	opts := services.ScanOptions{
		Recursive:  f.recursive,
		Strict:     !f.lenient,
		AllFolders: f.allFolders,
		Domain:     f.domain,
		Limit:      f.limit,
	}
	if !f.quiet {
		opts.Progress = func(done, estimated int) {
			fmt.Fprintf(os.Stderr, "已讀取 %d／約 %d 封\n", done, estimated)
		}
	}
	return services.ScanMessages(cmd.Context(), client, f.liveRule(), opts, fn)
}

func (f *scanFlags) forEachInputRecord(fn func(models.MessageRecord) error) (int, error) {
	after, before, err := f.dateBounds()
	if err != nil {
		return 0, err
	}
	filter := services.RecordFilter{
		From: f.from, To: f.to, SubjectContains: f.subject, Domain: f.domain,
		After: after, Before: before,
	}
	file, err := os.Open(f.input)
	if err != nil {
		return 0, apperr.NewUsageError("無法讀取 --input：%v", err)
	}
	defer file.Close() //nolint:errcheck

	n := 0
	err = services.ReadRecords(file, func(rec models.MessageRecord) error {
		if !filter.Match(rec) {
			return nil
		}
		n++
		return fn(rec)
	})
	return n, err
}
```

- [ ] **Step 5: 跑測試**

Run: `go test -race ./internal/cli/ && gofmt -l . && go vet ./...`
Expected: PASS（`scanFlags` 尚未被呼叫，`go vet` 不會抱怨未使用的方法）。

- [ ] **Step 6: Commit**

```bash
rtk git add internal/cli/scanflags.go internal/cli/tabular.go internal/cli/tabular_test.go
rtk git commit -m "feat(cli): add shared scan flags and CSV/JSON file output

$CO_AUTHOR"
```

---

### Task 8: `export`／`contacts`／`subjects` 指令

**Files:**
- Create: `internal/cli/export.go`、`internal/cli/contacts.go`、`internal/cli/subjects.go`
- Modify: `internal/cli/root.go`（`root.AddCommand(...)`）
- Test: `internal/cli/scancmds_test.go`

**Interfaces:**
- Consumes: Task 7 全部；`services.NewContactsAggregator`、`NewSubjectsAggregator`（Task 4）；既有 `renderTable`、`emitFailure`、`emitSuccess`、`finalExitCode`、`newRootCmd`。
- Produces: 指令 `export`、`contacts`、`subjects`。

- [ ] **Step 1: 寫失敗測試**

`internal/cli/scancmds_test.go`（全部走 `--input`，不連 Graph）：

```go
package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleJSONL = `{"id":"m1","conversation_id":"c1","subject":"RE: 報價單","from":{"name":"Alice","address":"ALICE@acme.com"},"to":[{"name":"Bob","address":"bob@example.com"}],"cc":[],"received_date_time":"2026-01-02T03:04:05Z","folder":"Inbox"}
{"id":"m2","conversation_id":"c1","subject":"報價單","from":{"name":"Bob","address":"bob@example.com"},"to":[{"name":"Alice","address":"alice@acme.com"}],"cc":[{"name":"Carol","address":"carol@example.com"}],"received_date_time":"2026-01-01T00:00:00Z","folder":"Sent Items"}
`

// runCLI executes the root command in-process and returns the exit code,
// resetting the package-level flag state the real binary only sets once.
func runCLI(t *testing.T, args ...string) int {
	t.Helper()
	finalExitCode = int(ExitOK)
	jsonFlag = false
	configFlag = ""
	t.Cleanup(func() { jsonFlag = false; finalExitCode = int(ExitOK) })

	root := newRootCmd()
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		return int(ExitUsage)
	}
	return finalExitCode
}

func writeSample(t *testing.T) (dir, input string) {
	t.Helper()
	dir = t.TempDir()
	input = filepath.Join(dir, "mails.jsonl")
	if err := os.WriteFile(input, []byte(sampleJSONL), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, input
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestContacts_InputToCSV(t *testing.T) {
	dir, input := writeSample(t)
	out := filepath.Join(dir, "contacts.csv")
	if code := runCLI(t, "contacts", "--input", input, "--out", out); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	want := "\uFEFFaddress,name,from_count,to_count,cc_count,total,first_seen,last_seen\n" +
		"alice@acme.com,Alice,1,1,0,2,2026-01-01T00:00:00Z,2026-01-02T03:04:05Z\n" +
		"bob@example.com,Bob,1,1,0,2,2026-01-01T00:00:00Z,2026-01-02T03:04:05Z\n" +
		"carol@example.com,Carol,0,0,1,1,2026-01-01T00:00:00Z,2026-01-01T00:00:00Z\n"
	if got := readFile(t, out); got != want {
		t.Errorf("csv =\n%s\nwant\n%s", got, want)
	}
}

func TestContacts_InputFilterTo(t *testing.T) {
	dir, input := writeSample(t)
	out := filepath.Join(dir, "contacts.json")
	if code := runCLI(t, "contacts", "--input", input, "--to", "carol@example.com", "--out", out); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(readFile(t, out)), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 { // only m2: bob (from), alice (to), carol (cc)
		t.Fatalf("rows = %d: %v", len(rows), rows)
	}
	for _, r := range rows {
		if r["total"].(float64) != 1 {
			t.Errorf("row %v should have total 1", r)
		}
	}
}

func TestSubjects_InputToJSON(t *testing.T) {
	dir, input := writeSample(t)
	out := filepath.Join(dir, "subjects.json")
	if code := runCLI(t, "subjects", "--input", input, "--out", out); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(readFile(t, out)), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["subject"] != "報價單" || rows[0]["count"].(float64) != 2 ||
		rows[0]["first_seen"] != "2026-01-01T00:00:00Z" || rows[0]["last_seen"] != "2026-01-02T03:04:05Z" {
		t.Errorf("rows = %v", rows)
	}
}

func TestScanCommands_UsageErrors(t *testing.T) {
	dir, input := writeSample(t)
	cases := map[string][]string{
		"input with folder":         {"contacts", "--input", input, "--folder", "inbox"},
		"input with limit":          {"subjects", "--input", input, "--limit", "5"},
		"input with all-folders":    {"contacts", "--input", input, "--all-folders"},
		"recursive without folder":  {"contacts", "--input", input, "--recursive"},
		"bad out extension":         {"contacts", "--input", input, "--out", filepath.Join(dir, "x.txt")},
		"bad date":                  {"subjects", "--input", input, "--after", "2026/01/01"},
		"missing input file":        {"contacts", "--input", filepath.Join(dir, "nope.jsonl")},
		"export json without out":   {"export", "--json"},
		"export recursive no folder": {"export", "--recursive", "--out", filepath.Join(dir, "x.jsonl")},
	}
	for name, args := range cases {
		if code := runCLI(t, args...); code != int(ExitUsage) {
			t.Errorf("%s: exit = %d, want %d", name, code, ExitUsage)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "x.txt")); !os.IsNotExist(err) {
		t.Error("bad-extension run must not create the output file")
	}
}

func TestContacts_InputHumanTableToStdout(t *testing.T) {
	_, input := writeSample(t)
	r, w, _ := os.Pipe()
	orig := os.Stdout
	os.Stdout = w
	code := runCLI(t, "contacts", "--input", input)
	w.Close()
	os.Stdout = orig
	got, _ := io.ReadAll(r)
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if out := string(got); !strings.Contains(out, "alice@acme.com") || !strings.Contains(out, "address") {
		t.Errorf("table output = %q", out)
	}
}
```

- [ ] **Step 2: 確認失敗**

Run: `go test ./internal/cli/ -run 'Contacts|Subjects|ScanCommands' 2>&1 | tail -8`
Expected: FAIL（`unknown command "contacts"` → exit 2，各 case 斷言失敗）。

- [ ] **Step 3: 實作 `internal/cli/contacts.go`**

```go
package cli

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

var contactHeaders = []string{"address", "name", "from_count", "to_count", "cc_count", "total", "first_seen", "last_seen"}

func contactCells(rows []services.ContactRow) [][]string {
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{
			r.Address, r.Name,
			strconv.Itoa(r.FromCount), strconv.Itoa(r.ToCount), strconv.Itoa(r.CcCount), strconv.Itoa(r.Total),
			fmtGraphTime(r.FirstSeen), fmtGraphTime(r.LastSeen),
		})
	}
	return out
}

func newContactsCmd() *cobra.Command {
	var f scanFlags
	cmd := &cobra.Command{
		Use:   "contacts",
		Short: "彙整寄件人／收件人／副本地址與出現次數",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			agg := services.NewContactsAggregator()
			runAggregate(cmd, "contacts", &f, agg.Add, agg.Messages, func() ([]string, [][]string, any, int) {
				rows := agg.Rows()
				return contactHeaders, contactCells(rows), rows, len(rows)
			})
			return nil
		},
	}
	f.register(cmd, true)
	return cmd
}

// runAggregate is the shared flow of contacts/subjects: validate, feed
// every record to add, then write --out or print a table / envelope.
func runAggregate(cmd *cobra.Command, command string, f *scanFlags,
	add func(models.MessageRecord), messages func() int,
	render func() (headers []string, cells [][]string, data any, count int)) {

	if err := f.validate(cmd); err != nil {
		emitFailure(command, err)
		return
	}
	if f.out != "" {
		if _, err := tabularFormatFor(f.out); err != nil {
			emitFailure(command, err)
			return
		}
	}
	if _, err := f.forEachRecord(cmd, func(rec models.MessageRecord) error {
		add(rec)
		return nil
	}); err != nil {
		emitFailure(command, err)
		return
	}

	headers, cells, data, count := render()
	if f.out != "" {
		if err := writeTabularFile(f.out, headers, cells, data); err != nil {
			emitFailure(command, err)
			return
		}
		emitFileSummary(command, f.out, count, messages())
		return
	}
	emitSuccess(command, data, &count)
	if !jsonFlag {
		fmt.Print(renderTable(headers, cells))
	}
}
```

- [ ] **Step 4: 實作 `internal/cli/subjects.go`**

```go
package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

var subjectHeaders = []string{"subject", "count", "first_seen", "last_seen"}

func subjectCells(rows []services.SubjectRow) [][]string {
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{r.Subject, strconv.Itoa(r.Count), fmtGraphTime(r.FirstSeen), fmtGraphTime(r.LastSeen)})
	}
	return out
}

func newSubjectsCmd() *cobra.Command {
	var f scanFlags
	cmd := &cobra.Command{
		Use:   "subjects",
		Short: "依主旨（去除 RE:/FW: 等前綴）彙整信件數",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			agg := services.NewSubjectsAggregator()
			runAggregate(cmd, "subjects", &f, agg.Add, agg.Messages, func() ([]string, [][]string, any, int) {
				rows := agg.Rows()
				return subjectHeaders, subjectCells(rows), rows, len(rows)
			})
			return nil
		},
	}
	f.register(cmd, true)
	return cmd
}
```

- [ ] **Step 5: 實作 `internal/cli/export.go`**

```go
package cli

import (
	"bufio"
	"encoding/json"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

func newExportCmd() *cobra.Command {
	var f scanFlags
	cmd := &cobra.Command{
		Use:   "export",
		Short: "匯出信件精簡資料（JSONL，每封一行，含收件人／副本）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runExport(cmd, &f)
			return nil
		},
	}
	f.register(cmd, false)
	return cmd
}

func runExport(cmd *cobra.Command, f *scanFlags) {
	const command = "export"
	if err := f.validate(cmd); err != nil {
		emitFailure(command, err)
		return
	}
	if f.out == "" && jsonFlag {
		emitFailure(command, apperr.NewUsageError("未指定 --out 時 JSONL 直接寫到 stdout，不能同時使用 --json。"))
		return
	}

	var w io.Writer = os.Stdout
	if f.out != "" {
		file, err := os.Create(f.out)
		if err != nil {
			emitFailure(command, apperr.NewUsageError("無法建立輸出檔：%v", err))
			return
		}
		defer file.Close() //nolint:errcheck
		w = file
	}
	bw := bufio.NewWriter(w)
	enc := json.NewEncoder(bw)
	enc.SetEscapeHTML(false)

	n, err := f.forEachRecord(cmd, func(rec models.MessageRecord) error {
		if err := enc.Encode(rec); err != nil {
			return apperr.NewUsageError("寫入輸出失敗：%v", err)
		}
		return nil
	})
	// Flush even on failure: lines already written stay in the file.
	if ferr := bw.Flush(); err == nil && ferr != nil {
		err = apperr.NewUsageError("寫入輸出失敗：%v", ferr)
	}
	if err != nil {
		emitFailure(command, err)
		return
	}
	if f.out != "" {
		emitFileSummary(command, f.out, n, n)
	}
}
```

- [ ] **Step 6: 註冊指令**

`internal/cli/root.go` 的 `root.AddCommand(...)` 改為：

```go
	root.AddCommand(newWhoamiCmd(), newLoginCmd(), newLogoutCmd(), newFoldersCmd(), newSearchCmd(),
		newViewCmd(), newAttachmentsCmd(), newFetchCmd(), newServeCmd(),
		newExportCmd(), newContactsCmd(), newSubjectsCmd())
```

- [ ] **Step 7: 跑測試**

Run: `go test -race ./internal/cli/ && gofmt -l . && go vet ./...`
Expected: PASS。若 `TestContacts_InputToCSV` 只差排序或時間格式，以 spec §3.4／`GraphTime.MarshalJSON` 為準修正**實作**，不要改 spec 規則。

- [ ] **Step 8: 全套測試與 build**

Run: `go build ./... && go test -race ./... 2>&1 | tail -15`
Expected: 全部 `ok`。

- [ ] **Step 9: Commit**

```bash
rtk git add internal/cli/export.go internal/cli/contacts.go internal/cli/subjects.go internal/cli/root.go internal/cli/scancmds_test.go
rtk git commit -m "feat(cli): add export, contacts and subjects commands

$CO_AUTHOR"
```

---

### Task 9: 文件、denylist 與實機端對端驗證

**Files:**
- Modify: `README.md`（「特色」、「指令參考」、「與 Python 版的關係」）
- Modify: `CLAUDE.md`（「契約相容性」段落後）

- [ ] **Step 1: README「特色」**

在「**規則驅動搜尋**」那一條把「寄件者、主旨」改為「寄件者、收件人（To／Cc）、主旨」，並在該條之後新增：

```markdown
- **整箱匯出與彙整**：`export` 輸出每封信一行的 JSONL（含收件人／副本），`contacts`／`subjects` 直接產出地址統計與主旨統計（CSV／JSON），適合交給 AI Agent 分類整理。
```

- [ ] **Step 2: README「指令參考」**

在 code block 中 `o365mail search [--from] …` 那行的 `[--from]` 後插入 ` [--to]`；在 `o365mail fetch …` 那行之後插入：

```text
o365mail export   [--from] [--to] [--subject] [--after] [--before] [--folder VALUE] [--recursive] \
                  [--all-folders] [--domain D] [--limit N] [--out FILE.jsonl] [--quiet]
o365mail contacts [同 export 篩選旗標] [--input FILE.jsonl] [--out FILE.csv|.json]
o365mail subjects [同 export 篩選旗標] [--input FILE.jsonl] [--out FILE.csv|.json]
```

並在退出碼表格之前加一小節：

````markdown
### 整箱匯出與彙整（export／contacts／subjects）

未指定 `--folder` 時掃描全信箱，排除垃圾郵件與刪除的郵件（`--all-folders` 可納入）。`--to` 比對收件人或副本（掃描時由程式端完整比對，無筆數上限）；`--domain acme.com` 保留寄件人／收件人／副本任一屬於該網域的信。

```bash
# 一步：直接掃信箱
o365mail contacts --out contacts.csv

# 兩步：只掃一次信箱，再離線產出兩份報表
o365mail export --out mails.jsonl
o365mail contacts --input mails.jsonl --out contacts.csv
o365mail subjects --input mails.jsonl --out subjects.csv
```

- `export`：每行 `{"id","conversation_id","subject","from","to","cc","received_date_time","folder"}`。
- `contacts`：`address, name, from_count, to_count, cc_count, total, first_seen, last_seen`，依 `total` 降冪。
- `subjects`：去除 `RE:`／`FW:`／`回覆:`／`轉寄:` 等前綴後合併，`subject, count, first_seen, last_seen`，依 `count` 降冪。
- `.csv` 為 UTF-8 含 BOM（Excel 直接開啟）；進度訊息寫到 stderr（`--quiet` 關閉）。
- `--input` 模式不連 Graph，不可併用 `--folder`／`--recursive`／`--lenient`／`--all-folders`／`--limit`。
````

- [ ] **Step 3: README「與 Python 版的關係」**

在該節條列之後新增：

```markdown
Go 版專屬擴充（Python 版沒有）：

- `search --to`（規則欄位 `recipient`）：收件人或副本。Graph 不支援以 `$filter` 篩選收件人，因此改走 KQL 全文搜尋：最多 1000 筆、也會比對顯示名稱／別名；需要精準完整的結果請用 `export --to` 或 `contacts --to`。
- `export`／`contacts`／`subjects` 三個指令。
```

- [ ] **Step 4: CLAUDE.md**

在「## 契約相容性（最容易出錯）」整節之後新增：

```markdown
## Go 版專屬擴充

`SearchRule.Recipient`（`recipient`，對應 `search --to`）與 `export`／`contacts`／`subjects` 是 Python 版沒有的功能。Graph 拒絕 `toRecipients/any(...)` 的 `$filter`（`The query filter contains one or more invalid nodes.`，2026-12-07 實機確認），所以 `Recipient` 在 `rules.Compile` 一律觸發 KQL search-mode；`ScanMessages` 則在編譯前移除 `Recipient`、改由程式端比對。移植對照時忽略它們；`search` 的輸出欄位與 `rules.SelectFields` 仍須與 Python 版一致，掃描指令另用 `services.ScanSelectFields`。設計見 `docs/superpowers/specs/2026-12-07-export-contacts-subjects-design.md`。
```

- [ ] **Step 5: 全套檢查與 denylist**

```bash
cd "$REPO"  # repo 根目錄
go build ./... && go vet ./... && go test -race ./... 2>&1 | tail -15
gofmt -l .
rtk git add README.md CLAUDE.md
python3 -I dev/denylist-scan.py --mode tree; echo "denylist exit=$?"
```

Expected: 測試全 `ok`、gofmt 無輸出、`denylist exit=0`。

- [ ] **Step 6: 實機端對端（只印摘要）**

```bash
cd "$REPO"  # repo 根目錄
S=$SCRATCH
go build -o $S/o365mail-dev ./cmd/o365mail
$S/o365mail-dev export --limit 300 --out $S/mails.jsonl --json | jq -c '{ok, count, err: .error.code}'
wc -l < $S/mails.jsonl
$S/o365mail-dev contacts --input $S/mails.jsonl --out $S/contacts.csv --json | jq -c '{ok, count, messages: .data.messages}'
$S/o365mail-dev subjects --input $S/mails.jsonl --out $S/subjects.json --json | jq -c '{ok, count, messages: .data.messages}'
$S/o365mail-dev contacts --limit 50 --out $S/live.csv --quiet --json | jq -c '{ok, count, messages: .data.messages}'
head -c 3 $S/contacts.csv | xxd | head -1
jq -r 'map(.folder) | unique | length' -s $S/mails.jsonl
jq -r '[.[] | select(.folder | test("(?i)junk|deleted|垃圾|刪除"))] | length' -s $S/mails.jsonl
```

Expected：
- 每個 `ok:true`；export 的 `count` 等於 `wc -l`（≤ 300）；兩個 `--input` 的 `messages` 等於 export 的 `count`。
- `xxd` 第一行開頭為 `efbb bf`（BOM）。
- 最後一行為 `0`（預設排除垃圾郵件／刪除的郵件）。

- [ ] **Step 7: 清除實機暫存檔**

```bash
rm -f $SCRATCH/{o365mail-dev,mails.jsonl,contacts.csv,subjects.json,live.csv}
```

- [ ] **Step 8: Commit**

```bash
rtk git add README.md CLAUDE.md
rtk git commit -m "docs: document search --to and export/contacts/subjects

$CO_AUTHOR"
```
