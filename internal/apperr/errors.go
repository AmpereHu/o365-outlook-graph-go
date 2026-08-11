// Package apperr holds the Graph/auth error hierarchy, mirroring
// o365mail/graph/errors.py. It has zero internal dependencies so both
// internal/auth (raises AuthError when no cached token exists) and
// internal/graphx (classifies HTTP responses) can depend on it without
// creating an import cycle between those two packages.
package apperr

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// GraphError is the base for all Graph-related errors, mirroring
// graph/errors.py's GraphError.
type GraphError struct {
	Message string
	Details map[string]any
}

func (e *GraphError) Error() string { return e.Message }

// AuthError mirrors graph/errors.py's AuthError (401/403, or "no cached
// token" from the auth layer).
type AuthError struct{ GraphError }

// NotFoundError mirrors graph/errors.py's NotFoundError (404). Also reused
// for the non-Graph "not found" cases that map to the same ExitCode in
// Python via a bare KeyError (e.g. rules_io.py's select_rule, an unknown
// --att-id) — see cli/shared.py's exception_to_exit KeyError branch.
type NotFoundError struct{ GraphError }

// NewNotFoundError constructs a NotFoundError for use outside this
// package.
func NewNotFoundError(format string, args ...any) *NotFoundError {
	return &NotFoundError{GraphError{Message: fmt.Sprintf(format, args...), Details: map[string]any{}}}
}

// NetworkError mirrors graph/errors.py's NetworkError (transport failure).
type NetworkError struct{ GraphError }

// ThrottledError mirrors graph/errors.py's ThrottledError (429, retries
// exhausted).
type ThrottledError struct {
	GraphError
	RetryAfter float64
}

// GraphAPIError mirrors graph/errors.py's GraphAPIError (everything else).
type GraphAPIError struct {
	GraphError
	Status int
	Code   string
}

// UsageError signals a CLI/API argument validation failure, mirroring the
// ValueError / click.UsageError branch of cli/shared.py's
// exception_to_exit (mapped to ExitCode.USAGE).
type UsageError struct{ Message string }

func (e *UsageError) Error() string { return e.Message }

// NewUsageError builds a UsageError with a formatted message.
func NewUsageError(format string, args ...any) *UsageError {
	return &UsageError{Message: fmt.Sprintf(format, args...)}
}

// NewAmbiguousFolderError mirrors services/folders.py's
// AmbiguousFolderError(ValueError) — same USAGE/400 treatment as any other
// UsageError (see api/app.py's dedicated-but-identically-coded exception
// handler), so it's just a UsageError with a specific message shape rather
// than its own Go type; nothing downstream needs to distinguish it by
// type, only by the USAGE code it already carries.
func NewAmbiguousFolderError(name string, candidateIDs []string) *UsageError {
	return &UsageError{Message: fmt.Sprintf(
		"資料夾名稱「%s」在同一層有多個同名項目，無法明確解析；請改用 --folder <ID>。候選 ID：%s",
		name, strings.Join(candidateIDs, ", "),
	)}
}

func newAuthError(msg string, details map[string]any) *AuthError {
	return &AuthError{GraphError{Message: msg, Details: details}}
}

// NewAuthError constructs an AuthError for use outside this package (e.g.
// the auth providers, which raise it when no cached token is available).
func NewAuthError(msg string) *AuthError {
	return newAuthError(msg, map[string]any{})
}

// ErrorFromResponse classifies an *http.Response by status code and Graph
// error JSON, mirroring graph/errors.py's error_from_response. Consumes
// resp.Body.
func ErrorFromResponse(resp *http.Response) error {
	status := resp.StatusCode
	message := fmt.Sprintf("Graph error %d", status)
	code := ""

	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if len(body) > 0 {
		var parsed struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &parsed) == nil {
			if parsed.Error.Code != "" {
				code = parsed.Error.Code
			}
			if parsed.Error.Message != "" {
				message = parsed.Error.Message
			}
		}
	}

	details := map[string]any{}
	if code != "" {
		details["code"] = code
	}

	switch {
	case status == 401 || status == 403:
		return newAuthError(message, details)
	case status == 404:
		return &NotFoundError{GraphError{Message: message, Details: details}}
	case status == 429:
		return &ThrottledError{
			GraphError: GraphError{Message: message, Details: details},
			RetryAfter: ParseRetryAfter(resp),
		}
	default:
		return &GraphAPIError{
			GraphError: GraphError{Message: message, Details: details},
			Status:     status,
			Code:       code,
		}
	}
}

// ParseRetryAfter reads the Retry-After header in seconds; returns 0 when
// absent or unparsable, matching graph/errors.py's parse_retry_after.
func ParseRetryAfter(resp *http.Response) float64 {
	raw := resp.Header.Get("Retry-After")
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0
	}
	return v
}
