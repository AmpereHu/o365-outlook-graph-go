// Package cli implements the o365mail command surface: a single binary
// where every command defaults to a human-readable rendering and switches
// to the agent JSON envelope contract when --json is passed. Mirrors
// o365mail/cli/{human,agent,shared}.py, merged into one interface per the
// project's decision to ship a single executable (see plan §5).
package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/config"
)

var (
	configFlag string
	jsonFlag   bool

	buildVersion = "dev"
	buildCommit  = "none"
	buildDate    = "unknown"
)

// SetBuildInfo records version metadata injected at build time (see
// cmd/o365mail/main.go and .goreleaser.yaml), surfaced via `o365mail
// --version`. Call before Execute().
func SetBuildInfo(version, commit, date string) {
	buildVersion, buildCommit, buildDate = version, commit, date
}

// Execute runs the CLI and returns the process exit code, mirroring the
// stable ExitCode contract in cli/exit_codes.py.
func Execute() int {
	root := newRootCmd()
	if err := root.Execute(); err != nil {
		// Reached only for cobra-level errors (unknown command/flag) that
		// happen before any command's RunE could call emitFailure itself.
		fmt.Fprintln(os.Stderr, err)
		return int(ExitUsage)
	}
	return finalExitCode
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "o365mail",
		Short:         "透過 Microsoft Graph 搜尋、檢視 O365 信件與下載附件。",
		Version:       fmt.Sprintf("%s (commit %s, built %s)", buildVersion, buildCommit, buildDate),
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if configFlag != "" {
				if err := config.SetConfigFile(configFlag); err != nil {
					return err
				}
			}
			return nil
		},
	}
	root.PersistentFlags().StringVar(&configFlag, "config", "",
		"設定檔路徑（TOML）。預設自動尋找工作目錄下的 o365mail.toml；也可用 O365MAIL_CONFIG_FILE 環境變數指定。")
	root.PersistentFlags().BoolVar(&jsonFlag, "json", false,
		"以結構化 JSON envelope 輸出（穩定退出碼契約，適合腳本／agent 使用）。")

	root.AddCommand(newWhoamiCmd(), newLoginCmd(), newLogoutCmd(), newFoldersCmd(), newSearchCmd(),
		newViewCmd(), newAttachmentsCmd(), newFetchCmd(), newServeCmd(),
		newExportCmd(), newContactsCmd(), newSubjectsCmd())
	return root
}
