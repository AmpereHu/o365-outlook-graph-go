package cli

import (
	"errors"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// ExitCode mirrors cli/exit_codes.py's ExitCode — a stable contract, do not
// renumber.
type ExitCode int

const (
	ExitOK        ExitCode = 0
	ExitUsage     ExitCode = 2
	ExitAuth      ExitCode = 3
	ExitNotFound  ExitCode = 4
	ExitThrottled ExitCode = 5
	ExitGraph     ExitCode = 6
	ExitNetwork   ExitCode = 7
)

// ErrorToExit maps an error to (ExitCode, ErrorBody), mirroring
// cli/shared.py's exception_to_exit. Order matters: check the most
// specific apperr type before falling back to a generic GRAPH error.
func ErrorToExit(err error) (ExitCode, *models.ErrorBody) {
	var usageErr *apperr.UsageError
	if errors.As(err, &usageErr) {
		return ExitUsage, models.NewErrorBody("USAGE", usageErr.Message)
	}

	var authErr *apperr.AuthError
	if errors.As(err, &authErr) {
		return ExitAuth, &models.ErrorBody{Code: "AUTH", Message: authErr.Message, Details: detailsOrEmpty(authErr.Details)}
	}

	var notFoundErr *apperr.NotFoundError
	if errors.As(err, &notFoundErr) {
		return ExitNotFound, &models.ErrorBody{Code: "NOT_FOUND", Message: notFoundErr.Message, Details: detailsOrEmpty(notFoundErr.Details)}
	}

	var throttledErr *apperr.ThrottledError
	if errors.As(err, &throttledErr) {
		return ExitThrottled, &models.ErrorBody{Code: "THROTTLED", Message: throttledErr.Message, Details: detailsOrEmpty(throttledErr.Details)}
	}

	var networkErr *apperr.NetworkError
	if errors.As(err, &networkErr) {
		return ExitNetwork, &models.ErrorBody{Code: "NETWORK", Message: networkErr.Message, Details: detailsOrEmpty(networkErr.Details)}
	}

	var graphAPIErr *apperr.GraphAPIError
	if errors.As(err, &graphAPIErr) {
		return ExitGraph, &models.ErrorBody{Code: "GRAPH", Message: graphAPIErr.Message, Details: detailsOrEmpty(graphAPIErr.Details)}
	}

	return ExitGraph, models.NewErrorBody("GRAPH", err.Error())
}

func detailsOrEmpty(d map[string]any) map[string]any {
	if d == nil {
		return map[string]any{}
	}
	return d
}
