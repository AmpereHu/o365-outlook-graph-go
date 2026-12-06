package auth

import (
	"context"
	"fmt"
	"sync"

	"github.com/AzureAD/microsoft-authentication-library-for-go/apps/public"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
)

// scopes is the minimal delegated permission: read the signed-in user's own
// mail. Mirrors auth/device_code.py's SCOPES.
var scopes = []string{"Mail.Read"}

// PromptFunc is called with the device code flow's user-facing message
// (verification URL + code) so the CLI layer can render it. Mirrors
// device_code.py's PromptCallback / on_prompt.
type PromptFunc func(message string)

// DeviceCodeProvider implements Provider via MSAL Go's device code flow.
// Mirrors auth/device_code.py's DeviceCodeAuthProvider.
type DeviceCodeProvider struct {
	// mu serializes Token: the cache's refresh-token rejection state is
	// per call, and serve calls Token from concurrent requests.
	mu sync.Mutex

	app              public.Client
	cacheStore       *FileCache
	allowInteractive bool
	onPrompt         PromptFunc
}

// NewDeviceCodeProvider builds a DeviceCodeProvider backed by cacheStore.
// authority is built from tenantID exactly like device_code.py:
// "https://login.microsoftonline.com/{tenant_id}".
func NewDeviceCodeProvider(tenantID, clientID string, cacheStore *FileCache, allowInteractive bool, onPrompt PromptFunc) (*DeviceCodeProvider, error) {
	app, err := public.New(clientID,
		public.WithAuthority("https://login.microsoftonline.com/"+tenantID),
		public.WithCache(cacheStore),
	)
	if err != nil {
		return nil, fmt.Errorf("build MSAL public client: %w", err)
	}
	return &DeviceCodeProvider{
		app:              app,
		cacheStore:       cacheStore,
		allowInteractive: allowInteractive,
		onPrompt:         onPrompt,
	}, nil
}

// ResourceBase implements Provider.
func (p *DeviceCodeProvider) ResourceBase() string { return "/me" }

// Token implements Provider. Mirrors device_code.py's get_token: try silent
// acquisition first, only fall back to an interactive device-code prompt
// when allowInteractive is true (human CLI); the agent/serve paths never
// prompt and surface AuthError instead, matching the "agent 永不互動登入"
// contract.
func (p *DeviceCodeProvider) Token(ctx context.Context, forceRefresh bool) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if forceRefresh {
		// MSAL Go's AcquireSilentOption has no force-refresh equivalent
		// (see CLAUDE.md query item #1); evicting the cached access token
		// forces the next silent call to use the refresh token instead.
		if err := p.cacheStore.EvictAccessTokens(); err != nil {
			return "", fmt.Errorf("evict cached access token: %w", err)
		}
	}

	// The cache shows MSAL one refresh token per account at a time, newest
	// first; when silent redemption fails, move on to the next one, like
	// Python msal does (see FileCache.selectRefreshTokens).
	p.cacheStore.ResetRefreshTokenRejections()
	for {
		accounts, err := p.app.Accounts(ctx)
		if err != nil {
			return "", fmt.Errorf("list cached accounts: %w", err)
		}
		if len(accounts) == 0 {
			break
		}
		res, err := p.app.AcquireTokenSilent(ctx, scopes, public.WithSilentAccount(accounts[0]))
		if err == nil && res.AccessToken != "" {
			return res.AccessToken, nil
		}
		if !p.cacheStore.RejectChosenRefreshTokens() {
			break
		}
	}

	if !p.allowInteractive {
		return "", apperr.NewAuthError("無可用的快取 token，請先執行 `o365mail login`。")
	}
	return p.acquireByDeviceFlow(ctx)
}

// Login forces an interactive device-code login and writes it to the
// cache. Mirrors device_code.py's login() (used by `o365mail login`).
func (p *DeviceCodeProvider) Login(ctx context.Context) (string, error) {
	return p.acquireByDeviceFlow(ctx)
}

// Logout removes all cached accounts and deletes the cache file on disk.
// Mirrors device_code.py's logout() (used by `o365mail logout`).
func (p *DeviceCodeProvider) Logout(ctx context.Context) error {
	accounts, err := p.app.Accounts(ctx)
	if err != nil {
		return fmt.Errorf("list cached accounts: %w", err)
	}
	for _, acct := range accounts {
		if err := p.app.RemoveAccount(ctx, acct); err != nil {
			return fmt.Errorf("remove account: %w", err)
		}
	}
	return p.cacheStore.Clear()
}

func (p *DeviceCodeProvider) acquireByDeviceFlow(ctx context.Context) (string, error) {
	dc, err := p.app.AcquireTokenByDeviceCode(ctx, scopes)
	if err != nil {
		return "", fmt.Errorf("裝置碼流程啟動失敗：%w", err)
	}
	if p.onPrompt != nil {
		p.onPrompt(dc.Result.Message)
	}
	res, err := dc.AuthenticationResult(ctx)
	if err != nil {
		return "", apperr.NewAuthError(fmt.Sprintf("驗證失敗：%v", err))
	}
	if res.AccessToken == "" {
		return "", apperr.NewAuthError("驗證失敗：未取得 token")
	}
	return res.AccessToken, nil
}
