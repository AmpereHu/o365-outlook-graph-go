package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

func newFoldersCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "folders",
		Short: "列出所有信箱資料夾（含完整路徑與 ID）",
		RunE: func(cmd *cobra.Command, args []string) error {
			runFolders(cmd)
			return nil
		},
	}
}

func runFolders(cmd *cobra.Command) {
	const command = "folders"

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

	items, err := services.ListFolders(cmd.Context(), client)
	if err != nil {
		emitFailure(command, err)
		return
	}

	count := len(items)
	emitSuccess(command, items, &count)
	if !jsonFlag {
		fmt.Print(foldersTable(items))
	}
}
