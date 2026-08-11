package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
)

// fakeProvider implements auth.Provider against a local httptest.Server
// standing in for Graph, so these tests never touch the network or real
// Settings.
type fakeProvider struct{}

func (fakeProvider) Token(context.Context, bool) (string, error) { return "fake-token", nil }
func (fakeProvider) ResourceBase() string                        { return "/me" }

const testAPIKey = "test-key"

// setupTestHandler wires clientBuilder/apiKeySource at fakeGraph and
// returns the API handler, mirroring how a real request would flow but
// with the Graph backend and API key both faked out.
func setupTestHandler(t *testing.T, fakeGraph *httptest.Server) http.Handler {
	t.Helper()
	origClientBuilder, origAPIKeySource := clientBuilder, apiKeySource
	t.Cleanup(func() {
		clientBuilder = origClientBuilder
		apiKeySource = origAPIKeySource
	})

	clientBuilder = func() (*graphx.Client, error) {
		return graphx.NewClient(fakeProvider{}, fakeGraph.URL, fakeGraph.Client()), nil
	}
	apiKeySource = func() (string, error) { return testAPIKey, nil }

	return NewHandler()
}

func TestRequireAPIKey_MissingOrWrong(t *testing.T) {
	fakeGraph := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("Graph should not be called when the API key check fails")
	}))
	defer fakeGraph.Close()
	handler := setupTestHandler(t, fakeGraph)

	for _, key := range []string{"", "wrong-key"} {
		req := httptest.NewRequest(http.MethodGet, "/v1/messages", nil)
		if key != "" {
			req.Header.Set("X-API-Key", key)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("key=%q: status = %d, want 401", key, rec.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		detail, _ := body["detail"].(map[string]any)
		if detail == nil {
			t.Fatalf("expected body wrapped in {\"detail\": ...}, got %s", rec.Body.String())
		}
		if detail["code"] != "AUTH" {
			t.Errorf("detail.code = %v, want AUTH", detail["code"])
		}
	}
}

func TestListMessages_ReturnsMessagePage(t *testing.T) {
	fakeGraph := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/me/messages" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":[{"id":"AAA","subject":"hi","hasAttachments":true,"isRead":false}]}`))
	}))
	defer fakeGraph.Close()
	handler := setupTestHandler(t, fakeGraph)

	req := httptest.NewRequest(http.MethodGet, "/v1/messages?from=a@b.com&limit=5", nil)
	req.Header.Set("X-API-Key", testAPIKey)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var page MessagePage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Count != 1 || len(page.Items) != 1 || page.Items[0].ID != "AAA" {
		t.Errorf("unexpected page: %+v", page)
	}
	if page.NextCursor != nil {
		t.Errorf("next_cursor should be nil, got %v", *page.NextCursor)
	}
}

func TestReadMessage_NotFound_Maps404(t *testing.T) {
	fakeGraph := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"ErrorItemNotFound","message":"not found"}}`))
	}))
	defer fakeGraph.Close()
	handler := setupTestHandler(t, fakeGraph)

	req := httptest.NewRequest(http.MethodGet, "/v1/messages/bad-id", nil)
	req.Header.Set("X-API-Key", testAPIKey)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404, body = %s", rec.Code, rec.Body.String())
	}
	var body map[string]map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["detail"]["code"] != "NOT_FOUND" {
		t.Errorf("detail.code = %v, want NOT_FOUND", body["detail"]["code"])
	}
}

// A 429/THROTTLED mapping test is deliberately not included here: the
// real Client.Request retry loop retries up to MaxRetries with real
// exponential backoff (~30s worst case) unless sleep/rand are injected,
// which graphx.NewClient doesn't expose a seam for yet. Phase 6 adds a
// StubTransport specifically to make that deterministic and fast; the
// 401/404 cases above already exercise writeErrorFromErr's dispatch for
// the codes that don't require surviving a real retry loop.

func TestFetchZip_BuildsArchiveWithSafeSegmentPaths(t *testing.T) {
	fakeGraph := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/me/messages":
			_, _ = w.Write([]byte(`{"value":[{"id":"AAA","subject":"hi","hasAttachments":true}]}`))
		case r.URL.Path == "/me/messages/AAA/attachments":
			_, _ = w.Write([]byte(`{"value":[{"id":"att1","name":"report.pdf","@odata.type":"#microsoft.graph.fileAttachment"}]}`))
		case r.URL.Path == "/me/messages/AAA/attachments/att1/$value":
			_, _ = w.Write([]byte("PDF-BYTES"))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer fakeGraph.Close()
	handler := setupTestHandler(t, fakeGraph)

	req := httptest.NewRequest(http.MethodPost, "/v1/messages/fetch", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("X-API-Key", testAPIKey)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/zip" {
		t.Errorf("Content-Type = %q, want application/zip", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="attachments.zip"` {
		t.Errorf("Content-Disposition = %q", cd)
	}

	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 1 {
		t.Fatalf("got %d files, want 1", len(zr.File))
	}
	if zr.File[0].Name != "AAA/report.pdf" {
		t.Errorf("zip entry name = %q, want AAA/report.pdf", zr.File[0].Name)
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(rc)
	if buf.String() != "PDF-BYTES" {
		t.Errorf("zip entry content = %q", buf.String())
	}
}
