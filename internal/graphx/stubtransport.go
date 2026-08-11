package graphx

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// StubTransport is graphx's respx equivalent: an http.RoundTripper double
// that lets tests declare canned responses per route (optionally a
// sequence, matching respx's side_effect=[...] list) without opening a
// real socket. It also records every request that passed through it so
// tests can assert on exact query encoding / headers, not just outcomes.
type StubTransport struct {
	mu       sync.Mutex
	routes   []*StubRoute
	Requests []*http.Request
}

// NewStub builds an empty StubTransport.
func NewStub() *StubTransport {
	return &StubTransport{}
}

// StubRoute is one registered method+URL-substring match with an ordered
// list of responses to return, one per call; the last response repeats
// for any call beyond the list's length (mirrors respx's default mock()
// behavior of returning the same response indefinitely once side_effect
// is exhausted... except respx actually raises StopIteration; here we
// repeat the last one instead, which is simpler and sufficient for the
// "always throttled" test case below).
type StubRoute struct {
	method    string
	urlSubstr string

	mu        sync.Mutex
	responses []stubResponse
	callCount int
}

type stubResponse struct {
	status int
	body   []byte
	header http.Header
}

// On registers a route matched by exact HTTP method and a substring of
// the full request URL (including query string).
func (s *StubTransport) On(method, urlSubstr string) *StubRoute {
	r := &StubRoute{method: method, urlSubstr: urlSubstr}
	s.mu.Lock()
	s.routes = append(s.routes, r)
	s.mu.Unlock()
	return r
}

// Respond appends a single canned response.
func (r *StubRoute) Respond(status int, body []byte, header http.Header) *StubRoute {
	r.mu.Lock()
	r.responses = append(r.responses, stubResponse{status: status, body: body, header: header})
	r.mu.Unlock()
	return r
}

// CallCount returns how many times this route has matched a request so
// far.
func (r *StubRoute) CallCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.callCount
}

// RoundTrip implements http.RoundTripper.
func (s *StubTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.Requests = append(s.Requests, req.Clone(req.Context()))
	var matched *StubRoute
	for _, r := range s.routes {
		if r.method == req.Method && strings.Contains(req.URL.String(), r.urlSubstr) {
			matched = r
			break
		}
	}
	s.mu.Unlock()

	if matched == nil {
		return nil, fmt.Errorf("stubtransport: no route registered for %s %s", req.Method, req.URL.String())
	}

	matched.mu.Lock()
	idx := matched.callCount
	if idx >= len(matched.responses) {
		idx = len(matched.responses) - 1
	}
	resp := matched.responses[idx]
	matched.callCount++
	matched.mu.Unlock()

	header := resp.header.Clone()
	if header == nil {
		header = http.Header{}
	}
	return &http.Response{
		StatusCode: resp.status,
		Header:     header,
		Body:       io.NopCloser(bytes.NewReader(resp.body)),
		Request:    req,
	}, nil
}

// Client returns an *http.Client using this transport.
func (s *StubTransport) Client() *http.Client {
	return &http.Client{Transport: s}
}
