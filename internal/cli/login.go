package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/auth"
)

func newLoginCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "以裝置碼流程登入並寫入 token cache",
		RunE: func(cmd *cobra.Command, args []string) error {
			runLogin(cmd)
			return nil
		},
	}
}

func runLogin(cmd *cobra.Command) {
	const command = "login"

	settings, err := loadSettings()
	if err != nil {
		emitFailure(command, err)
		return
	}
	// login always allows interaction regardless of --json — that's the
	// entire point of the command, matching human.py's login().
	provider, err := buildProvider(settings, true)
	if err != nil {
		emitFailure(command, err)
		return
	}
	dc, ok := provider.(*auth.DeviceCodeProvider)
	if !ok {
		emitFailure(command, fmt.Errorf("目前僅支援 delegated 登入"))
		return
	}
	if _, err := dc.Login(cmd.Context()); err != nil {
		emitFailure(command, err)
		return
	}

	emitSuccess(command, map[string]any{"status": "ok"}, nil)
	if !jsonFlag {
		fmt.Println("登入成功")
	}
}
