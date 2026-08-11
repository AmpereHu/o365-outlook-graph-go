#!/usr/bin/env python3
"""掃描原始碼／diff 中疑似私有或機密的內容。

這是 pre-push hook（`dev/public-pre-push`）與 CI（`.github/workflows/ci.yml`
的 denylist job）**共用的唯一規則來源**——兩邊呼叫同一支腳本，避免規則漂移。

**跨 repo canonical**：本檔同時 vendored 於 `o365-outlook-graph-go` 與
`o365-outlook-graph-public`，兩份必須 **byte-identical**。canonical 是
`o365-outlook-graph-go/dev/denylist-scan.py`；改規則一律先改這裡，再原樣複製到
public repo。public 的 CI 會抓 canonical 的 raw 檔比對，不一致即 fail。
（兩個 repo 完全獨立、無 submodule，vendored + CI 比對是刻意選的耦合最小方案。）

刻意只用 stdlib：git hook 跑的是系統 `python3`，不保證有任何第三方套件，
缺套件而悄悄失效比沒有 hook 更糟。

用法：
    denylist-scan.py --mode tree                 # 掃所有 git-tracked 檔案（CI 用）
    denylist-scan.py --mode diff BASE LOCAL      # 掃某個 range 的新增行（hook 用）

命中任一規則即列出「檔案:行號: 規則描述」並以 exit 1 結束。
"""

from __future__ import annotations

import argparse
import base64
import hashlib
import re
import subprocess
import sys

# --- 允許清單 -------------------------------------------------------------

#: 文件／測試慣用的假網域。這些網域下的 email 不視為洩漏。
FAKE_DOMAINS = (
    "example.com",
    "example.org",
    "acme.com",
    "corp.com",
    "microsoft.com",
    "b.com",
    "x.com",
)

#: 文件慣用的假 GUID。這兩個之外的 GUID 一律視為可疑。
FAKE_GUIDS = frozenset(
    {
        "11111111-2222-3333-4444-555555555555",
        "66666666-7777-8888-9999-000000000000",
    }
)

#: 本腳本自身含有全部規則字串，掃自己必然全部命中，故排除。
#: 刻意只排除這一個檔案，不要擴大範圍。
SELF_EXCLUDE = "dev/denylist-scan.py"

GUID_RE = re.compile(
    r"[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"
)

#: 完整或**被截斷**的 GUID。Exchange ID 經 safe_segment 截斷後，內嵌 GUID 會少
#: 掉尾巴幾碼（36 碼只剩 34 碼，例如 `11111111-2222-3333-4444-5555555555`），
#: 完整 GUID regex 就抓不到了——但那仍足以識別信箱。故尾段放寬到 6 碼以上。
PARTIAL_GUID_RE = re.compile(
    r"[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{6,}"
)


def _is_known_fake(guid_like: str) -> bool:
    """判斷一段（可能被截斷的）GUID 是否為文件慣用假值。

    用前綴比對而非相等比對，才能認出截斷後的假 GUID；同時真實 GUID 的截斷版
    不會意外被當成假值放行。
    """
    return any(
        fake.startswith(guid_like) or guid_like.startswith(fake) for fake in FAKE_GUIDS
    )

# --- 規則 -----------------------------------------------------------------

RULES: list[tuple[str, re.Pattern[str]]] = [
    (
        "疑似真實 email（網域不在假域名清單內）",
        re.compile(
            r"[A-Za-z0-9._%+-]+@(?!("
            + "|".join(d.replace(".", r"\.") for d in FAKE_DOMAINS)
            + r")\b)[A-Za-z0-9.-]+\.[A-Za-z]{2,}"
        ),
    ),
    (
        "疑似真實 GUID（非文件慣用假值）",
        re.compile(
            r"(?!("
            + "|".join(g.replace("-", r"\-") for g in sorted(FAKE_GUIDS))
            + r")\b)"
            + GUID_RE.pattern
        ),
    ),
    ("殘留的獨立 MIS 字樣", re.compile(r"\bMIS\b")),
    ("Proprietary 授權字樣殘留（本專案為 MIT）", re.compile(r"Proprietary")),
]

# --- 公司／人名等識別字（以雜湊儲存）--------------------------------------
#
# 這些 token 刻意**不以明文存放**：本檔案本身是公開的，把「公司名／同事姓名／
# 內部報表代號」明文寫進公開 repo 的 denylist，等於直接洩漏這份清單原本要保護
# 的東西——任何人讀這個檔就知道作者任職何處、往來對象是誰、內部代號長什麼樣。
#
# 改存 sha256：無法從雜湊反推原字串，但掃描時仍能逐 token 比對，CI 也照樣擋得
# 住。代價是只能做「完整 token 比對」而非任意 regex，因此下面的 tokenize() 需
# 把數字尾碼（報表代號如 XXXX123 → XXXX）與 CJK n-gram 都一併展開再比對。
#
# 新增 token：python3 -c "import hashlib,sys;print(hashlib.sha256(sys.argv[1].encode()).hexdigest())" '<token>'
SENSITIVE_TOKEN_HASHES = frozenset(
    {
        "431524b4ab8a594d570e5e8a60571d4f7115b9994ce789cd167700c10a8c0ba8",
        "2e099f6238d868f09e72da11f7e1330431f640cc6b73d2d1b03844e3dd9f321a",
        "179d2b7192afc10c41d80941488116c6387d696f8f9618b07deb0e6a6e0bd4b9",
        "8cdb312ea2fbdd16b779f6df917f913c25ea47a87b3a52df050507a4d2a9575f",
        "98d38e63c65eb9793df23f52ab3b9645ee0a67a40ed632ddbc0c97f487b91a68",
        "d131ac0e4e1b3657141a86bcad3e7f20be41cfa416a1db4ad83f4bccc4ec7577",
        "aca3e77bbaf08b1207995975b2479acd2bfdd21222759db06ea112da7562168b",
        "b40bd3ef74196e50b1ede8ffe4025d1bfe51dbf2b0981596f88822ba385be84f",
        "7a6a61140900fbb8d6040ac34937c3c29a64fa44b994f71f72b86e82ea7aa57e",
        "be107d813aac30ec8c3f0aea78cfac6157dac9cc28e1299081cade918168df53",
        "de570c292e4708b0647dba333b24876b4366ccae6fb95a0ffa4d876b26de201a",
        "76bb4ae8659835a1abb9e231f98b4e898663b530cc4668cdab554044485699e3",
        "ac25e51b02c4647c7b4c9569bc2dab382a11cd20c76acbf4364e1c105c3d9a96",
        "5d1ddadaf5c6ce4f164e862efe5d182d444b344af17306c29458b7527d94d880",
    }
)

ASCII_TOKEN_RE = re.compile(r"[A-Za-z][A-Za-z0-9_.]*")
CJK_RUN_RE = re.compile(r"[㐀-鿿]+")


def tokenize(content: str) -> set[str]:
    """把一行拆成待比對的 token（全部小寫）。

    ASCII 部分取 `字母開頭` 的連續片段，並額外產生「去掉數字尾碼」的變體，
    這樣 `XXXX123`／`XXXX456` 這種同家族的代號只需登記一次字首即可涵蓋。
    CJK 沒有詞界，改對每段連續漢字取 2–4 字的 n-gram。
    """
    tokens: set[str] = set()

    for match in ASCII_TOKEN_RE.findall(content):
        lowered = match.lower()
        tokens.add(lowered)
        stripped = lowered.rstrip("0123456789")
        if stripped and stripped != lowered:
            tokens.add(stripped)

    for run in CJK_RUN_RE.findall(content):
        for size in (2, 3, 4):
            for i in range(len(run) - size + 1):
                tokens.add(run[i : i + size])

    return tokens

#: Exchange message／attachment ID。這類 ID 把信箱的 store GUID 編碼進 base64
#: payload，純文字 GUID regex 完全掃不到，是最容易漏掉的洩漏管道——單獨處理。
EXCHANGE_ID_RE = re.compile(r"AAMkAD[A-Za-z0-9+/=_-]{20,}")


def _decoded_guids(candidate: str) -> tuple[list[str], list[str]]:
    """把 Exchange ID 的 base64 解開，回傳（真實 GUID, 假 GUID）兩份清單。"""
    # base64url 變體 + 補足 padding，盡量讓解碼成功；解不開就當作無命中。
    normalized = candidate.replace("-", "+").replace("_", "/")
    normalized += "=" * (-len(normalized) % 4)
    try:
        raw = base64.b64decode(normalized, validate=False)
    except Exception:  # noqa: BLE001 - 解不開就不是我們要抓的東西
        return [], []
    text = raw.decode("latin-1", errors="ignore")
    found = PARTIAL_GUID_RE.findall(text)
    real = [g for g in found if not _is_known_fake(g)]
    fake = [g for g in found if _is_known_fake(g)]
    return real, fake


def scan_line(content: str) -> list[str]:
    """回傳這一行命中的所有規則描述。"""
    hits = [description for description, pattern in RULES if pattern.search(content)]

    if any(
        hashlib.sha256(token.encode("utf-8")).hexdigest() in SENSITIVE_TOKEN_HASHES
        for token in tokenize(content)
    ):
        hits.append(
            "命中公司／人名／內部代號的識別字清單"
            "（清單以雜湊儲存於 SENSITIVE_TOKEN_HASHES，故此處不顯示命中的字串）"
        )

    for candidate in EXCHANGE_ID_RE.findall(content):
        real, fake = _decoded_guids(candidate)
        if real:
            hits.append(
                f"Exchange ID 的 base64 內嵌真實信箱 GUID（{', '.join(real)}）"
                "——純文字 GUID 掃描抓不到這種"
            )
        elif not fake:
            # 解不出任何 GUID 就無法證明它是合成的，只能請人工確認。
            # 反之，內嵌 GUID 全是文件假值者屬「可證明的合成值」，直接放行，
            # 否則測試裡正當的合成 ID 會讓這條規則每次都誤報而被停用。
            hits.append(
                "疑似 Exchange message／attachment ID，且無法從中解出可辨識的假 GUID "
                "以證明其為合成值；若為真實 ID 會洩漏信箱身分，請改用合成值"
                "（Go 版範例：internal/services/fetch_test.go 的 syntheticMessageID）"
            )
    return hits


def _run(args: list[str]) -> str:
    return subprocess.run(args, capture_output=True, text=True, check=False).stdout


def scan_tree() -> list[tuple[str, int, str, str]]:
    """掃描所有 git-tracked 檔案的完整內容。"""
    hits: list[tuple[str, int, str, str]] = []
    for path in _run(["git", "ls-files"]).splitlines():
        if not path or path == SELF_EXCLUDE:
            continue
        try:
            with open(path, encoding="utf-8") as fh:
                lines = fh.readlines()
        except (OSError, UnicodeDecodeError):
            continue  # 二進位或讀不到的檔案略過
        for lineno, content in enumerate(lines, start=1):
            for description in scan_line(content):
                hits.append((path, lineno, description, content.strip()))
    return hits


def scan_diff(base: str, local: str) -> list[tuple[str, int, str, str]]:
    """只掃 base..local 之間的新增行。

    刻意不掃既有內容：避免舊 commit 裡當初判斷可接受的內容被重複攔下。
    """
    hits: list[tuple[str, int, str, str]] = []
    diff_text = _run(["git", "diff", "-U0", base, local])
    current_file = "?"
    current_line = 0
    for line in diff_text.splitlines():
        if line.startswith("+++ "):
            current_file = line[4:]
            if current_file.startswith("b/"):
                current_file = current_file[2:]
            continue
        if line.startswith("@@"):
            match = re.search(r"\+(\d+)", line)
            if match:
                current_line = int(match.group(1))
            continue
        if line.startswith("+") and not line.startswith("+++"):
            content = line[1:]
            if current_file != SELF_EXCLUDE:
                for description in scan_line(content):
                    hits.append((current_file, current_line, description, content.strip()))
            current_line += 1
    return hits


def report(hits: list[tuple[str, int, str, str]]) -> int:
    if not hits:
        return 0
    print("偵測到疑似私有／機密內容：\n", file=sys.stderr)
    for path, lineno, description, content in hits:
        print(f"  {path}:{lineno}: {description}", file=sys.stderr)
        print(f"    {content[:200]}", file=sys.stderr)
    print(
        "\n本 repo 為公開儲存庫。請確認上述內容不含真實 email／租戶 ID／GUID／"
        "公司代號／人名／信箱識別碼。\n若確定是誤判，請調整 dev/denylist-scan.py 的規則或假值清單。",
        file=sys.stderr,
    )
    return 1


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mode", choices=("tree", "diff"), required=True)
    parser.add_argument("range", nargs="*", help="diff 模式需要 BASE LOCAL")
    args = parser.parse_args()

    if args.mode == "tree":
        return report(scan_tree())

    if len(args.range) != 2:
        parser.error("diff 模式需要兩個引數：BASE LOCAL")
    return report(scan_diff(args.range[0], args.range[1]))


if __name__ == "__main__":
    sys.exit(main())
