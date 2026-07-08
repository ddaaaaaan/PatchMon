// Package dockerupdates implements server-side checking of container image
// versions against their registries. Comparison semantics are modelled on
// WUD (github.com/getwud/wud), reimplemented in Go.
package dockerupdates

import (
	"fmt"

	"github.com/distribution/reference"
)

// Ref is a normalized image reference split into the parts the registry
// client and compare engine need. It never carries a digest; digest-watch
// comparisons resolve digests live against the registry.
type Ref struct {
	// Registry is the registry host, e.g. "docker.io", "ghcr.io",
	// "lscr.io". Bare references ("nginx") normalize to "docker.io".
	Registry string
	// Repository is the path within the registry, e.g. "library/nginx".
	// Hub official images gain the "library/" prefix during normalization.
	Repository string
	// Tag is the tag as reported by the agent; "" normalizes to "latest".
	Tag string
}

// FullRepository returns the registry-qualified repository,
// e.g. "docker.io/library/nginx".
func (r Ref) FullRepository() string {
	return r.Registry + "/" + r.Repository
}

// String returns the full tagged reference, e.g. "docker.io/library/nginx:1.25".
func (r Ref) String() string {
	return r.FullRepository() + ":" + r.Tag
}

// ParseRef normalizes an agent-reported (repository, tag) pair. The
// repository may be bare ("nginx"), namespaced ("grafana/grafana"), or
// registry-qualified ("ghcr.io/foo/bar"); docker.io defaulting and the
// "library/" prefix follow Docker's own normalization rules.
func ParseRef(repository, tag string) (Ref, error) {
	if repository == "" {
		return Ref{}, fmt.Errorf("empty repository")
	}
	named, err := reference.ParseNormalizedNamed(repository)
	if err != nil {
		return Ref{}, fmt.Errorf("parse repository %q: %w", repository, err)
	}
	if tag == "" {
		tag = "latest"
	}
	return Ref{
		Registry:   reference.Domain(named),
		Repository: reference.Path(named),
		Tag:        tag,
	}, nil
}
