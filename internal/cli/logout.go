package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/auth"
)

func newLogoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "清除本機 token cache",
		RunE: func(cmd *cobra.Command, args []string) error {
			runLogout(cmd)
			return nil
		},
	}
}

func runLogout(cmd *cobra.Command) {
	const command = "logout"

	settings, err := loadSettings()
	if err != nil {
		emitFailure(command, err)
		return
	}
	provider, err := buildProvider(settings, false)
	if err != nil {
		emitFailure(command, err)
		return
	}
	dc, ok := provider.(*auth.DeviceCodeProvider)
	if !ok {
		emitFailure(command, fmt.Errorf("目前僅支援 delegated 登出"))
		return
	}
	if err := dc.Logout(cmd.Context()); err != nil {
		emitFailure(command, err)
		return
	}

	emitSuccess(command, map[string]any{"status": "ok"}, nil)
	if !jsonFlag {
		fmt.Println("已登出")
	}
}
