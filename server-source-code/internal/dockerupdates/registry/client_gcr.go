package registry

import (
	"context"
	"net/http"
	"time"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// Options configures the go-containerregistry-backed client.
type Options struct {
	// Creds resolves per-host credentials; nil means always anonymous.
	Creds CredentialSource
	// UserAgent is sent on registry requests.
	UserAgent string
	// Timeout bounds a single Tags or Digest call. Zero means 30s.
	Timeout time.Duration
	// Transport overrides the HTTP transport (tests). Nil uses the default.
	Transport http.RoundTripper
	// Insecure allows plain-HTTP registries (tests / air-gapped mirrors).
	Insecure bool
}

const defaultTimeout = 30 * time.Second

type gcrClient struct {
	opts Options
}

// NewClient returns a Client backed by go-containerregistry.
func NewClient(opts Options) Client {
	if opts.UserAgent == "" {
		opts.UserAgent = "patchmon-server"
	}
	if opts.Timeout == 0 {
		opts.Timeout = defaultTimeout
	}
	return &gcrClient{opts: opts}
}

func (c *gcrClient) nameOpts() []name.Option {
	if c.opts.Insecure {
		return []name.Option{name.Insecure}
	}
	return nil
}

func (c *gcrClient) remoteOpts(ctx context.Context, host string) []remote.Option {
	opts := []remote.Option{
		remote.WithContext(ctx),
		remote.WithAuth(authenticatorFor(ctx, c.opts.Creds, host)),
		remote.WithUserAgent(c.opts.UserAgent),
	}
	if c.opts.Transport != nil {
		opts = append(opts, remote.WithTransport(c.opts.Transport))
	}
	return opts
}

// Tags lists all tags for a registry-qualified repository.
func (c *gcrClient) Tags(ctx context.Context, repository string) ([]string, error) {
	repo, err := name.NewRepository(repository, c.nameOpts()...)
	if err != nil {
		return nil, &Error{Kind: KindUnsupported, Ref: repository, Err: err}
	}
	ctx, cancel := context.WithTimeout(ctx, c.opts.Timeout)
	defer cancel()
	tags, err := remote.List(repo, c.remoteOpts(ctx, repo.RegistryStr())...)
	if err != nil {
		return nil, Classify(repository, err)
	}
	return tags, nil
}

// Digest resolves the manifest digest for repository:tag via a HEAD request.
func (c *gcrClient) Digest(ctx context.Context, repository, tag string) (string, error) {
	refStr := repository + ":" + tag
	ref, err := name.ParseReference(refStr, c.nameOpts()...)
	if err != nil {
		return "", &Error{Kind: KindUnsupported, Ref: refStr, Err: err}
	}
	ctx, cancel := context.WithTimeout(ctx, c.opts.Timeout)
	defer cancel()
	desc, err := remote.Head(ref, c.remoteOpts(ctx, ref.Context().RegistryStr())...)
	if err != nil {
		return "", Classify(refStr, err)
	}
	return desc.Digest.String(), nil
}
