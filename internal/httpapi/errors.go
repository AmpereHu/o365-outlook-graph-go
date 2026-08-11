package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
)

// writeJSONError writes {"detail":{"code":...,"message":...}} — the
// `detail` wrapper mirrors FastAPI's default HTTPException(detail=...)
// rendering, which every hand-written exception handler in api/app.py
// also reproduces manually for consistency. Do not flatten this to a bare
// {"code":...} — that was a real mistake caught early in this port (see
// CLAUDE.md).
func writeJSONError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"detail": map[string]any{"code": code, "message": message},
	})
}

// writeErrorFromErr maps a service-layer error to an HTTP response,
// mirroring api/app.py's exception handlers exactly, including one
// asymmetry with the CLI's exit-code contract that is NOT a bug: Python's
// _STATUS_MAP only special-cases AuthError/NotFoundError/ThrottledError;
// NetworkError (unlike the CLI, which has a dedicated ExitCode.NETWORK)
// falls through to the generic 502 GRAPH branch here too, because
// api/app.py's own _STATUS_MAP has no NetworkError entry.
func writeErrorFromErr(w http.ResponseWriter, err error) {
	var usageErr *apperr.UsageError
	if errors.As(err, &usageErr) {
		writeJSONError(w, http.StatusBadRequest, "USAGE", usageErr.Message)
		return
	}
	var authErr *apperr.AuthError
	if errors.As(err, &authErr) {
		writeJSONError(w, http.StatusUnauthorized, "AUTH", authErr.Message)
		return
	}
	var notFoundErr *apperr.NotFoundError
	if errors.As(err, &notFoundErr) {
		writeJSONError(w, http.StatusNotFound, "NOT_FOUND", notFoundErr.Message)
		return
	}
	var throttledErr *apperr.ThrottledError
	if errors.As(err, &throttledErr) {
		writeJSONError(w, http.StatusTooManyRequests, "THROTTLED", throttledErr.Message)
		return
	}
	// GraphAPIError, NetworkError, or anything else unclassified: 502 GRAPH.
	writeJSONError(w, http.StatusBadGateway, "GRAPH", err.Error())
}
