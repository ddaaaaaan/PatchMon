package registry

import (
	"context"

	"github.com/google/go-containerregistry/pkg/authn"
)

// Credential is a username/secret pair for a registry host. Secret is the
// decrypted password or token — decryption is the credential source's job.
type Credential struct {
	Username string
	Secret   string
}

// CredentialSource resolves credentials for a registry host. Returning
// (nil, nil) means anonymous access. Implemented by the docker_registries
// store; kept as an interface here so this package stays store-agnostic.
type CredentialSource interface {
	CredentialForHost(ctx context.Context, host string) (*Credential, error)
}

// NormalizeHost canonicalizes registry host aliases so credential lookup
// matches however the user entered the Hub hostname.
func NormalizeHost(host string) string {
	switch host {
	case "docker.io", "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com", "":
		return "docker.io"
	}
	return host
}

// authenticatorFor resolves the authenticator for a host: credentials from
// the source when present, anonymous otherwise. A credential lookup error
// degrades to anonymous rather than failing the check — the registry will
// return an auth error if anonymous access is insufficient, and that error
// carries the right taxonomy kind for the UI.
func authenticatorFor(ctx context.Context, creds CredentialSource, host string) authn.Authenticator {
	if creds == nil {
		return authn.Anonymous
	}
	cred, err := creds.CredentialForHost(ctx, NormalizeHost(host))
	if err != nil || cred == nil {
		return authn.Anonymous
	}
	return authn.FromConfig(authn.AuthConfig{
		Username: cred.Username,
		Password: cred.Secret,
	})
}
