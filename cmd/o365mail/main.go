// Command o365mail is a single executable providing human-readable and
// (--json) machine-readable access to a Microsoft Graph mailbox, plus an
// embedded REST API server (`o365mail serve`). See README.md and
// CLAUDE.md for the full command surface and design rationale.
package main

import (
	"os"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/cli"
)

// version/commit/date are injected at build time via -ldflags (see
// .goreleaser.yaml); "dev"/"none"/"unknown" are the values you get from a
// plain `go build` or `go run`.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	cli.SetBuildInfo(version, commit, date)
	os.Exit(cli.Execute())
}
