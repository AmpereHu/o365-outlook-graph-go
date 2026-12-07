package models

// MessageRecord is one line of `o365mail export`'s JSONL output and the
// unit consumed by contacts/subjects aggregation. Go-only extension (no
// Python counterpart). Field order is the JSONL key order; To/Cc are
// always non-nil so they serialize as `[]`, never `null`.
type MessageRecord struct {
	ID               string         `json:"id"`
	ConversationID   *string        `json:"conversation_id"`
	Subject          *string        `json:"subject"`
	From             *EmailAddress  `json:"from"`
	To               []EmailAddress `json:"to"`
	Cc               []EmailAddress `json:"cc"`
	ReceivedDateTime *GraphTime     `json:"received_date_time"`
	Folder           string         `json:"folder"`
}

// MessageRecordFromGraph builds a MessageRecord from a Graph message
// object selected with services.ScanSelectFields. folder is the folder's
// display path (or its ID when the path is unknown).
func MessageRecordFromGraph(obj map[string]any, folder string) (MessageRecord, error) {
	rec := MessageRecord{
		ID:             graphStr(obj["id"]),
		ConversationID: graphStrPtr(obj["conversationId"]),
		Subject:        graphStrPtr(obj["subject"]),
		To:             recipientsFromGraphAny(obj["toRecipients"]),
		Cc:             recipientsFromGraphAny(obj["ccRecipients"]),
		Folder:         folder,
	}
	if from, ok := obj["from"].(map[string]any); ok {
		rec.From = EmailAddressFromGraph(from)
	}
	if raw, ok := obj["receivedDateTime"].(string); ok && raw != "" {
		gt, err := parseGraphTimeString(raw)
		if err != nil {
			return MessageRecord{}, err
		}
		rec.ReceivedDateTime = &gt
	}
	return rec, nil
}
