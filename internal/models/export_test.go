package models

import (
	"encoding/json"
	"testing"
)

func TestMessageRecordFromGraph_MapsFieldsAndKeyOrder(t *testing.T) {
	obj := map[string]any{
		"id":             "m1",
		"conversationId": "c1",
		"subject":        "RE: 報價",
		"from":           map[string]any{"emailAddress": map[string]any{"name": "Alice", "address": "alice@acme.com"}},
		"toRecipients": []any{
			map[string]any{"emailAddress": map[string]any{"name": "Bob", "address": "bob@example.com"}},
		},
		"receivedDateTime": "2026-01-02T03:04:05.1234567Z",
	}
	rec, err := MessageRecordFromGraph(obj, "Inbox/Acme")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"m1","conversation_id":"c1","subject":"RE: 報價","from":{"name":"Alice","address":"alice@acme.com"},"to":[{"name":"Bob","address":"bob@example.com"}],"cc":[],"received_date_time":"2026-01-02T03:04:05.123456Z","folder":"Inbox/Acme"}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

func TestMessageRecordFromGraph_MissingFromIsNull(t *testing.T) {
	rec, err := MessageRecordFromGraph(map[string]any{"id": "m2"}, "Drafts")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rec)
	want := `{"id":"m2","conversation_id":null,"subject":null,"from":null,"to":[],"cc":[],"received_date_time":null,"folder":"Drafts"}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

func TestMessageRecord_JSONRoundTrip(t *testing.T) {
	line := `{"id":"m1","conversation_id":"c1","subject":"x","from":{"name":"A","address":"a@acme.com"},"to":[],"cc":[{"name":"B","address":"b@example.com"}],"received_date_time":"2026-01-02T03:04:05Z","folder":"Inbox"}`
	var rec MessageRecord
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rec)
	if string(b) != line {
		t.Errorf("got  %s\nwant %s", b, line)
	}
}
