package graphx

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/auth"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// MaxRetries is the maximum number of 429/503 retries. Mirrors
// graph/client.py's MAX_RETRIES.
const MaxRetries = 5

// MaxBackoff caps the exponential backoff delay in seconds. Mirrors
// graph/client.py's MAX_BACKOFF.
const MaxBackoff = 30.0

// Client is the sole HTTP boundary to Microsoft Graph; every service
// package goes through it. Mirrors graph/client.py's GraphClient.
type Client struct {
	auth       auth.Provider
	base       string
	httpClient *http.Client

	// Injection points for deterministic retry-backoff tests, mirroring
	// GraphClient's sleep/rand constructor params.
	sleep func(time.Duration)
	rand  func() float64
}

// NewClient builds a Client. graphBase is typically
// "https://graph.microsoft.com/v1.0" (settings.GraphBase); a trailing
// slash is stripped to match _full_url's string concatenation.
func NewClient(provider auth.Provider, graphBase string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{
		auth:       provider,
		base:       strings.TrimSuffix(graphBase, "/"),
		httpClient: httpClient,
		sleep:      time.Sleep,
		rand:       rand.Float64,
	}
}

// ResourceBase returns the current auth mode's resource path prefix
// ("/me" or "/users/{upn}"), mirroring GraphClient.resource_base.
func (c *Client) ResourceBase() string { return c.auth.ResourceBase() }

// SetRetryTimingForTest overrides the retry backoff's sleep/rand
// functions, mirroring GraphClient's sleep=lambda _s: None, rand=lambda:
// 0.0 test injection — for deterministic, fast tests only.
func (c *Client) SetRetryTimingForTest(sleep func(time.Duration), rand func() float64) {
	c.sleep = sleep
	c.rand = rand
}

// Request sends a single logical request, handling one 401-triggered
// forced token refresh and up to MaxRetries 429/503 retries with
// exponential backoff + jitter (honoring Retry-After when present).
// Mirrors GraphClient.request(). The caller owns closing resp.Body.
func (c *Client) Request(ctx context.Context, method, url string, params []models.QueryParam, headers map[string]string) (*http.Response, error) {
	attempt := 0
	refreshed := false

	for {
		token, err := c.auth.Token(ctx, false)
		if err != nil {
			return nil, err
		}

		req, err := http.NewRequestWithContext(ctx, method, c.fullURL(url), nil)
		if err != nil {
			return nil, fmt.Errorf("build request: %w", err)
		}
		applyQuery(req, params)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, &apperr.NetworkError{GraphError: apperr.GraphError{Message: err.Error(), Details: map[string]any{}}}
		}

		if resp.StatusCode == http.StatusUnauthorized && !refreshed {
			refreshed = true
			resp.Body.Close() //nolint:errcheck
			if _, err := c.auth.Token(ctx, true); err != nil {
				return nil, err
			}
			continue
		}

		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && attempt < MaxRetries {
			delay := c.backoff(attempt, apperr.ParseRetryAfter(resp))
			resp.Body.Close() //nolint:errcheck
			c.sleep(delay)
			attempt++
			continue
		}

		if resp.StatusCode >= 400 {
			return nil, apperr.ErrorFromResponse(resp) // consumes resp.Body
		}

		return resp, nil
	}
}

// GetJSON performs a GET and decodes the JSON body into a map, mirroring
// GraphClient.get_json. headers may be nil.
func (c *Client) GetJSON(ctx context.Context, url string, params []models.QueryParam, headers map[string]string) (map[string]any, error) {
	resp, err := c.Request(ctx, http.MethodGet, url, params, headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode JSON response: %w", err)
	}
	return out, nil
}

// PageResult is one item yielded by Paginate, mirroring
// GraphClient.paginate's per-item yield with an accompanying error slot
// (Go has no generator-with-exception equivalent, so errors are yielded
// alongside items instead — the loop should stop on the first non-nil
// Err).
type PageResult struct {
	Item map[string]any
	Err  error
}

// Paginate walks `value[]` pages following @odata.nextLink until
// exhausted or maxResults items have been yielded, mirroring
// GraphClient.paginate. headers are sent on every page request; params
// only on the first (nextLink already carries its own query string, and
// re-appending params would corrupt it — see graphx/query.go).
func (c *Client) Paginate(ctx context.Context, url string, params []models.QueryParam, headers map[string]string, maxResults *int) func(yield func(PageResult) bool) {
	return func(yield func(PageResult) bool) {
		count := 0
		nextURL := url
		nextParams := params

		for nextURL != "" {
			resp, err := c.Request(ctx, http.MethodGet, nextURL, nextParams, headers)
			if err != nil {
				yield(PageResult{Err: err})
				return
			}

			body, err := io.ReadAll(resp.Body)
			resp.Body.Close() //nolint:errcheck
			if err != nil {
				yield(PageResult{Err: fmt.Errorf("read response body: %w", err)})
				return
			}
			var page struct {
				Value    []map[string]any `json:"value"`
				NextLink string           `json:"@odata.nextLink"`
			}
			if err := json.Unmarshal(body, &page); err != nil {
				yield(PageResult{Err: fmt.Errorf("decode JSON response: %w", err)})
				return
			}

			for _, item := range page.Value {
				if !yield(PageResult{Item: item}) {
					return
				}
				count++
				if maxResults != nil && count >= *maxResults {
					return
				}
			}

			nextURL = page.NextLink
			nextParams = nil
		}
	}
}

// GetBytes performs a streaming GET, mirroring GraphClient.get_bytes. The
// caller owns closing the returned ReadCloser.
func (c *Client) GetBytes(ctx context.Context, url string, headers map[string]string) (io.ReadCloser, error) {
	resp, err := c.Request(ctx, http.MethodGet, url, nil, headers)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (c *Client) fullURL(url string) string {
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		return url
	}
	return c.base + url
}

func (c *Client) backoff(attempt int, retryAfter float64) time.Duration {
	var seconds float64
	if retryAfter > 0 {
		seconds = retryAfter
	} else {
		seconds = minFloat(pow2(attempt), MaxBackoff) + c.rand()*0.5
	}
	return time.Duration(seconds * float64(time.Second))
}

func pow2(attempt int) float64 {
	result := 1.0
	for range attempt {
		result *= 2
	}
	return result
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// applyQuery appends params to req.URL, preserving their order (see
// encodeQuery). A pre-existing RawQuery (e.g. url was an @odata.nextLink
// with its own query string) is left untouched when params is empty.
func applyQuery(req *http.Request, params []models.QueryParam) {
	if len(params) == 0 {
		return
	}
	req.URL.RawQuery = encodeQuery(params)
}
