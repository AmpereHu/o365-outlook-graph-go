package auth

import (
	"errors"
	"testing"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/apperr"
	"github.com/AmpereHu/o365-outlook-graph-go/internal/config"
)

func TestClientCredentialsProvider_ResourceBase(t *testing.T) {
	p, err := NewClientCredentialsProvider(config.Settings{
		TenantID:     "tenant",
		ClientID:     "client",
		ClientSecret: "secret",
		MailboxUser:  "svc@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := p.ResourceBase(); got != "/users/svc@example.com" {
		t.Errorf("ResourceBase() = %q, want /users/svc@example.com", got)
	}
}

func TestClientCredentialsProvider_MissingMailboxUser(t *testing.T) {
	_, err := NewClientCredentialsProvider(config.Settings{
		TenantID:     "tenant",
		ClientID:     "client",
		ClientSecret: "secret",
	})
	var authErr *apperr.AuthError
	if !errors.As(err, &authErr) {
		t.Fatalf("got %v, want *apperr.AuthError", err)
	}
}

func TestClientCredentialsProvider_MissingCredential(t *testing.T) {
	_, err := NewClientCredentialsProvider(config.Settings{
		TenantID:    "tenant",
		ClientID:    "client",
		MailboxUser: "svc@example.com",
	})
	var authErr *apperr.AuthError
	if !errors.As(err, &authErr) {
		t.Fatalf("got %v, want *apperr.AuthError", err)
	}
}

// TestClientCredentialsProvider_CertPathNotImplemented mirrors
// client_credentials.py's explicit "not implemented" error when
// CLIENT_CERT_PATH is set — this must fire even though a secret is
// absent, matching _build_credential's check order (secret checked
// first, but here neither is set... actually cert path alone, no secret,
// should hit the cert-specific message, not the generic one).
func TestClientCredentialsProvider_CertPathNotImplemented(t *testing.T) {
	_, err := NewClientCredentialsProvider(config.Settings{
		TenantID:       "tenant",
		ClientID:       "client",
		MailboxUser:    "svc@example.com",
		ClientCertPath: "/path/to/cert.pem",
	})
	var authErr *apperr.AuthError
	if !errors.As(err, &authErr) {
		t.Fatalf("got %v, want *apperr.AuthError", err)
	}
	if authErr.Message != "憑證（client cert）模式尚未實作，請改用 client secret。" {
		t.Errorf("message = %q", authErr.Message)
	}
}

func TestClientCredentialsProvider_SecretPreferredOverCertPath(t *testing.T) {
	// When both are set, client_credentials.py's _build_credential checks
	// settings.client_secret first and returns it without even looking at
	// client_cert_path — verify the Go port preserves that precedence by
	// confirming construction succeeds (a cert-path-not-implemented error
	// would fail it).
	_, err := NewClientCredentialsProvider(config.Settings{
		TenantID:       "tenant",
		ClientID:       "client",
		MailboxUser:    "svc@example.com",
		ClientSecret:   "secret",
		ClientCertPath: "/path/to/cert.pem",
	})
	if err != nil {
		t.Fatalf("expected secret to take precedence over cert path, got error: %v", err)
	}
}
