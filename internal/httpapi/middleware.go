package httpapi

import (
	"crypto/subtle"
	"net/http"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/config"
)

// apiKeySource is swappable so tests can inject a fixed key instead of
// reading real Settings.
var apiKeySource = defaultAPIKeySource

func defaultAPIKeySource() (string, error) {
	settings, err := config.Load(config.Settings{})
	if err != nil {
		return "", err
	}
	return settings.APIKey, nil
}

// requireAPIKeyMiddleware mirrors api/deps.py's require_api_key: compares
// the X-API-Key header against settings.api_key. Rejects (with the same
// message) whenever api_key isn't configured at all, matching Python's
// `if not settings.api_key or x_api_key != settings.api_key`. Settings
// are reloaded per-request rather than cached, mirroring get_settings()
// having no @lru_cache in the Python source — FastAPI actually re-runs it
// on every request too.
func requireAPIKeyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiKey, err := apiKeySource()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "GRAPH", err.Error())
			return
		}
		provided := r.Header.Get("X-API-Key")
		if apiKey == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(apiKey)) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "AUTH", "無效的 API key")
			return
		}
		next.ServeHTTP(w, r)
	})
}
