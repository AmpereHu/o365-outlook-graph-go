// Package httpapi provides the o365mail serve REST API — a Go-native
// replacement for `uvicorn o365mail.api.app:app`, exposing the same
// /v1/* endpoints with the same JSON contract so existing consumers can
// switch by only changing which binary they point at.
package httpapi

import (
	"net/http"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/auth"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/config"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/graphx"
)

// clientBuilder is swappable so tests can point handlers at a stub Graph
// server instead of real Settings/auth. Mirrors api/deps.py's get_client:
// fresh Settings + fresh delegated (never-interactive) auth provider +
// client on every call. App-only mode isn't wired up yet (see
// auth.BuildProvider — Phase 6).
var clientBuilder = defaultClientBuilder

func defaultClientBuilder() (*graphx.Client, error) {
	settings, err := config.Load(config.Settings{})
	if err != nil {
		return nil, err
	}
	provider, err := auth.BuildProvider(settings, false, nil)
	if err != nil {
		return nil, err
	}
	return graphx.NewClient(provider, settings.GraphBase, nil), nil
}

func buildRequestClient() (*graphx.Client, error) {
	return clientBuilder()
}

// NewHandler builds the full /v1/* handler, API-key-gated.
func NewHandler() http.Handler {
	mux := http.NewServeMux()
	registerRoutes(mux)
	return requireAPIKeyMiddleware(mux)
}

// NewServer builds an *http.Server bound to addr (e.g. "127.0.0.1:5011"),
// ready for ListenAndServe.
func NewServer(addr string) *http.Server {
	return &http.Server{Addr: addr, Handler: NewHandler()}
}
