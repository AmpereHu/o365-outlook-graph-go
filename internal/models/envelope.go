package models

// ErrorBody mirrors o365mail/models/envelope.py's ErrorBody.
type ErrorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details"`
}

// NewErrorBody builds an ErrorBody with a non-nil Details map, so it always
// serializes as `{}` rather than `null` (pydantic's default_factory=dict).
func NewErrorBody(code, message string) *ErrorBody {
	return &ErrorBody{Code: code, Message: message, Details: map[string]any{}}
}

// AgentEnvelope mirrors o365mail/models/envelope.py's AgentEnvelope. All
// fields are always present in the JSON output (no `omitempty`) to match
// pydantic's behavior of emitting `null` for unset Optional fields instead
// of omitting the key.
type AgentEnvelope struct {
	OK         bool       `json:"ok"`
	Command    string     `json:"command"`
	Data       any        `json:"data"`
	Count      *int       `json:"count"`
	NextCursor *string    `json:"next_cursor"`
	Warnings   []string   `json:"warnings"`
	Error      *ErrorBody `json:"error"`
}

// NewSuccessEnvelope builds an ok=true envelope. Warnings is always a
// non-nil empty slice (never nil) so it serializes as `[]`, not `null`.
func NewSuccessEnvelope(command string, data any, count *int, nextCursor *string) AgentEnvelope {
	return AgentEnvelope{
		OK:         true,
		Command:    command,
		Data:       data,
		Count:      count,
		NextCursor: nextCursor,
		Warnings:   []string{},
	}
}

// NewErrorEnvelope builds an ok=false envelope.
func NewErrorEnvelope(command string, errBody *ErrorBody) AgentEnvelope {
	return AgentEnvelope{
		OK:       false,
		Command:  command,
		Warnings: []string{},
		Error:    errBody,
	}
}
