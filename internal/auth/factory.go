package auth

import (
	"fmt"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/config"
)

// BuildProvider builds a Provider from settings, mirroring
// auth/factory.py's build_auth_provider.
func BuildProvider(settings config.Settings, allowInteractive bool, onPrompt PromptFunc) (Provider, error) {
	if settings.AuthMode == "app" {
		return NewClientCredentialsProvider(settings)
	}
	if settings.TokenCacheBackend == "keyring" {
		return nil, fmt.Errorf("keyring token cache 後端尚未實作；請使用 file。")
	}
	cachePath, err := DefaultCachePath()
	if err != nil {
		return nil, fmt.Errorf("resolve token cache path: %w", err)
	}
	cacheStore := NewFileCache(cachePath)
	return NewDeviceCodeProvider(settings.TenantID, settings.ClientID, cacheStore, allowInteractive, onPrompt)
}
