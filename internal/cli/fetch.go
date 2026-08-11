package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

// fetchResultJSON controls the exact JSON shape of one fetch result,
// mirroring agent.py's fetch command's inline dict construction:
// {"message_id", "subject", "saved", "count"}.
type fetchResultJSON struct {
	MessageID string   `json:"message_id"`
	Subject   *string  `json:"subject"`
	Saved     []string `json:"saved"`
	Count     int      `json:"count"`
}

func newFetchCmd() *cobra.Command {
	var (
		from, subject, text, attachmentName string
		after, before, folder               string
		hasAttachments, noAttachments       bool
		recursive, lenient                  bool
		limit                               int
		rulesFile, ruleName                 string
		out                                 string
		flat, includeInline, allAttachments bool
	)

	cmd := &cobra.Command{
		Use:   "fetch",
		Short: "依條件搜尋郵件並下載其附件",
		RunE: func(cmd *cobra.Command, args []string) error {
			opts := searchOptions{RulesFile: rulesFile, RuleName: ruleName}
			if cmd.Flags().Changed("from") {
				opts.Sender = &from
			}
			if cmd.Flags().Changed("subject") {
				opts.Subject = &subject
			}
			if cmd.Flags().Changed("text") {
				opts.Text = &text
			}
			if cmd.Flags().Changed("attachment-name") {
				opts.AttachmentName = &attachmentName
			}
			if cmd.Flags().Changed("after") {
				opts.After = &after
			}
			if cmd.Flags().Changed("before") {
				opts.Before = &before
			}
			if cmd.Flags().Changed("folder") {
				opts.Folder = &folder
			}
			if cmd.Flags().Changed("limit") {
				opts.Limit = &limit
			}
			switch {
			case cmd.Flags().Changed("has-attachments"):
				v := true
				opts.HasAttachments = &v
			case cmd.Flags().Changed("no-attachments"):
				v := false
				opts.HasAttachments = &v
			}

			runFetch(cmd, opts, recursive, lenient, out, flat, includeInline, allAttachments)
			return nil
		},
	}

	cmd.Flags().StringVar(&from, "from", "", "寄件者 email（精確比對）")
	cmd.Flags().StringVar(&subject, "subject", "", "主旨包含關鍵字")
	cmd.Flags().StringVar(&text, "text", "", "自由文字／內文搜尋（觸發 search-mode）")
	cmd.Flags().StringVar(&attachmentName, "attachment-name", "", "附件檔名包含關鍵字（觸發 search-mode）")
	cmd.Flags().StringVar(&after, "after", "", "收信日期下界 YYYY-MM-DD（含）")
	cmd.Flags().StringVar(&before, "before", "", "收信日期上界 YYYY-MM-DD（不含）")
	cmd.Flags().BoolVar(&hasAttachments, "has-attachments", false, "只取有附件的信件")
	cmd.Flags().BoolVar(&noAttachments, "no-attachments", false, "只取無附件的信件")
	cmd.Flags().StringVar(&folder, "folder", "", "well-known 名稱、資料夾 ID 或路徑")
	cmd.Flags().BoolVar(&recursive, "recursive", false, "連同子／孫資料夾一併搜尋")
	cmd.Flags().BoolVar(&lenient, "lenient", false, "資料夾同名衝突時取第一個")
	cmd.Flags().IntVar(&limit, "limit", 0, "最多回傳幾筆")
	cmd.Flags().StringVar(&rulesFile, "rules", "", "規則檔路徑")
	cmd.Flags().StringVar(&ruleName, "rule", "", "規則檔內要套用的規則名稱")
	cmd.Flags().StringVar(&out, "out", "./downloads", "存檔根目錄")
	cmd.Flags().BoolVar(&flat, "flat", false, "全部附件存同一層（預設每封郵件一個子目錄）")
	cmd.Flags().BoolVar(&includeInline, "include-inline", false, "含內嵌附件")
	cmd.Flags().BoolVar(&allAttachments, "all-attachments", false, "下載符合郵件的全部附件（忽略 --attachment-name 篩選）")

	return cmd
}

func runFetch(cmd *cobra.Command, opts searchOptions, recursive, lenient bool, out string, flat, includeInline, allAttachments bool) {
	const command = "fetch"

	rule, err := ruleFromOptions(opts)
	if err != nil {
		emitFailure(command, err)
		return
	}
	settings, err := loadSettings()
	if err != nil {
		emitFailure(command, err)
		return
	}
	client, err := buildClient(settings, interactiveByDefault())
	if err != nil {
		emitFailure(command, err)
		return
	}

	nameContains := ""
	if !allAttachments && rule.AttachmentName != nil {
		nameContains = *rule.AttachmentName
	}

	results, err := services.FetchToDir(cmd.Context(), client, rule, out, !lenient, recursive, nameContains, includeInline, flat)
	if err != nil {
		emitFailure(command, err)
		return
	}

	data := make([]fetchResultJSON, 0, len(results))
	total := 0
	for _, r := range results {
		data = append(data, fetchResultJSON{
			MessageID: r.MessageID,
			Subject:   r.Subject,
			Saved:     r.Saved,
			Count:     len(r.Saved),
		})
		total += len(r.Saved)
	}

	emitSuccess(command, data, &total)
	if !jsonFlag {
		fmt.Print(fetchTable(results))
	}
}
