// Package auth provides token acquisition and persistence for the two Graph
// auth modes (delegated device-code, app-only client-credentials), mirroring
// o365mail/auth/*.py.
package auth

import "context"

// Provider abstracts the two auth modes, mirroring auth/base.py's
// AuthProvider Protocol.
type Provider interface {
	// Token returns a bearer access token. forceRefresh=true is used after
	// a 401 to bypass a possibly-stale cached access token.
	Token(ctx context.Context, forceRefresh bool) (string, error)
	// ResourceBase is the Graph resource path prefix: "/me" for delegated,
	// "/users/{upn}" for app-only.
	ResourceBase() string
}
