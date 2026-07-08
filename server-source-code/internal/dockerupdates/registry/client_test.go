package registry_test

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/dockerupdates/registry"
	"github.com/google/go-containerregistry/pkg/name"
	gcrregistry "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

// startTestRegistry runs an in-process OCI registry and pushes a random
// image under the given tags. Returns the registry host (host:port).
func startTestRegistry(t *testing.T, repo string, tags []string) string {
	t.Helper()
	srv := httptest.NewServer(gcrregistry.New(gcrregistry.Logger(log.New(io.Discard, "", 0))))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")

	img, err := random.Image(256, 1)
	if err != nil {
		t.Fatalf("random image: %v", err)
	}
	for _, tag := range tags {
		ref, err := name.ParseReference(host+"/"+repo+":"+tag, name.Insecure)
		if err != nil {
			t.Fatalf("parse ref: %v", err)
		}
		if err := remote.Write(ref, img); err != nil {
			t.Fatalf("push %s: %v", tag, err)
		}
	}
	return host
}

func TestClientAgainstLocalRegistry(t *testing.T) {
	host := startTestRegistry(t, "team/app", []string{"1.0.0", "1.1.0", "1.1.0-alpine"})
	c := registry.NewClient(registry.Options{Insecure: true})
	ctx := context.Background()

	tags, err := c.Tags(ctx, host+"/team/app")
	if err != nil {
		t.Fatalf("Tags: %v", err)
	}
	if len(tags) != 3 {
		t.Fatalf("Tags = %v, want 3 entries", tags)
	}

	digest, err := c.Digest(ctx, host+"/team/app", "1.1.0")
	if err != nil {
		t.Fatalf("Digest: %v", err)
	}
	if !strings.HasPrefix(digest, "sha256:") {
		t.Errorf("Digest = %q, want sha256: prefix", digest)
	}

	// Same image pushed under two tags must resolve to the same digest.
	digest2, err := c.Digest(ctx, host+"/team/app", "1.0.0")
	if err != nil {
		t.Fatalf("Digest(1.0.0): %v", err)
	}
	if digest != digest2 {
		t.Errorf("same image, different digests: %q vs %q", digest, digest2)
	}
}

func TestClientNotFound(t *testing.T) {
	host := startTestRegistry(t, "team/app", []string{"1.0.0"})
	c := registry.NewClient(registry.Options{Insecure: true})
	ctx := context.Background()

	_, err := c.Digest(ctx, host+"/team/app", "9.9.9")
	var rerr *registry.Error
	if !errors.As(err, &rerr) {
		t.Fatalf("Digest missing tag: err = %v, want *registry.Error", err)
	}
	if rerr.Kind != registry.KindNotFound {
		t.Errorf("Kind = %q, want %q", rerr.Kind, registry.KindNotFound)
	}

	_, err = c.Tags(ctx, host+"/no/such/repo")
	if !errors.As(err, &rerr) {
		t.Fatalf("Tags missing repo: err = %v, want *registry.Error", err)
	}
	if rerr.Kind != registry.KindNotFound {
		t.Errorf("Kind = %q, want %q", rerr.Kind, registry.KindNotFound)
	}
}

func TestClientUnsupportedHost(t *testing.T) {
	c := registry.NewClient(registry.Options{Timeout: 5 * time.Second})
	_, err := c.Tags(context.Background(), "registry.invalid/team/app")
	var rerr *registry.Error
	if !errors.As(err, &rerr) {
		t.Fatalf("err = %v, want *registry.Error", err)
	}
	// .invalid never resolves: DNS failure → unsupported (locally built image
	// heuristic). Some resolvers time out instead, which classifies transient;
	// both are acceptable, never auth/not_found.
	if rerr.Kind != registry.KindUnsupported && rerr.Kind != registry.KindTransient {
		t.Errorf("Kind = %q, want unsupported or transient", rerr.Kind)
	}
}

func TestClassify(t *testing.T) {
	mk := func(code int) error { return &transport.Error{StatusCode: code} }
	tests := []struct {
		err  error
		want registry.ErrorKind
	}{
		{mk(http.StatusUnauthorized), registry.KindAuth},
		{mk(http.StatusForbidden), registry.KindAuth},
		{mk(http.StatusNotFound), registry.KindNotFound},
		{mk(http.StatusTooManyRequests), registry.KindRateLimited},
		{mk(http.StatusInternalServerError), registry.KindTransient},
		{mk(http.StatusBadGateway), registry.KindTransient},
		{context.DeadlineExceeded, registry.KindTransient},
		{errors.New("garbage"), registry.KindUnsupported},
	}
	for _, tt := range tests {
		err := registry.Classify("docker.io/library/nginx:1", tt.err)
		var rerr *registry.Error
		if !errors.As(err, &rerr) {
			t.Fatalf("Classify(%v) = %v, want *registry.Error", tt.err, err)
		}
		if rerr.Kind != tt.want {
			t.Errorf("Classify(%v).Kind = %q, want %q", tt.err, rerr.Kind, tt.want)
		}
	}
	if registry.Classify("x", nil) != nil {
		t.Error("Classify(nil) should be nil")
	}
}

func TestNormalizeHost(t *testing.T) {
	for _, alias := range []string{"docker.io", "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com", ""} {
		if got := registry.NormalizeHost(alias); got != "docker.io" {
			t.Errorf("NormalizeHost(%q) = %q, want docker.io", alias, got)
		}
	}
	if got := registry.NormalizeHost("ghcr.io"); got != "ghcr.io" {
		t.Errorf("NormalizeHost(ghcr.io) = %q", got)
	}
}

// countingClient counts concurrent in-flight calls.
type countingClient struct {
	inflight atomic.Int64
	max      atomic.Int64
}

func (c *countingClient) touch() func() {
	n := c.inflight.Add(1)
	for {
		m := c.max.Load()
		if n <= m || c.max.CompareAndSwap(m, n) {
			break
		}
	}
	return func() { c.inflight.Add(-1) }
}

func (c *countingClient) Tags(ctx context.Context, repository string) ([]string, error) {
	defer c.touch()()
	time.Sleep(10 * time.Millisecond)
	return []string{"1.0"}, nil
}

func (c *countingClient) Digest(ctx context.Context, repository, tag string) (string, error) {
	defer c.touch()()
	time.Sleep(10 * time.Millisecond)
	return "sha256:x", nil
}

func TestRateLimiterBoundsConcurrency(t *testing.T) {
	inner := &countingClient{}
	c := registry.WithRateLimit(inner, registry.LimiterOptions{
		MaxConcurrent: 2,
		PerHostRPS:    1000,
		PerHostBurst:  1000,
	})
	done := make(chan struct{})
	for i := 0; i < 10; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			_, _ = c.Tags(context.Background(), "docker.io/library/nginx")
		}()
	}
	for i := 0; i < 10; i++ {
		<-done
	}
	if got := inner.max.Load(); got > 2 {
		t.Errorf("max concurrent = %d, want <= 2", got)
	}
}

func TestRateLimiterHonoursCancel(t *testing.T) {
	inner := &countingClient{}
	c := registry.WithRateLimit(inner, registry.LimiterOptions{
		MaxConcurrent: 1,
		PerHostRPS:    0.001, // effectively blocks after the burst
		PerHostBurst:  1,
	})
	ctx := context.Background()
	if _, err := c.Tags(ctx, "docker.io/library/nginx"); err != nil {
		t.Fatalf("first call should pass burst: %v", err)
	}
	cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	_, err := c.Tags(cctx, "docker.io/library/nginx")
	if err == nil {
		t.Fatal("second call should fail on context timeout")
	}
}

// TestSmokePublicRegistries hits Docker Hub and GHCR. Opt-in: network access
// and external rate limits make it unsuitable for CI.
// Run: PATCHMON_REGISTRY_SMOKE=1 go test -run TestSmokePublicRegistries ./internal/dockerupdates/registry/
func TestSmokePublicRegistries(t *testing.T) {
	if os.Getenv("PATCHMON_REGISTRY_SMOKE") == "" {
		t.Skip("set PATCHMON_REGISTRY_SMOKE=1 to run")
	}
	c := registry.WithRateLimit(registry.NewClient(registry.Options{}), registry.LimiterOptions{})
	ctx := context.Background()

	tags, err := c.Tags(ctx, "docker.io/library/alpine")
	if err != nil {
		t.Fatalf("Hub Tags: %v", err)
	}
	if len(tags) == 0 {
		t.Error("Hub Tags: empty")
	}
	digest, err := c.Digest(ctx, "docker.io/library/alpine", "latest")
	if err != nil {
		t.Fatalf("Hub Digest: %v", err)
	}
	t.Logf("hub alpine: %d tags, latest=%s", len(tags), digest)

	tags, err = c.Tags(ctx, "ghcr.io/home-assistant/home-assistant")
	if err != nil {
		t.Fatalf("GHCR Tags: %v", err)
	}
	digest, err = c.Digest(ctx, "ghcr.io/home-assistant/home-assistant", "stable")
	if err != nil {
		t.Fatalf("GHCR Digest: %v", err)
	}
	t.Logf("ghcr home-assistant: %d tags, stable=%s", len(tags), digest)
}
