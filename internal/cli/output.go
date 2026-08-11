package cli

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// finalExitCode is set by emitFailure and read by Execute() after
// root.Execute() returns, since cobra's RunE only reports success/failure
// as a bool, not our richer ExitCode contract.
var finalExitCode = int(ExitOK)

// emitSuccess prints the JSON agent envelope when --json is set. Human-mode
// rendering (rich-table equivalents) is each command's own responsibility;
// this only handles the machine-readable path shared by every command.
func emitSuccess(command string, data any, count *int) {
	if !jsonFlag {
		return
	}
	env := models.NewSuccessEnvelope(command, data, count, nil)
	writeJSONEnvelope(env)
}

// emitFailure maps err to (ExitCode, ErrorBody), records the exit code for
// Execute() to return, and prints either a JSON error envelope (--json) or
// a short human-readable message to stderr. Mirrors cli/agent.py's _fail
// and human.py's implicit traceback-free error handling.
func emitFailure(command string, err error) {
	code, body := ErrorToExit(err)
	finalExitCode = int(code)
	if jsonFlag {
		writeJSONEnvelope(models.NewErrorEnvelope(command, body))
		return
	}
	fmt.Fprintf(os.Stderr, "錯誤：%s\n", body.Message)
}

func writeJSONEnvelope(env models.AgentEnvelope) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false) // match Python's model_dump_json (no HTML escaping)
	_ = enc.Encode(env)
}
