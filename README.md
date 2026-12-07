# o365-outlook-graph-go

透過 **Microsoft Graph** 存取企業 O365 信箱的單一執行檔工具，**僅針對驗證使用者本人的信箱**，提供搜尋、檢視、下載附件功能。

這是 [o365-outlook-graph](https://github.com/AmpereHu/o365-outlook-graph-public)（Python 版）的 **Go 原生重寫**：同一套命令、同一份設定檔、同一個 token cache，換成單一零依賴執行檔，Windows／macOS 下載即可執行，不需安裝 Python 或任何執行環境。

> **狀態**：核心功能（login/search/view/attachments/fetch/serve）皆已實作，並以實際 Microsoft Graph 帳號做過端對端驗證，逐項與 Python 版比對輸出（含 REST API 六個端點）。尚未發布正式 tag，目前需以 `go install` 或自行 `go build` 取得。

---

## 特色

- **零依賴單一執行檔**：`go build` 產物即完整功能，不需 Python、不需額外執行環境。
- **與 Python 版共用狀態**：同一份 `o365mail.toml`、同一個 `~/.o365mail/token_cache.bin`，兩邊可交替使用，只需登入一次。
- **規則驅動搜尋**：寄件者、收件人（To／Cc）、主旨、自由文字、日期區間、是否有附件、資料夾；CLI 旗標即時指定，或以 YAML／JSON 規則檔重複使用。
- **整箱匯出與彙整**：`export` 輸出每封信一行的 JSONL（含收件人／副本），`contacts`／`subjects` 直接產出地址統計與主旨統計（CSV／JSON），適合交給 AI Agent 分類整理。
- **委派最小權限**：預設 delegated `Mail.Read`（device-code），僅存取本人信箱。
- **內建 REST API**：`o365mail serve` 提供與 Python 版相同的 `/v1/*` 端點，供其他服務整合。

---

## 安裝

**方法一：`go install`（有 Go 工具鏈，最省事，本機編譯永遠不會觸發下方的檔案來源檢查）**

```bash
go install github.com/AmpereHu/o365-outlook-graph-go/cmd/o365mail@latest
```

**方法二：下載預編譯執行檔（見 [Releases](https://github.com/AmpereHu/o365-outlook-graph-go/releases)）**

macOS（Apple Silicon／Intel 通用單一執行檔）：

```bash
curl -fsSL -o o365mail.tar.gz \
  https://github.com/AmpereHu/o365-outlook-graph-go/releases/latest/download/o365mail_macOS_all.tar.gz
tar xzf o365mail.tar.gz
shasum -a 256 -c <(grep o365mail_macOS_all.tar.gz checksums.txt)   # 可選：校驗完整性
chmod +x o365mail && sudo mv o365mail /usr/local/bin/
```

Windows（PowerShell，用 `curl.exe`，見下方 SmartScreen 說明為何指定它而非 `Invoke-WebRequest`）：

```powershell
curl.exe -fsSL -o o365mail.zip https://github.com/AmpereHu/o365-outlook-graph-go/releases/latest/download/o365mail_windows_amd64.zip
Expand-Archive o365mail.zip -DestinationPath .
```

### macOS：Gatekeeper 攔截怎麼辦

Gatekeeper 只攔「帶 `com.apple.quarantine` 標記」的檔案，而該標記是瀏覽器／訊息 App 下載時才會加上的——**上面的 `curl` 指令不會觸發**，`go install` 本機編譯也不會，日常使用不會遇到攔截視窗。

若你是用瀏覽器下載 zip/tar.gz（而非上面的 `curl`），才需要下列其中一種方式：

```bash
xattr -d com.apple.quarantine ./o365mail      # 移除單一檔案的標記
# 或
xattr -cr ./o365mail                          # 清掉全部擴充屬性
```

不想用終端機的話：雙擊執行被擋 → **系統設定 → 隱私權與安全性 → 捲到底 → 「仍要打開」**（macOS 15 Sequoia 起舊版「右鍵→打開」的繞道已被移除，只剩這條路）。

### Windows：SmartScreen 提示怎麼辦

未簽章的 exe 首次執行會跳「Windows 已保護您的電腦」，這不代表檔案有問題，只代表沒有付費的程式碼簽署憑證：

- 對話框內選「**其他資訊**」→「**仍要執行**」，之後同一檔案不會再跳。
- 或用 PowerShell 移除下載標記（等同 macOS 的 `xattr -d`）：`Unblock-File -Path .\o365mail.exe`。
- **下載時用 `curl.exe`**（Windows 10+ 內建）：它不會設定「Mark of the Web」標記；`Invoke-WebRequest` 會，因此才觸發 SmartScreen——這也是上面安裝指令選 `curl.exe` 的原因。
- `go install`（方法一）同樣完全不會觸發此提示。

若防毒軟體對這種小型 Go 編譯的 CLI 誤判，可用 Release 頁附的 `checksums.txt` 自行校驗，或直接從原始碼 `go build`。

---

## 設定與認證

與 Python 版完全相同的設定機制：環境變數（prefix `O365MAIL_`）、`o365mail.toml`（可見檔，推薦）、`.env`（舊有相容路徑），優先序 **引數 > 環境變數 > `o365mail.toml` > `.env`**。

```bash
cp o365mail.example.toml o365mail.toml   # 填入 tenant_id / client_id
```

| 變數 | 說明 |
|---|---|
| `O365MAIL_AUTH_MODE` | `delegated`（預設）或 `app` |
| `O365MAIL_TENANT_ID` | Azure AD 目錄（租用戶）識別碼 |
| `O365MAIL_CLIENT_ID` | 應用程式（用戶端）識別碼 |
| `O365MAIL_CLIENT_SECRET` | app 模式用 |
| `O365MAIL_MAILBOX_USER` | app 模式信箱 UPN |
| `O365MAIL_API_KEY` | REST API 存取金鑰 |
| `O365MAIL_GRAPH_BASE` | 預設 `https://graph.microsoft.com/v1.0` |

Azure AD App 需委派 `Mail.Read` + admin consent，且「允許公用用戶端流程（device code）」= 是。

---

## 指令參考

```bash
o365mail login | logout | whoami
o365mail folders [--json]
o365mail search [--from] [--to] [--subject] [--text] [--attachment-name KW] \
                [--after] [--before] [--has-attachments/--no-attachments] \
                [--folder VALUE] [--recursive] [--lenient] \
                [--rules FILE] [--rule NAME] [--limit N] [--json]
o365mail view <message-id> [--html] [--json]
o365mail attachments list <message-id> [--json]
o365mail attachments download <message-id> [--att-id ID | --all] [--out DIR] [--include-inline]
o365mail fetch [<search 旗標，--to 除外>] [--out DIR] [--flat] [--include-inline] [--all-attachments]
o365mail export   [--from] [--to] [--subject] [--after] [--before] [--folder VALUE] [--recursive] \
                  [--all-folders] [--domain D] [--limit N] [--out FILE.jsonl] [--quiet]
o365mail contacts [同 export 篩選旗標] [--input FILE.jsonl] [--out FILE.csv|.json]
o365mail subjects [同 export 篩選旗標] [--input FILE.jsonl] [--out FILE.csv|.json]
o365mail serve [--host 127.0.0.1] [--port 5011]
```

單一執行檔、單一指令集：預設輸出人類可讀表格，加 `--json` 輸出結構化 JSON envelope（供腳本／agent 使用，穩定退出碼契約）：

```json
{ "ok": true, "command": "search", "data": [], "count": 0, "next_cursor": null, "warnings": [] }
{ "ok": false, "command": "view", "error": { "code": "NOT_FOUND", "message": "...", "details": {} } }
```

| 碼 | 名稱 | 意義 |
|---|---|---|
| 0 | OK | 成功 |
| 2 | USAGE | 參數錯誤 |
| 3 | AUTH | 驗證失敗／無快取 token |
| 4 | NOT_FOUND | 找不到信件／附件 |
| 5 | THROTTLED | 被 Graph 節流（429） |
| 6 | GRAPH | 其他 Graph API 錯誤 |
| 7 | NETWORK | 網路錯誤 |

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

### REST API（`o365mail serve`）

與 Python 版 FastAPI 服務相同的 `/v1/*` 端點與 `X-API-Key` 驗證，可直接取代 `uvicorn o365mail.api.app:app` 常駐服務，消費端零改動：

| 方法 | 路徑 | 說明 |
|---|---|---|
| GET | `/v1/messages` | 規則搜尋（query 參數） |
| POST | `/v1/messages/search` | body 為 `SearchRule` |
| POST | `/v1/messages/fetch` | 搜尋並回傳附件 ZIP |
| GET | `/v1/messages/{id}` | 信件詳細 |
| GET | `/v1/messages/{id}/attachments` | 附件列表 |
| GET | `/v1/messages/{id}/attachments/{att_id}/content` | 附件位元組 |

---

## 與 Python 版的關係

原始碼結構、業務邏輯、Graph 查詢語意皆以 [o365-outlook-graph](https://github.com/AmpereHu/o365-outlook-graph-public) 為準逐條移植。已知且刻意保留的行為差異：

- Human CLI 的 `--json` 輸出 agent envelope（Python 版的 human CLI 無 `--json`，需用 `o365mail-agent`）；本專案單一執行檔以 `--json` 旗標切換。
- 參數驗證失敗時回傳精簡的 `USAGE` 錯誤，不提供 Python 版 FastAPI 的 pydantic 驗證錯誤陣列。
- 不提供 `/docs`、`/openapi.json` 互動文件。

Go 版專屬擴充（Python 版沒有）：

- `search --to`（規則欄位 `recipient`）：收件人或副本。Graph 不支援以 `$filter` 篩選收件人，因此改走 KQL 全文搜尋：最多 1000 筆、也會比對顯示名稱／別名；需要精準完整的結果請用 `export --to` 或 `contacts --to`。
- `export`／`contacts`／`subjects` 三個指令。

---

## 開發

```bash
go build ./...
go test -race ./...
gofmt -l .
```

- 測試以自訂 `http.RoundTripper` mock Graph 回應（`internal/graphx/stubtransport.go`），罐裝 JSON 沿用 Python 版 `tests/data/`（置於 `internal/testdata/graph/`）。
- `internal/rules` 的 `rule_compiler` 對照測試是最高價值測試：驗證每個 `SearchRule` 編譯出的策略／參數／header 與 Python 版逐一對應。

---

## 安全

- `.env`、`o365mail.toml`、`~/.o365mail/`（token cache）皆 gitignored；cache 於 macOS／Linux 權限 `0600`。Windows 例外：僅受使用者 profile 目錄的 NTFS 預設 ACL 保護。
- 預設 delegated device-code（最小權限，僅本人信箱）。
- 測試資料一律用 `acme.com`／`example.com` 等假網域與假 GUID，不提交任何真實 email、租戶 ID 或內部代號。

---

## 授權

MIT License，詳見 [LICENSE](./LICENSE)。
