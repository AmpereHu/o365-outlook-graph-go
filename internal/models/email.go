package models

// EmailAddress mirrors models/email.py's EmailAddress.
type EmailAddress struct {
	Name    *string `json:"name"`
	Address *string `json:"address"`
}

// EmailAddressFromGraph mirrors EmailAddress.from_graph: obj is either
// {"emailAddress": {...}} (the common case, e.g. the "from" field) or
// already the inner {"name":..., "address":...} object. Returns nil when
// obj is nil/empty, matching Python's `if not obj: return None`.
func EmailAddressFromGraph(obj map[string]any) *EmailAddress {
	if len(obj) == 0 {
		return nil
	}
	inner := obj
	if nested, ok := obj["emailAddress"].(map[string]any); ok {
		inner = nested
	}
	return &EmailAddress{
		Name:    graphStrPtr(inner["name"]),
		Address: graphStrPtr(inner["address"]),
	}
}

func recipientsFromGraph(items []any) []EmailAddress {
	out := make([]EmailAddress, 0, len(items))
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if addr := EmailAddressFromGraph(obj); addr != nil {
			out = append(out, *addr)
		}
	}
	return out
}

func recipientsFromGraphAny(v any) []EmailAddress {
	items, _ := v.([]any)
	return recipientsFromGraph(items)
}

func attachmentsFromGraphAny(v any) []AttachmentMeta {
	items, _ := v.([]any)
	out := make([]AttachmentMeta, 0, len(items))
	for _, item := range items {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, AttachmentMetaFromGraph(obj))
		}
	}
	return out
}

// EmailSummary mirrors models/email.py's EmailSummary — the shape used by
// search results. Field order matches the Python model.
type EmailSummary struct {
	ID               string        `json:"id"`
	Subject          *string       `json:"subject"`
	Sender           *EmailAddress `json:"sender"`
	ReceivedDateTime *GraphTime    `json:"received_date_time"`
	HasAttachments   bool          `json:"has_attachments"`
	IsRead           bool          `json:"is_read"`
	BodyPreview      *string       `json:"body_preview"`
	WebLink          *string       `json:"web_link"`
}

// EmailSummaryFromGraph mirrors EmailSummary.from_graph.
func EmailSummaryFromGraph(obj map[string]any) (EmailSummary, error) {
	summary := EmailSummary{
		ID:             graphStr(obj["id"]),
		Subject:        graphStrPtr(obj["subject"]),
		HasAttachments: graphBool(obj["hasAttachments"]),
		IsRead:         graphBool(obj["isRead"]),
		BodyPreview:    graphStrPtr(obj["bodyPreview"]),
		WebLink:        graphStrPtr(obj["webLink"]),
	}
	if from, ok := obj["from"].(map[string]any); ok {
		summary.Sender = EmailAddressFromGraph(from)
	}
	if raw, ok := obj["receivedDateTime"].(string); ok && raw != "" {
		gt, err := parseGraphTimeString(raw)
		if err != nil {
			return EmailSummary{}, err
		}
		summary.ReceivedDateTime = &gt
	}
	return summary, nil
}

// EmailDetail mirrors models/email.py's EmailDetail(EmailSummary): the
// embedded EmailSummary's json-tagged fields are promoted ahead of To/Cc/
// Bcc/BodyContentType/Body/Attachments, matching pydantic subclass field
// ordering (base fields first, then the subclass's own).
type EmailDetail struct {
	EmailSummary
	To              []EmailAddress   `json:"to"`
	Cc              []EmailAddress   `json:"cc"`
	Bcc             []EmailAddress   `json:"bcc"`
	BodyContentType *string          `json:"body_content_type"`
	Body            *string          `json:"body"`
	Attachments     []AttachmentMeta `json:"attachments"`
}

// EmailDetailFromGraph mirrors EmailDetail.from_graph.
func EmailDetailFromGraph(obj map[string]any) (EmailDetail, error) {
	summary, err := EmailSummaryFromGraph(obj)
	if err != nil {
		return EmailDetail{}, err
	}
	bodyObj, _ := obj["body"].(map[string]any)
	return EmailDetail{
		EmailSummary:    summary,
		To:              recipientsFromGraphAny(obj["toRecipients"]),
		Cc:              recipientsFromGraphAny(obj["ccRecipients"]),
		Bcc:             recipientsFromGraphAny(obj["bccRecipients"]),
		BodyContentType: graphStrPtr(bodyObj["contentType"]),
		Body:            graphStrPtr(bodyObj["content"]),
		Attachments:     attachmentsFromGraphAny(obj["attachments"]),
	}, nil
}
