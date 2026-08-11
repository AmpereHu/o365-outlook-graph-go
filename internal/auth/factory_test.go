package auth

import (
	"testing"

	"github.com/AmpereHu/o365-outlook-graph-go/internal/config"
)

func TestBuildProvider_AppMode_ResourceBase(t *testing.T) {
	p, err := BuildProvider(config.Settings{
		AuthMode:     "app",
		TenantID:     "tenant",
		ClientID:     "client",
		ClientSecret: "secret",
		MailboxUser:  "svc@example.com",
	}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.(*ClientCredentialsProvider); !ok {
		t.Fatalf("BuildProvider with auth_mode=app should return *ClientCredentialsProvider, got %T", p)
	}
	if got := p.ResourceBase(); got != "/users/svc@example.com" {
		t.Errorf("ResourceBase() = %q, want /users/svc@example.com", got)
	}
}

func TestBuildProvider_KeyringBackendNotImplemented(t *testing.T) {
	_, err := BuildProvider(config.Settings{
		AuthMode:          "delegated",
		TokenCacheBackend: "keyring",
	}, false, nil)
	if err == nil {
		t.Fatal("expected error for keyring backend")
	}
}
