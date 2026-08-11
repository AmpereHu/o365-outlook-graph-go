package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

func newViewCmd() *cobra.Command {
	var html bool
	cmd := &cobra.Command{
		Use:   "view <message-id>",
		Short: "檢視單封信件內容",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runView(cmd, args[0], html)
			return nil
		},
	}
	cmd.Flags().BoolVar(&html, "html", false, "要求 HTML 內文")
	return cmd
}

func runView(cmd *cobra.Command, messageID string, html bool) {
	const command = "view"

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

	detail, err := services.GetMessage(cmd.Context(), client, messageID, html)
	if err != nil {
		emitFailure(command, err)
		return
	}

	emitSuccess(command, detail, nil)
	if !jsonFlag {
		fmt.Print(messagePanel(detail))
	}
}
