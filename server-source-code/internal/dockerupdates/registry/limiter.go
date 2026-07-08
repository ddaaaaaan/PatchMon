package registry

import (
	"context"
	"strings"
	"sync"

	"golang.org/x/sync/semaphore"
	"golang.org/x/time/rate"
)

// LimiterOptions tunes the rate-limited client wrapper.
type LimiterOptions struct {
	// MaxConcurrent bounds in-flight registry calls across all hosts.
	// Zero means 4.
	MaxConcurrent int64
	// PerHostRPS is the sustained request rate allowed per registry host.
	// Zero means 2 req/s.
	PerHostRPS float64
	// PerHostBurst is the token-bucket burst per host. Zero means 5.
	PerHostBurst int
}

type limitedClient struct {
	inner Client
	sem   *semaphore.Weighted
	rps   rate.Limit
	burst int

	mu       sync.Mutex
	limiters map[string]*rate.Limiter // keyed by normalized host
}

// WithRateLimit wraps a Client with a global concurrency semaphore and a
// per-registry-host token bucket, so a fleet sweep respects Docker Hub's
// anonymous rate limits and cannot stampede a private registry.
func WithRateLimit(inner Client, opts LimiterOptions) Client {
	if opts.MaxConcurrent <= 0 {
		opts.MaxConcurrent = 4
	}
	if opts.PerHostRPS <= 0 {
		opts.PerHostRPS = 2
	}
	if opts.PerHostBurst <= 0 {
		opts.PerHostBurst = 5
	}
	return &limitedClient{
		inner:    inner,
		sem:      semaphore.NewWeighted(opts.MaxConcurrent),
		rps:      rate.Limit(opts.PerHostRPS),
		burst:    opts.PerHostBurst,
		limiters: make(map[string]*rate.Limiter),
	}
}

func (l *limitedClient) limiterFor(repository string) *rate.Limiter {
	host := repository
	if i := strings.IndexByte(repository, '/'); i >= 0 {
		host = repository[:i]
	}
	host = NormalizeHost(host)
	l.mu.Lock()
	defer l.mu.Unlock()
	lim, ok := l.limiters[host]
	if !ok {
		lim = rate.NewLimiter(l.rps, l.burst)
		l.limiters[host] = lim
	}
	return lim
}

// acquire blocks until both the global semaphore and the host bucket allow
// the call, honouring context cancellation. The returned release func must
// be called when the registry call finishes.
func (l *limitedClient) acquire(ctx context.Context, repository string) (func(), error) {
	if err := l.sem.Acquire(ctx, 1); err != nil {
		return nil, Classify(repository, err)
	}
	if err := l.limiterFor(repository).Wait(ctx); err != nil {
		l.sem.Release(1)
		return nil, Classify(repository, err)
	}
	return func() { l.sem.Release(1) }, nil
}

func (l *limitedClient) Tags(ctx context.Context, repository string) ([]string, error) {
	release, err := l.acquire(ctx, repository)
	if err != nil {
		return nil, err
	}
	defer release()
	return l.inner.Tags(ctx, repository)
}

func (l *limitedClient) Digest(ctx context.Context, repository, tag string) (string, error) {
	release, err := l.acquire(ctx, repository)
	if err != nil {
		return "", err
	}
	defer release()
	return l.inner.Digest(ctx, repository, tag)
}
