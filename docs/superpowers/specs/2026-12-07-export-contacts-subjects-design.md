# 設計：`search --to` 與 `export`／`contacts`／`subjects`

- 日期：2026-12-07
- 狀態：已核可設計，實作中（2026-12-07 修訂：`--to` 改混合做法）
- 範圍：Go 版專屬擴充（Python 版無對應功能）

## 1. 背景與目標

讓 AI Agent 以本執行檔為工具，完成兩類工作：

1. 抓取信箱所有信件的收件人與寄件人，彙整後輸出成檔案。
2. 抓取信箱所有信件，依主旨分類主題後輸出成檔案。

現況缺口：

- 無法依收件人（To／Cc）搜尋。
- `search` 結果只有寄件人，沒有 To／Cc。
- 每頁 25 筆，全信箱掃描請求數過多。
- 只能輸出到 stdout。

分工原則：**執行檔負責匯出與確定性彙整（計數、去重、主旨正規化），Agent 只負責語意分類。**

## 2. 非目標

- 不新增 REST API 端點。
- 不改變 `search` 的輸出欄位（維持與 Python 版、REST API 契約一致）。
- `export` 系列不支援 `--text`、`--attachment-name`、`--has-attachments`、`--no-attachments`、`--rules`／`--rule`。
- 不排除使用者本人地址（Agent 自行處理）。
- 不輸出 `bodyPreview`。

## 3. CLI 契約

### 3.1 `search --to EMAIL`

- 語意：To **或** Cc 含此地址。
- 實作：Graph 拒絕 `toRecipients/any(...)` 的 `$filter`（2026-12-07 實機：`The query filter contains one or more invalid nodes.`），所以 `search --to` 一律走 search-mode KQL：最多 1000 筆、依寄送時間排序，比對 SMTP 地址／顯示名稱／別名（較寬鬆）。search-mode 下其他條件也轉 KQL（`--subject` 變成字詞比對），`--has-attachments`／`--no-attachments`／`is_read` 沿用既有 search-mode 行為不生效。
- 對應 `SearchRule.Recipient`，JSON／YAML／TOML 欄位名 `recipient`；規則檔與 `POST /v1/messages/search` body 皆可使用。
- `search` 輸出欄位不變。

### 3.2 共用篩選旗標（`export`／`contacts`／`subjects`）

| 旗標 | 語意 |
|---|---|
| `--from EMAIL` | 寄件人完整比對 |
| `--to EMAIL` | To 或 Cc 完整比對（程式端過濾，見 4.2） |
| `--subject KW` | 主旨包含 |
| `--after YYYY-MM-DD` | 收信日 ≥（UTC 00:00） |
| `--before YYYY-MM-DD` | 收信日 <（UTC 00:00） |
| `--folder VALUE` | 同 `search`（well-known 名稱、ID、路徑） |
| `--recursive` | 連同子資料夾；未給 `--folder` 時為 USAGE 錯誤 |
| `--lenient` | 同 `search` |
| `--all-folders` | 未指定 `--folder` 時，不排除垃圾郵件與刪除的郵件 |
| `--domain DOMAIN` | from／to／cc 任一地址以 `@DOMAIN` 結尾（不分大小寫），程式端過濾 |
| `--limit N` | 全部資料夾合計最多處理 N 封 |
| `--input FILE` | 僅 `contacts`／`subjects`：讀 `export` 產出的 JSONL，離線彙整 |
| `--out FILE` | 輸出檔（既有檔案直接覆寫；上層目錄須存在） |
| `--quiet` | 不輸出進度 |

### 3.3 `export`

每封信一行 JSON（JSONL），欄位順序固定：

```json
{"id":"…","conversation_id":"…","subject":"RE: 報價","from":{"name":"…","address":"…"},"to":[{"name":"…","address":"…"}],"cc":[],"received_date_time":"2026-01-02T03:04:05Z","folder":"收件匣/客戶/Acme"}
```

- `to`、`cc` 一律為陣列（無則 `[]`），`from` 無則 `null`。
- `received_date_time` 沿用 `GraphTime` 的 JSON 格式。
- `folder` 為完整路徑；查無路徑時退回資料夾 ID。
- 未給 `--out`：JSONL 寫到 stdout；此時 `--json` 為 USAGE 錯誤（兩者都佔用 stdout）。

### 3.4 `contacts`

每個地址一列：

| 欄位 | 定義 |
|---|---|
| `address` | 小寫化後的地址（去重鍵） |
| `name` | 出現次數最多的非空顯示名稱；同票取最近一次出現者 |
| `from_count` | 以寄件人身分出現的信件數 |
| `to_count` | 出現在 To 的信件數（同一封內重複只算一次） |
| `cc_count` | 出現在 Cc 的信件數（同上） |
| `total` | `from_count + to_count + cc_count` |
| `first_seen` | 出現過的信件中最早的 `received_date_time` |
| `last_seen` | 同上，最晚 |

- 地址為空者略過；無寄件人的信（如草稿）不計 from。
- 排序：`total` 降冪，再依 `address` 升冪。

### 3.5 `subjects`

每個正規化主旨一列：`subject, count, first_seen, last_seen`。

- 正規化：反覆移除開頭前綴 `^\s*(re|fw|fwd|回覆|回复|轉寄|转发|答覆|答复)\s*[:：]\s*`（不分大小寫），再將連續空白壓成一個並去頭尾空白。
- 空主旨顯示為 `(無主旨)`。
- 分組鍵為正規化後字串的小寫；顯示值取該組最近一封信的正規化主旨。
- 排序：`count` 降冪，再依分組鍵升冪。

### 3.6 輸出規則

- `--out` 副檔名決定格式：`.csv` → UTF-8 含 BOM、首列為欄位名；`.json` → JSON 陣列（物件鍵同欄位名，數字為整數）；`export` 的 `--out` 一律 JSONL，副檔名不限。`contacts`／`subjects` 用其他副檔名 → USAGE。
- `contacts`／`subjects` 未給 `--out`：人類表格；`--json` → envelope，`data` 為列陣列、`count` 為列數。
- 有 `--out` 且成功：人類模式印一行摘要；`--json` → envelope，`data` 為 `{"path":…,"count":<輸出列數>,"messages":<處理信件數>}`。
- 退出碼沿用既有契約（0／2／3／4／5／6／7）。

## 4. 資料流

### 4.1 `--to` 編譯（`rules.Compile`）

- `Recipient` 觸發 search-mode（與 `Text`／`BodyContains`／`AttachmentName` 同列），不產生任何 `$filter` 子句。
- KQL 加入 `(to:x OR cc:x)`，位置在 `from:` 之後、`subject:` 之前。
- `search` 的 `$select` 不變。

### 4.2 直接掃信箱（`services.ScanMessages`）

1. `ListFolders` 取得完整資料夾樹，建立 ID→路徑與父子關係。
2. 決定掃描清單：
   - 未給 `--folder`：全部資料夾；除非 `--all-folders`，排除 `junkemail`、`deleteditems`（以 `GET /mailFolders/{well-known}` 取 ID）及其所有子孫。
   - 有 `--folder`：`ResolveFolder`；`--recursive` 時含子孫。
   - `totalItemCount == 0` 的資料夾跳過。
3. 每個資料夾：`GET /mailFolders/{id}/messages`，`$select=id,conversationId,subject,from,toRecipients,ccRecipients,receivedDateTime`、`$top=1000`、`$filter` 取自 `rules.Compile`（`$select`／`$top` 覆寫）；編譯前先移除 `Recipient`，改在程式端以 `RecordFilter.To` 過濾，掃描一律維持 filter-mode（無 1000 筆上限、地址完整比對）。不送 `$orderby`。
4. 逐筆轉成 `MessageRecord` → `--to`／`--domain` 程式端過濾 → 交給 callback（export 寫一行；contacts／subjects 累加）。
5. `--limit` 為全域上限，達到即停止。
6. 進度寫 stderr：每 1000 封一行與結束時一行，格式 `已讀取 N／約 M 封`（N 為已讀取、過濾前的信件數；M 為掃描資料夾 `totalItemCount` 總和）；`--quiet` 關閉。
7. 429／503 由既有 client 重試與退避處理。

### 4.3 `--input` 離線彙整

- 逐行讀 JSONL，不建 Graph client、不需登入。
- 程式端篩選：`--from`（寄件地址相等，不分大小寫）、`--to`（To 或 Cc 地址相等）、`--subject`（包含，不分大小寫）、`--after`／`--before`（同 3.2 定義）、`--domain`。
- `--folder`、`--recursive`、`--lenient`、`--all-folders`、`--limit` 與 `--input` 併用 → USAGE。
- 格式錯誤的行 → USAGE 錯誤，訊息含行號。

## 5. 錯誤處理

- `export` 中途失敗：已寫出的行保留，回傳錯誤 envelope 與對應非 0 退出碼。
- `contacts`／`subjects` 中途失敗：不寫輸出檔。
- 開檔／寫檔失敗 → USAGE（路徑問題）。

## 6. 程式分層

| 檔案 | 職責 |
|---|---|
| `internal/models/rule.go` | `SearchRule.Recipient` |
| `internal/rules/compile.go`、`io.go` | `Recipient` 編譯；TOML 規則讀取 `recipient` |
| `internal/models/export.go` | `MessageRecord` 與 `MessageRecordFromGraph` |
| `internal/services/scan.go` | `ScanMessages`：資料夾清單、逐資料夾查詢、callback、進度 |
| `internal/services/aggregate.go` | 純函式：`ContactsAggregator`、`SubjectsAggregator`、`NormalizeSubject`、`RecordFilter` |
| `internal/services/records.go` | JSONL 讀取 |
| `internal/cli/scanflags.go` | 共用旗標與驗證 |
| `internal/cli/export.go`、`contacts.go`、`subjects.go` | 指令 |
| `internal/cli/tabular.go` | CSV（BOM）／JSON 陣列輸出 |

`services` 不 import `cli`／`httpapi`。

## 7. 測試（TDD）

- `rules/compile_test.go`：`--to` 單獨即 search-mode（KQL、ConsistencyLevel、無 `$filter`）、併 `--from`／`--subject`、併 `--text`。
- `rules/io_test.go`：TOML／YAML／JSON 規則讀 `recipient`。
- `services/aggregate_test.go`：計數、小寫化、顯示名稱選取、同封重複地址、無寄件人、主旨正規化表格（中英、全形冒號、多層、空主旨）、排序穩定。
- `services/scan_test.go`（stub transport）：資料夾樹、排除垃圾／刪除及子孫、`--all-folders`、空資料夾跳過、分頁 nextLink、`$select`／`$top` 斷言、`--limit` 跨資料夾、`--domain`。
- `services/records_test.go`：讀取、壞行行號。
- CLI：JSONL 輸出、CSV BOM 與標題、`.json`、不支援副檔名 → USAGE、`--input` 衝突旗標 → USAGE、`export --json` 無 `--out` → USAGE。
- 測試資料只用 `acme.com`／`example.com` 與合成 ID。
- 實機驗證（輸出檔放 repo 外，不提交）：
  1. 已完成：`toRecipients/any(...)` filter 被拒，KQL `(to:x OR cc:x)` 可用 → 採混合做法（使用者 2026-12-07 決定）。
  2. 完成後：端對端跑 `export` → `contacts --input` → `subjects --input`。

## 8. 文件

- README：指令參考新增三個指令與 `search --to`；「與 Python 版的關係」新增「Go 版專屬擴充」。
- CLAUDE.md：註明 `SearchRule.recipient` 與 export 系列為 Go 版專屬。

## 9. 風險

- **`any()` filter 已確認不可用**（見 3.1）。`search --to` 受 KQL 1000 筆上限與寬鬆比對限制；需要精準或完整結果時用 `export --to`／`contacts --to`（程式端過濾）。
- 大型信箱掃描耗時與節流：序列化請求、`$top=1000`、沿用重試機制。
