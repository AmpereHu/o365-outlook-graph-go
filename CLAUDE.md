# CLAUDE.md

本檔提供給 Claude Code 及開發者，作為在本儲存庫工作時的指引。

## 專案概述

`o365-outlook-graph-go` 是 [o365-outlook-graph](https://github.com/AmpereHu/o365-outlook-graph-public)（Python 版）的 **Go 原生重寫**：完整 standalone，內含 MSAL device-code 認證 + Graph client，不依賴 Python。目標是單一零依賴執行檔，與 Python 版共用同一份 `o365mail.toml` 與同一個 `~/.o365mail/token_cache.bin`。

## 移植來源

一律以 [o365-outlook-graph](https://github.com/AmpereHu/o365-outlook-graph-public)（`src/o365mail/`）為對照來源。移植時逐檔對照：

- `services/rule_compiler.py` → `internal/rules/compile.go`（Graph 查詢語意唯一真相，`_filter_blocks_orderby()` 是最容易出錯的邏輯）
- `api/routes.py` → `internal/httpapi/routes.go`（HTTP 契約，注意 `from` query 別名、錯誤 body 的 `detail` 包裝）
- `auth/cache.py` → `internal/auth/cache.go`（token cache 讀寫語意）
- `graph/client.py` → `internal/graphx/client.go`（401/429/503 重試、退避、分頁、串流下載）
- `config.py` → `internal/config/config.go`（設定優先序、TOML section 映射、env 查找**不分大小寫**）

## 分層規則（與 Python 版同構，務必遵守）

```
cmd/o365mail          internal/cli/*        internal/httpapi/*     ← 介面（薄轉接層）
                              └──────────┬──────────┘
                                         ▼
                                internal/services/*                ← 業務邏輯
                              ┌──────────┴──────────┐
                              ▼                     ▼
                      internal/graphx/*      internal/models/*     ← Graph HTTP 客戶端 + 共用模型
                              ▼
                      internal/auth/*                              ← Provider 抽象（delegated/app-only）
```

- `internal/cli/*`、`internal/httpapi/*` → 可依賴 `internal/services/*`
- `internal/services/*` → 可依賴 `internal/graphx/*`、`internal/models/*`、`internal/auth/*`
- `internal/services/*`、`internal/models/*` → **絕不** import `internal/cli/*` 或 `internal/httpapi/*`
- `internal/services/*` 只依賴 `graphx.GraphAPI` **介面**（不是 `*graphx.Client`），測試才能注入 fake

## 已驗證的關鍵事實

**Token cache 格式相容、可共用**：MSAL Go（`github.com/AzureAD/microsoft-authentication-library-for-go` v1.8.0）與 Python `msal.SerializableTokenCache` 可共用同一個 `~/.o365mail/token_cache.bin`。已知且無害的差異：MSAL Go 寫回時會遺失 Python 專屬的裝飾性欄位 `Account.account_source`，新增的 RefreshToken entry 不含 `last_modification_time`——兩者皆已用 Python `acquire_token_silent()` 驗證確認不影響功能。手寫 OAuth 的退路方案因此不需要，MSAL Go 為最終方案。

**但兩邊的 cache key 格式不同，共用時同一帳號會累積多張 RefreshToken**：Python 的 RT key 含 target（`…-refreshtoken-{client}--{scopes}`），MSAL Go 不含（`…-refreshtoken-{client}`），AT key 的 scope 順序也不同，所以一邊寫入不會覆蓋另一邊。Python msal 會依 `last_modification_time` 由新到舊逐張嘗試；MSAL Go 則是在 Go map 上取第一個符合的（隨機）、失敗也不換。一旦其中一張失效（如 `AADSTS700082` 閒置 90 天），Go 的 silent 約半數失敗並跳出裝置碼登入（2026-12-06 實際踩到）。對策在 `internal/auth/cache.go`：`Replace` 每帳號只讓 MSAL 看到一張 RT（最新、未被拒），`DeviceCodeProvider.Token` 失敗就換下一張；`Export` 把沒給 MSAL 看的 RT 原樣寫回（帳號已移除者除外），並替本程序新取得的 RT 補上 `last_modification_time`。比照 Python，**失敗的 RT 不刪除**。回歸測試：`internal/auth/rtfallback_test.go`。

MSAL Go `AcquireSilentOption` **沒有 force-refresh 選項**（`WithSilentAccount`/`WithClaims`/`WithTenantID`/`WithAuthenticationScheme` 而已）。401 重試路徑改用「清空 cache 內 `AccessToken` map 後重跑 silent」達到強制刷新的效果。

`DeviceCodeResult`（`accesstokens.DeviceCodeResult` 的 alias）有現成 `.Message` 欄位可直接顯示給使用者，不需自組字串。

## 契約相容性（最容易出錯）

- **JSON 欄位一律不用 `omitempty`**：pydantic 所有欄位都輸出，`None` → `null`。`[]T` 建構時用 `make([]T, 0)`，否則 nil slice 序列化成 `null` 而非 `[]`。
- **時間精度**：pydantic 是微秒，Graph 常回 7 位小數；`internal/models/gtime.go` 的 `GraphTime` 要 `.Truncate(time.Microsecond)`。
- **Query 編碼不可用 `url.Values.Encode()`**（會依鍵名排序，httpx 保留插入順序）；自寫保序 encoder，參數順序照 `rule_compiler.py`：`$select → $top → ($search|$filter) → $orderby`。
- **API 錯誤 body 有 `detail` 包裝**：`{"detail":{"code":"AUTH","message":"..."}}`，不是裸的 `{"code":...}`。

## Go 版專屬擴充

`SearchRule.Recipient`（`recipient`，對應 `search --to`）與 `export`／`contacts`／`subjects` 是 Python 版沒有的功能。Graph 拒絕 `toRecipients/any(...)` 的 `$filter`（`The query filter contains one or more invalid nodes.`，2026-12-07 實機確認），所以 `Recipient` 在 `rules.Compile` 一律觸發 KQL search-mode；`ScanMessages` 則在編譯前移除 `Recipient`、改由程式端比對。移植對照時忽略它們；`search` 的輸出欄位與 `rules.SelectFields` 仍須與 Python 版一致，掃描指令另用 `services.ScanSelectFields`。設計見 `docs/superpowers/specs/2026-12-07-export-contacts-subjects-design.md`。

## 測試

```bash
go build ./...
go test -race ./...
gofmt -l .
```

- 用自訂 `http.RoundTripper`（`internal/graphx/stubtransport.go`）mock Graph，不用 `httptest.Server`——可斷言實際送出的 request（query 編碼、header），且支援多次回應序列，對應 respx 的 `side_effect`。
- 罐裝 JSON 沿用 Python 版 `tests/data/*.json`，複製到 `internal/testdata/graph/`，不做跨 repo 自動同步。
- `internal/rules/compile_test.go` 的表格驅動測試是最高價值測試：驗證每個 `SearchRule` 編譯出的策略／參數／header 與 Python 版逐一對應。

## 安全

- **不要在任何 commit、log、測試輸出中留下真實 email／租戶 ID／GUID／公司代號／資料夾路徑／人名。** 測試資料一律用 `acme.com`／`example.com` 假域名與 `11111111-2222-3333-4444-555555555555` 這類文件慣用假 GUID。
- **絕對不要貼上真實的 Graph message ID 或 attachment ID。** Exchange 把信箱的 store GUID 編碼進 base64 payload 裡，所以一個真實 ID 即使用純文字 GUID regex 掃過原始碼也掃不出東西，卻仍然洩漏信箱身分。需要長 ID 當測試輸入時，用 `internal/services/fetch_test.go` 的 `syntheticMessageID` 或比照其做法自行合成。
- 本 repo 是 public，沒有「去識別化」的中間步驟——寫入當下就要注意。
- `dev/public-pre-push` 是 push 前的最後防線（規則同 CI 的 denylist job）。**hook 不進版控**，clone 後需手動安裝一次：

  ```bash
  cp dev/public-pre-push .git/hooks/pre-push && chmod +x .git/hooks/pre-push
  ```

- **本 repo 的 `dev/denylist-scan.py` 與 `dev/public-pre-push` 是跨 repo canonical**，
  [`o365-outlook-graph-public`](https://github.com/AmpereHu/o365-outlook-graph-public) 的
  `dev/` 存有 byte-identical 的 vendored copy。**改了這兩支檔案就必須同步到 public**：

  ```bash
  cp dev/denylist-scan.py dev/public-pre-push ../o365-outlook-graph-public/dev/
  ```

  public 的 CI 會抓本 repo `main` 的 raw 檔比對，漂移即 fail——所以順序是**先 push 本 repo，
  再 push public**，否則 public 的 CI 會拿到舊的 canonical 而誤判。
