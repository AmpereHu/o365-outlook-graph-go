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
