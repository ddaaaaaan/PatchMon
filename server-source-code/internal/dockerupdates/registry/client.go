// Package registry provides a minimal container-registry client for the
// docker image version check: list tags and resolve tag digests, with
// anonymous or credentialed access and a failure taxonomy that maps
// registry/transport errors onto the docker_images.last_error vocabulary.
package registry

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"

	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

// ErrorKind is the failure taxonomy persisted to docker_images.last_error.
// Ported from WUD's observed failure modes: one bad image must never crash
// a sweep, and the UI hints differ per kind (e.g. auth → "add credentials").
type ErrorKind string

const (
	// KindAuth is a 401/403 — private image or expired token.
	KindAuth ErrorKind = "auth"
	// KindNotFound is a 404 — repo/tag missing, often arch-specific manifests.
	KindNotFound ErrorKind = "not_found"
	// KindRateLimited is a 429 — back off until the next sweep.
	KindRateLimited ErrorKind = "rate_limited"
	// KindUnsupported is an unreachable/unknown registry host — typically a
	// locally built image whose "registry" does not exist.
	KindUnsupported ErrorKind = "unsupported"
	// KindTransient covers timeouts, 5xx and other retryable failures.
	KindTransient ErrorKind = "transient"
)

// Error wraps a registry failure with its taxonomy kind and the reference
// being checked.
type Error struct {
	Kind ErrorKind
	Ref  string
	Err  error
}

func (e *Error) Error() string {
	return fmt.Sprintf("registry %s: %s: %v", e.Kind, e.Ref, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

// Classify wraps err as an *Error with the taxonomy kind derived from the
// underlying transport error. A nil err returns nil.
func Classify(ref string, err error) error {
	if err == nil {
		return nil
	}
	var te *transport.Error
	if errors.As(err, &te) {
		switch {
		case te.StatusCode == http.StatusUnauthorized || te.StatusCode == http.StatusForbidden:
			return &Error{Kind: KindAuth, Ref: ref, Err: err}
		case te.StatusCode == http.StatusNotFound:
			return &Error{Kind: KindNotFound, Ref: ref, Err: err}
		case te.StatusCode == http.StatusTooManyRequests:
			return &Error{Kind: KindRateLimited, Ref: ref, Err: err}
		case te.StatusCode >= 500:
			return &Error{Kind: KindTransient, Ref: ref, Err: err}
		}
		return &Error{Kind: KindTransient, Ref: ref, Err: err}
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		// No such registry host — locally built image or a typo'd reference.
		return &Error{Kind: KindUnsupported, Ref: ref, Err: err}
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return &Error{Kind: KindTransient, Ref: ref, Err: err}
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return &Error{Kind: KindTransient, Ref: ref, Err: err}
	}
	// Malformed references and anything else we cannot talk to.
	return &Error{Kind: KindUnsupported, Ref: ref, Err: err}
}

// Client lists tags and resolves digests for registry-qualified repositories
// (e.g. "docker.io/library/nginx"). Implementations classify every failure
// via Classify so callers can persist Error.Kind.
type Client interface {
	// Tags lists all tags for a repository (pagination handled internally).
	Tags(ctx context.Context, repository string) ([]string, error)
	// Digest resolves the manifest digest for repository:tag, e.g.
	// "sha256:abc…". For multi-arch images this is the manifest-list digest.
	Digest(ctx context.Context, repository, tag string) (string, error)
}
