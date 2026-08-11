package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/services"
)

func registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/messages", handleListMessages)
	mux.HandleFunc("POST /v1/messages/search", handleSearchMessages)
	mux.HandleFunc("POST /v1/messages/fetch", handleFetchZip)
	mux.HandleFunc("GET /v1/messages/{message_id}", handleReadMessage)
	mux.HandleFunc("GET /v1/messages/{message_id}/attachments", handleReadAttachments)
	mux.HandleFunc("GET /v1/messages/{message_id}/attachments/{att_id}/content", handleAttachmentContent)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// queryBool mirrors FastAPI's `bool = False` query param default: absent
// or unparsable -> false (an invalid explicit value silently falling back
// to false, rather than FastAPI's 422, is a documented, low-stakes
// deviation — see README's "已知且可接受的分歧").
func queryBool(q url.Values, key string) bool {
	if !q.Has(key) {
		return false
	}
	v, err := strconv.ParseBool(q.Get(key))
	if err != nil {
		return false
	}
	return v
}

// GET /v1/messages — mirrors routes.py's list_messages: builds a
// SearchRule from query params (note the `from` alias for `sender`).
func handleListMessages(w http.ResponseWriter, r *http.Request) {
	client, err := buildRequestClient()
	if err != nil {
		writeErrorFromErr(w, err)
		return
	}

	q := r.URL.Query()
	rule := models.SearchRule{}
	if v := q.Get("from"); v != "" {
		rule.Sender = &v
	}
	if v := q.Get("subject"); v != "" {
		rule.SubjectContains = &v
	}
	if v := q.Get("text"); v != "" {
		rule.Text = &v
	}
	if v := q.Get("attachment_name"); v != "" {
		rule.AttachmentName = &v
	}
	after, before := q.Get("after"), q.Get("before")
	if after != "" || before != "" {
		dr := models.DateRange{}
		if after != "" {
			dr.After = &after
		}
		if before != "" {
			dr.Before = &before
		}
		rule.Received = &dr
	}
	if q.Has("has_attachments") {
		v, err := strconv.ParseBool(q.Get("has_attachments"))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "USAGE", "invalid has_attachments")
			return
		}
		rule.HasAttachments = &v
	}
	if v := q.Get("folder"); v != "" {
		rule.Folder = &v
	}
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "USAGE", "invalid limit")
			return
		}
		rule.MaxResults = &n
	}

	runSearchAndRespond(w, r, client, rule, queryBool(q, "recursive"), queryBool(q, "lenient"))
}

// POST /v1/messages/search — mirrors routes.py's search_messages: full
// SearchRule as the JSON body.
func handleSearchMessages(w http.ResponseWriter, r *http.Request) {
	client, err := buildRequestClient()
	if err != nil {
		writeErrorFromErr(w, err)
		return
	}
	var rule models.SearchRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		writeJSONError(w, http.StatusBadRequest, "USAGE", "無效的請求內容："+err.Error())
		return
	}
	q := r.URL.Query()
	runSearchAndRespond(w, r, client, rule, queryBool(q, "recursive"), queryBool(q, "lenient"))
}

func runSearchAndRespond(w http.ResponseWriter, r *http.Request, client *graphx.Client, rule models.SearchRule, recursive, lenient bool) {
	items, err := services.SearchEmails(r.Context(), rule, client, !lenient, recursive)
	if err != nil {
		writeErrorFromErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, MessagePage{Items: items, Count: len(items), NextCursor: nil})
}

// POST /v1/messages/fetch — mirrors routes.py's fetch_attachments_zip:
// builds a ZIP in memory ({safe_segment(message_id)}/{safe_filename(name)}
// per entry) and returns it as one chunk, exactly like the Python side's
// io.BytesIO + StreamingResponse(iter([buffer.getvalue()])) — despite the
// "streaming" name, Python doesn't actually stream this either.
func handleFetchZip(w http.ResponseWriter, r *http.Request) {
	client, err := buildRequestClient()
	if err != nil {
		writeErrorFromErr(w, err)
		return
	}
	var rule models.SearchRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		writeJSONError(w, http.StatusBadRequest, "USAGE", "無效的請求內容："+err.Error())
		return
	}

	q := r.URL.Query()
	recursive := queryBool(q, "recursive")
	lenient := queryBool(q, "lenient")
	includeInline := queryBool(q, "include_inline")
	allAttachments := queryBool(q, "all_attachments")

	nameContains := ""
	if !allAttachments && rule.AttachmentName != nil {
		nameContains = *rule.AttachmentName
	}

	targets, err := services.IterFetchTargets(r.Context(), client, rule, !lenient, recursive, nameContains, includeInline)
	if err != nil {
		writeErrorFromErr(w, err)
		return
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, t := range targets {
		data, err := services.ReadAttachmentBytes(r.Context(), client, t.Summary.ID, t.Attachment)
		if err != nil {
			writeErrorFromErr(w, err)
			return
		}
		name := t.Attachment.ID
		if t.Attachment.Name != nil && *t.Attachment.Name != "" {
			name = *t.Attachment.Name
		}
		arcname := services.SafeSegment(t.Summary.ID) + "/" + services.SafeFilename(name)
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: arcname, Method: zip.Deflate})
		if err != nil {
			writeErrorFromErr(w, err)
			return
		}
		if _, err := fw.Write(data); err != nil {
			writeErrorFromErr(w, err)
			return
		}
	}
	if err := zw.Close(); err != nil {
		writeErrorFromErr(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="attachments.zip"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

// GET /v1/messages/{message_id} — mirrors routes.py's read_message.
func handleReadMessage(w http.ResponseWriter, r *http.Request) {
	client, err := buildRequestClient()
	if err != nil {
		writeErrorFromErr(w, err)
		return
	}
	detail, err := services.GetMessage(r.Context(), client, r.PathValue("message_id"), false)
	if err != nil {
		writeErrorFromErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// GET /v1/messages/{message_id}/attachments — mirrors routes.py's
// read_attachments.
func handleReadAttachments(w http.ResponseWriter, r *http.Request) {
	client, err := buildRequestClient()
	if err != nil {
		writeErrorFromErr(w, err)
		return
	}
	metas, err := services.ListAttachments(r.Context(), client, r.PathValue("message_id"))
	if err != nil {
		writeErrorFromErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, metas)
}

// GET /v1/messages/{message_id}/attachments/{att_id}/content — mirrors
// routes.py's download_attachment_content.
func handleAttachmentContent(w http.ResponseWriter, r *http.Request) {
	client, err := buildRequestClient()
	if err != nil {
		writeErrorFromErr(w, err)
		return
	}
	url := graphx.AttachmentValueURL(client.ResourceBase(), r.PathValue("message_id"), r.PathValue("att_id"))
	body, err := client.GetBytes(r.Context(), url, nil)
	if err != nil {
		writeErrorFromErr(w, err)
		return
	}
	defer body.Close() //nolint:errcheck

	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, body)
}
