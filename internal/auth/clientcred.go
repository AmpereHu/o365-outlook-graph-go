package auth

import (
	"context"
	"fmt"

	"github.com/AzureAD/microsoft-authentication-library-for-go/apps/confidential"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/config"
)

// clientCredScopes mirrors auth/client_credentials.py's SCOPES.
var clientCredScopes = []string{"https://graph.microsoft.com/.default"}

// ClientCredentialsProvider implements Provider via MSAL Go's confidential
// client (client-credentials / app-only flow). Mirrors
// auth/client_credentials.py's ClientCredentialsAuthProvider. Not the
// primary auth mode — an additional path for accessing a specific mailbox
// under a service identity.
type ClientCredentialsProvider struct {
	app     confidential.Client
	mailbox string
}

// NewClientCredentialsProvider builds a ClientCredentialsProvider,
// mirroring the Python constructor's validation order exactly: missing
// mailbox_user fails first, then credential selection (client secret
// preferred; a configured cert path fails explicitly since certificate
// auth isn't implemented — matching client_credentials.py's
// _build_credential precisely, including which error fires first).
func NewClientCredentialsProvider(settings config.Settings) (*ClientCredentialsProvider, error) {
	if settings.MailboxUser == "" {
		return nil, apperr.NewAuthError("app 模式需設定 O365MAIL_MAILBOX_USER（目標信箱 UPN）。")
	}

	cred, err := buildCredential(settings)
	if err != nil {
		return nil, err
	}

	authority := "https://login.microsoftonline.com/" + settings.TenantID
	app, err := confidential.New(authority, settings.ClientID, cred)
	if err != nil {
		return nil, fmt.Errorf("build MSAL confidential client: %w", err)
	}

	return &ClientCredentialsProvider{app: app, mailbox: settings.MailboxUser}, nil
}

func buildCredential(settings config.Settings) (confidential.Credential, error) {
	if settings.ClientSecret != "" {
		return confidential.NewCredFromSecret(settings.ClientSecret)
	}
	if settings.ClientCertPath != "" {
		return confidential.Credential{}, apperr.NewAuthError("憑證（client cert）模式尚未實作，請改用 client secret。")
	}
	return confidential.Credential{}, apperr.NewAuthError("app 模式需設定 client secret 或憑證。")
}

// ResourceBase implements Provider: "/users/{mailbox}".
func (p *ClientCredentialsProvider) ResourceBase() string {
	return "/users/" + p.mailbox
}

// Token implements Provider. forceRefresh has no extra effect here,
// mirroring the Python comment: client-credentials tokens are cached
// internally by MSAL and AcquireTokenByCredential already does its own
// silent-then-network check.
func (p *ClientCredentialsProvider) Token(ctx context.Context, _ bool) (string, error) {
	result, err := p.app.AcquireTokenByCredential(ctx, clientCredScopes)
	if err != nil {
		return "", apperr.NewAuthError(fmt.Sprintf("app 模式驗證失敗：%v", err))
	}
	if result.AccessToken == "" {
		return "", apperr.NewAuthError("app 模式驗證失敗：未取得 token")
	}
	return result.AccessToken, nil
}
