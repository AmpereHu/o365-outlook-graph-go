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
const utf8BOM = "\ufeff"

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
