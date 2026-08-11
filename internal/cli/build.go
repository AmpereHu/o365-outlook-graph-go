package cli

import (
	"fmt"
	"os"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/auth"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/config"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
)

// loadSettings resolves Settings from CLI flags/env/o365mail.toml/.env,
// mirroring every Python command's `Settings()` call. CLI-derived
// overrides (currently none beyond --config, which config.SetConfigFile
// already applied globally) go in the zero-value Settings{} here.
func loadSettings() (config.Settings, error) {
	return config.Load(config.Settings{})
}

// deviceCodePrompt prints the device-code flow's message to stderr,
// mirroring human.py's _device_code_prompt (a rich Panel there; a plain
// bordered block here since this repo has no rich-equivalent dependency).
func deviceCodePrompt(message string) {
	fmt.Fprintln(os.Stderr, "┌─ 裝置碼登入 ─────────────────────────────")
	fmt.Fprintln(os.Stderr, message)
	fmt.Fprintln(os.Stderr, "└──────────────────────────────────────────")
}

// buildProvider builds an auth.Provider from settings, mirroring
// cli/shared.py's build_provider (which delegates to auth/factory.py).
func buildProvider(settings config.Settings, allowInteractive bool) (auth.Provider, error) {
	return auth.BuildProvider(settings, allowInteractive, deviceCodePrompt)
}

// buildClient builds a graphx.Client from settings, mirroring
// cli/shared.py's build_client.
func buildClient(settings config.Settings, allowInteractive bool) (*graphx.Client, error) {
	provider, err := buildProvider(settings, allowInteractive)
	if err != nil {
		return nil, err
	}
	return graphx.NewClient(provider, settings.GraphBase, nil), nil
}

// interactiveByDefault decides whether a command may fall back to an
// interactive device-code prompt when no cached token exists. Mirrors the
// human CLI (allow_interactive=True) vs agent CLI (allow_interactive=False)
// split in the Python project; this single binary ties the same behavior
// to --json, since --json implies "unattended/scripted caller" just like
// the agent CLI's JSON contract did.
func interactiveByDefault() bool {
	return !jsonFlag
}
