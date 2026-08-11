package graphx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
)

const testBase = "https://graph.microsoft.com/v1.0"

// stubAuthProvider is a 1:1 port of conftest.py's StubAuthProvider: fixed
// token, records force-refresh calls.
type stubAuthProvider struct {
	token        string
	refreshCount int
}

func (p *stubAuthProvider) Token(_ context.Context, forceRefresh bool) (string, error) {
	if forceRefresh {
		p.refreshCount++
		p.token = "refreshed"
	}
	return p.token, nil
}

func (p *stubAuthProvider) ResourceBase() string { return "/me" }

// newTestClient builds a Client wired to stub, with sleep/rand injected as
// no-ops/zero, mirroring test_graph_client_retry.py's _client() helper —
// this is what keeps TestThrottledAfterMaxRetries fast instead of taking
// the real ~30s worst-case backoff.
func newTestClient(t *testing.T, stub *StubTransport, provider *stubAuthProvider) *Client {
	t.Helper()
	c := NewClient(provider, testBase, stub.Client())
	c.SetRetryTimingForTest(func(time.Duration) {}, func() float64 { return 0 })
	return c
}

func jsonBody(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestRetryOn429ThenSuccess is a port of
// test_graph_client_retry.py's test_retry_on_429_then_success.
func TestRetryOn429ThenSuccess(t *testing.T) {
	stub := NewStub()
	route := stub.On(http.MethodGet, "/me/messages")
	route.Respond(http.StatusTooManyRequests, nil, http.Header{"Retry-After": {"0"}})
	route.Respond(http.StatusOK, jsonBody(t, map[string]any{"value": []map[string]any{{"id": "AAA"}}}), nil)

	provider := &stubAuthProvider{token: "stub-token"}
	client := newTestClient(t, stub, provider)

	result, err := client.GetJSON(context.Background(), "/me/messages", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	value, _ := result["value"].([]any)
	if len(value) != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if route.CallCount() != 2 {
		t.Errorf("call count = %d, want 2", route.CallCount())
	}
}

// TestAuthTriggersForceRefresh is a port of
// test_graph_client_retry.py's test_401_triggers_force_refresh.
func TestAuthTriggersForceRefresh(t *testing.T) {
	stub := NewStub()
	route := stub.On(http.MethodGet, "/me/messages")
	route.Respond(http.StatusUnauthorized, nil, nil)
	route.Respond(http.StatusOK, jsonBody(t, map[string]any{"value": []any{}}), nil)

	provider := &stubAuthProvider{token: "stub-token"}
	client := newTestClient(t, stub, provider)

	if _, err := client.GetJSON(context.Background(), "/me/messages", nil, nil); err != nil {
		t.Fatal(err)
	}
	if provider.refreshCount != 1 {
		t.Errorf("refresh count = %d, want 1", provider.refreshCount)
	}
	if route.CallCount() != 2 {
		t.Errorf("call count = %d, want 2", route.CallCount())
	}
}

// TestNotFoundRaises is a port of test_graph_client_retry.py's
// test_404_raises_not_found.
func TestNotFoundRaises(t *testing.T) {
	stub := NewStub()
	stub.On(http.MethodGet, "/me/messages/bad").Respond(
		http.StatusNotFound, jsonBody(t, map[string]any{"error": map[string]any{"code": "ErrorItemNotFound"}}), nil)

	provider := &stubAuthProvider{token: "stub-token"}
	client := newTestClient(t, stub, provider)

	_, err := client.GetJSON(context.Background(), "/me/messages/bad", nil, nil)
	var notFound *apperr.NotFoundError
	if !errors.As(err, &notFound) {
		t.Fatalf("got %v, want *apperr.NotFoundError", err)
	}
}

// TestThrottledAfterMaxRetries is a port of test_graph_client_retry.py's
// test_throttled_after_max_retries.
func TestThrottledAfterMaxRetries(t *testing.T) {
	stub := NewStub()
	route := stub.On(http.MethodGet, "/me/messages")
	route.Respond(http.StatusTooManyRequests, nil, http.Header{"Retry-After": {"0"}})

	provider := &stubAuthProvider{token: "stub-token"}
	client := newTestClient(t, stub, provider)

	_, err := client.GetJSON(context.Background(), "/me/messages", nil, nil)
	var throttled *apperr.ThrottledError
	if !errors.As(err, &throttled) {
		t.Fatalf("got %v, want *apperr.ThrottledError", err)
	}
	if want := MaxRetries + 1; route.CallCount() != want {
		t.Errorf("call count = %d, want %d (1 initial + %d retries)", route.CallCount(), want, MaxRetries)
	}
}

// TestPaginateFollowsNextLink is a port of test_graph_client_retry.py's
// test_paginate_follows_next_link.
func TestPaginateFollowsNextLink(t *testing.T) {
	stub := NewStub()
	nextLink := testBase + "/me/messages?$skip=1"
	route := stub.On(http.MethodGet, "/me/messages")
	route.Respond(http.StatusOK, jsonBody(t, map[string]any{
		"value":           []any{map[string]any{"id": "A"}},
		"@odata.nextLink": nextLink,
	}), nil)
	route.Respond(http.StatusOK, jsonBody(t, map[string]any{"value": []any{map[string]any{"id": "B"}}}), nil)

	provider := &stubAuthProvider{token: "stub-token"}
	client := newTestClient(t, stub, provider)

	var ids []string
	for pr := range client.Paginate(context.Background(), "/me/messages", nil, nil, nil) {
		if pr.Err != nil {
			t.Fatal(pr.Err)
		}
		ids = append(ids, pr.Item["id"].(string))
	}
	if len(ids) != 2 || ids[0] != "A" || ids[1] != "B" {
		t.Errorf("ids = %v, want [A B]", ids)
	}
}

// TestPaginateRespectsMaxResults is a port of
// test_graph_client_retry.py's test_paginate_respects_max_results.
func TestPaginateRespectsMaxResults(t *testing.T) {
	stub := NewStub()
	stub.On(http.MethodGet, "/me/messages").Respond(http.StatusOK, jsonBody(t, map[string]any{
		"value": []any{
			map[string]any{"id": "A"},
			map[string]any{"id": "B"},
			map[string]any{"id": "C"},
		},
	}), nil)

	provider := &stubAuthProvider{token: "stub-token"}
	client := newTestClient(t, stub, provider)

	max := 2
	var ids []string
	for pr := range client.Paginate(context.Background(), "/me/messages", nil, nil, &max) {
		if pr.Err != nil {
			t.Fatal(pr.Err)
		}
		ids = append(ids, pr.Item["id"].(string))
	}
	if len(ids) != 2 || ids[0] != "A" || ids[1] != "B" {
		t.Errorf("ids = %v, want [A B]", ids)
	}
}

// TestGetBytesStreamsContent is a port of test_graph_client_retry.py's
// test_get_bytes_streams_content.
func TestGetBytesStreamsContent(t *testing.T) {
	stub := NewStub()
	stub.On(http.MethodGet, "/me/messages/AAA/attachments/att1/$value").Respond(http.StatusOK, []byte("PDFDATA"), nil)

	provider := &stubAuthProvider{token: "stub-token"}
	client := newTestClient(t, stub, provider)

	body, err := client.GetBytes(context.Background(), "/me/messages/AAA/attachments/att1/$value", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "PDFDATA" {
		t.Errorf("got %q, want PDFDATA", data)
	}
}
