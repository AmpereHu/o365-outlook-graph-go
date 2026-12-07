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

	// Settings and the Graph client come before os.Create so an auth/config
	// failure never truncates a previous --out file.
	run, err := f.recordSource(cmd)
	if err != nil {
		emitFailure(command, err)
		return
	}

	var w io.Writer = os.Stdout
	var file *os.File
	if f.out != "" {
		file, err = os.Create(f.out)
		if err != nil {
			emitFailure(command, apperr.NewUsageError("無法建立輸出檔：%v", err))
			return
		}
		w = file
	}
	bw := bufio.NewWriter(w)
	enc := json.NewEncoder(bw)
	enc.SetEscapeHTML(false)

	n, err := run(func(rec models.MessageRecord) error {
		if err := enc.Encode(rec); err != nil {
			return apperr.NewUsageError("寫入輸出失敗：%v", err)
		}
		return nil
	})
	// Flush even on failure: lines already written stay in the file.
	if ferr := bw.Flush(); err == nil && ferr != nil {
		err = apperr.NewUsageError("寫入輸出失敗：%v", ferr)
	}
	if file != nil {
		if cerr := file.Close(); err == nil && cerr != nil {
			err = apperr.NewUsageError("寫入輸出失敗：%v", cerr)
		}
	}
	if err != nil {
		emitFailure(command, err)
		return
	}
	if f.out != "" {
		emitFileSummary(command, f.out, n, n)
	}
}
