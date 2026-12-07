package cli

import (
	"fmt"
	"os"
	"path/filepath"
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
	fl.IntVar(&f.limit, "limit", 0, "最多處理幾封（0 為不限）（依資料夾順序，非最新 N 封）")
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
	if f.out != "" {
		dir := filepath.Dir(f.out)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return apperr.NewUsageError("--out 的上層目錄不存在：%s", dir)
		}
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
	run, err := f.recordSource(cmd)
	if err != nil {
		return 0, err
	}
	return run(fn)
}

// recordSource does the setup that can fail before any output exists
// (settings, auth client) and returns the function that performs the read.
func (f *scanFlags) recordSource(cmd *cobra.Command) (func(func(models.MessageRecord) error) (int, error), error) {
	if f.input != "" {
		return f.forEachInputRecord, nil
	}
	settings, err := loadSettings()
	if err != nil {
		return nil, err
	}
	client, err := buildClient(settings, interactiveByDefault())
	if err != nil {
		return nil, err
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
	return func(fn func(models.MessageRecord) error) (int, error) {
		return services.ScanMessages(cmd.Context(), client, f.liveRule(), opts, fn)
	}, nil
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
