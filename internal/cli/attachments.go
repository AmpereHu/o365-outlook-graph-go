package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

func newAttachmentsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "attachments",
		Short: "附件操作",
	}
	cmd.AddCommand(newAttachmentsListCmd(), newAttachmentsDownloadCmd())
	return cmd
}

func newAttachmentsListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list <message-id>",
		Short: "列出附件",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runAttachmentsList(cmd, args[0])
			return nil
		},
	}
}

func runAttachmentsList(cmd *cobra.Command, messageID string) {
	const command = "attachments.list"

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

	metas, err := services.ListAttachments(cmd.Context(), client, messageID)
	if err != nil {
		emitFailure(command, err)
		return
	}

	count := len(metas)
	emitSuccess(command, metas, &count)
	if !jsonFlag {
		fmt.Print(attachmentsTable(metas))
	}
}

func newAttachmentsDownloadCmd() *cobra.Command {
	var (
		attID         string
		all           bool
		out           string
		includeInline bool
	)
	cmd := &cobra.Command{
		Use:   "download <message-id>",
		Short: "下載附件（--all 或 --att-id）",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runAttachmentsDownload(cmd, args[0], attID, all, out, includeInline)
			return nil
		},
	}
	cmd.Flags().StringVar(&attID, "att-id", "", "附件 ID")
	cmd.Flags().BoolVar(&all, "all", false, "下載全部附件")
	cmd.Flags().StringVar(&out, "out", ".", "存檔目錄")
	cmd.Flags().BoolVar(&includeInline, "include-inline", false, "含內嵌附件")
	return cmd
}

func runAttachmentsDownload(cmd *cobra.Command, messageID, attID string, all bool, out string, includeInline bool) {
	const command = "attachments.download"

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

	var saved []string
	switch {
	case all:
		saved, err = services.DownloadAll(cmd.Context(), client, messageID, out, includeInline)
	case attID != "":
		var path string
		path, err = downloadByAttID(cmd, client, messageID, attID, out)
		if err == nil {
			saved = []string{path}
		}
	default:
		err = apperr.NewUsageError("需指定 --all 或 --att-id")
	}
	if err != nil {
		emitFailure(command, err)
		return
	}

	count := len(saved)
	emitSuccess(command, map[string]any{"saved": saved}, &count)
	if !jsonFlag {
		for _, p := range saved {
			fmt.Println(p)
		}
	}
}

// downloadByAttID mirrors human.py/agent.py's attachments_download's
// --att-id branch: list attachments, find the matching one, and error
// NOT_FOUND (mirroring Python's bare `raise KeyError(att_id)`) if absent.
func downloadByAttID(cmd *cobra.Command, client *graphx.Client, messageID, attID, out string) (string, error) {
	metas, err := services.ListAttachments(cmd.Context(), client, messageID)
	if err != nil {
		return "", err
	}
	for _, m := range metas {
		if m.ID == attID {
			return services.DownloadAttachment(cmd.Context(), client, messageID, m, out)
		}
	}
	return "", apperr.NewNotFoundError("%s", attID)
}
