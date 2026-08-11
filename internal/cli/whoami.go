package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
)

func newWhoamiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "顯示目前登入身分",
		RunE: func(cmd *cobra.Command, args []string) error {
			runWhoami(cmd)
			return nil
		},
	}
}

func runWhoami(cmd *cobra.Command) {
	const command = "whoami"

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
	data, err := client.GetJSON(cmd.Context(), client.ResourceBase(), graphx.SimpleParams(map[string]string{
		"$select": "displayName,mail,userPrincipalName",
	}), nil)
	if err != nil {
		emitFailure(command, err)
		return
	}

	emitSuccess(command, data, nil)
	if !jsonFlag {
		fmt.Printf("顯示名稱: %v\n信箱:     %v\nUPN:      %v\n", data["displayName"], data["mail"], data["userPrincipalName"])
	}
}
