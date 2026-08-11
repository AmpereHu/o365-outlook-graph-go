package graphx

import (
	"net/url"
	"strings"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/models"
)

// encodeQuery builds a query string preserving params' insertion order.
// Deliberately NOT url.Values.Encode(), which sorts by key name — Graph
// itself doesn't care about parameter order, but rule_compiler.py's
// specific insertion order ($select, $top, then $search|$filter, then
// $orderby) is what byte-level contract comparisons against the Python
// client (httpx preserves insertion order) key off of. Query-encoding
// byte-parity for non-ASCII values (Chinese folder/subject text) against
// httpx's exact escaping is flagged as unverified in CLAUDE.md query item
// #6 and revisited when Phase 5's golden contract tests are built.
func encodeQuery(params []models.QueryParam) string {
	if len(params) == 0 {
		return ""
	}
	var b strings.Builder
	for i, p := range params {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(p.Key))
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(p.Value))
	}
	return b.String()
}

// SimpleParams is a convenience constructor for the common case of a
// handful of unordered key/value query params (e.g. whoami's $select),
// where insertion order doesn't matter.
func SimpleParams(kv map[string]string) []models.QueryParam {
	if len(kv) == 0 {
		return nil
	}
	out := make([]models.QueryParam, 0, len(kv))
	for k, v := range kv {
		out = append(out, models.QueryParam{Key: k, Value: v})
	}
	return out
}
