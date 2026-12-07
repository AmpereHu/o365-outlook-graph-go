package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

func newSearchCmd() *cobra.Command {
	var (
		from, to, subject, text, attachmentName string
		after, before, folder                   string
		hasAttachments, noAttachments           bool
		recursive, lenient                      bool
		limit                                   int
		rulesFile, ruleName                     string
	)

	cmd := &cobra.Command{
		Use:   "search",
		Short: "依規則搜尋信件",
		RunE: func(cmd *cobra.Command, args []string) error {
			opts := searchOptions{RulesFile: rulesFile, RuleName: ruleName}
			if cmd.Flags().Changed("from") {
				opts.Sender = &from
			}
			if cmd.Flags().Changed("to") {
				opts.Recipient = &to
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

			runSearch(cmd, opts, recursive, lenient)
			return nil
		},
	}

	cmd.Flags().StringVar(&from, "from", "", "寄件者 email（精確比對）")
	cmd.Flags().StringVar(&to, "to", "", "收件人或副本 email（KQL 搜尋：最多 1000 筆、亦比對顯示名稱；精確完整請用 export／contacts --to）")
	cmd.Flags().StringVar(&subject, "subject", "", "主旨包含關鍵字")
	cmd.Flags().StringVar(&text, "text", "", "自由文字／內文搜尋（觸發 search-mode）")
	cmd.Flags().StringVar(&attachmentName, "attachment-name", "", "附件檔名包含關鍵字（觸發 search-mode）")
	cmd.Flags().StringVar(&after, "after", "", "收信日期下界 YYYY-MM-DD（含）")
	cmd.Flags().StringVar(&before, "before", "", "收信日期上界 YYYY-MM-DD（不含）")
	cmd.Flags().BoolVar(&hasAttachments, "has-attachments", false, "只取有附件的信件")
	cmd.Flags().BoolVar(&noAttachments, "no-attachments", false, "只取無附件的信件")
	cmd.Flags().StringVar(&folder, "folder", "", "well-known 名稱、資料夾 ID 或路徑（如 收件匣/客戶/Acme）")
	cmd.Flags().BoolVar(&recursive, "recursive", false, "連同子／孫資料夾一併搜尋")
	cmd.Flags().BoolVar(&lenient, "lenient", false, "資料夾同名衝突時取第一個（預設嚴格報錯）")
	cmd.Flags().IntVar(&limit, "limit", 0, "最多回傳幾筆")
	cmd.Flags().StringVar(&rulesFile, "rules", "", "規則檔路徑（YAML/JSON/TOML）")
	cmd.Flags().StringVar(&ruleName, "rule", "", "規則檔內要套用的規則名稱")

	return cmd
}

func runSearch(cmd *cobra.Command, opts searchOptions, recursive, lenient bool) {
	const command = "search"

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

	results, err := services.SearchEmails(cmd.Context(), rule, client, !lenient, recursive)
	if err != nil {
		emitFailure(command, err)
		return
	}

	count := len(results)
	emitSuccess(command, results, &count)
	if !jsonFlag {
		fmt.Print(emailsTable(results))
	}
}
