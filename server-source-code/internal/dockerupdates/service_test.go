package dockerupdates

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/dockerupdates/compare"
	"github.com/PatchMon/PatchMon/server-source-code/internal/dockerupdates/registry"
)

// fakeClient serves canned registry answers keyed by repository.
type fakeClient struct {
	tags       map[string][]string
	digests    map[string]string // "repo:tag" -> digest
	tagsErr    error
	digestsErr error
}

func (f *fakeClient) Tags(_ context.Context, repository string) ([]string, error) {
	if f.tagsErr != nil {
		return nil, f.tagsErr
	}
	tags, ok := f.tags[repository]
	if !ok {
		return nil, &registry.Error{Kind: registry.KindNotFound, Ref: repository, Err: errors.New("no such repo")}
	}
	return tags, nil
}

func (f *fakeClient) Digest(_ context.Context, repository, tag string) (string, error) {
	if f.digestsErr != nil {
		return "", f.digestsErr
	}
	d, ok := f.digests[repository+":"+tag]
	if !ok {
		return "", &registry.Error{Kind: registry.KindNotFound, Ref: repository + ":" + tag, Err: errors.New("no such tag")}
	}
	return d, nil
}

func testLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func strPtr(s string) *string { return &s }

func img(repo, tag string, mutate ...func(*db.DockerImage)) db.DockerImage {
	i := db.DockerImage{
		ID:         "img-" + repo + ":" + tag,
		Repository: repo,
		Tag:        tag,
		Source:     "docker-hub",
		WatchMode:  "auto",
	}
	for _, m := range mutate {
		m(&i)
	}
	return i
}

func TestCheckImageTagWatch(t *testing.T) {
	client := &fakeClient{tags: map[string][]string{
		"docker.io/library/nginx": {"1.25.3", "1.25.4", "1.26.0", "latest"},
	}}
	out, err := checkImage(context.Background(), client, img("nginx", "1.25.3"), testLog())
	if err != nil {
		t.Fatalf("checkImage: %v", err)
	}
	if !out.result.UpdateAvailable || out.availableTag != "1.26.0" || out.result.UpdateKind != compare.KindMinor {
		t.Errorf("got %+v (availableTag %q), want minor update to 1.26.0", out.result, out.availableTag)
	}
}

func TestCheckImageUpToDate(t *testing.T) {
	client := &fakeClient{tags: map[string][]string{
		"docker.io/library/nginx": {"1.25.3", "1.25.2"},
	}}
	out, err := checkImage(context.Background(), client, img("nginx", "1.25.3"), testLog())
	if err != nil {
		t.Fatalf("checkImage: %v", err)
	}
	if out.result.UpdateAvailable {
		t.Errorf("got update %+v, want up to date", out.result)
	}
}

func TestCheckImageDigestWatchForMutableTag(t *testing.T) {
	client := &fakeClient{digests: map[string]string{
		"docker.io/library/nginx:latest": "sha256:new",
	}}
	image := img("nginx", "latest", func(i *db.DockerImage) { i.Digest = strPtr("old") })
	out, err := checkImage(context.Background(), client, image, testLog())
	if err != nil {
		t.Fatalf("checkImage: %v", err)
	}
	if !out.result.UpdateAvailable || out.result.UpdateKind != compare.KindDigest {
		t.Errorf("got %+v, want digest update", out.result)
	}
	if out.availableTag != "latest" || out.availableDigest == nil || *out.availableDigest != "sha256:new" {
		t.Errorf("got availableTag=%q availableDigest=%v", out.availableTag, out.availableDigest)
	}
}

func TestCheckImageDigestWatchSameDigest(t *testing.T) {
	client := &fakeClient{digests: map[string]string{
		"docker.io/library/nginx:latest": "sha256:abc",
	}}
	image := img("nginx", "latest", func(i *db.DockerImage) { i.Digest = strPtr("abc") })
	out, err := checkImage(context.Background(), client, image, testLog())
	if err != nil {
		t.Fatalf("checkImage: %v", err)
	}
	if out.result.UpdateAvailable {
		t.Errorf("got update %+v for identical digest (prefix-insensitive)", out.result)
	}
}

func TestCheckImageWatchModeOverride(t *testing.T) {
	// Versioned tag, but watch_mode=digest forces a digest comparison.
	client := &fakeClient{digests: map[string]string{
		"docker.io/library/nginx:1.25.3": "sha256:new",
	}}
	image := img("nginx", "1.25.3", func(i *db.DockerImage) {
		i.WatchMode = "digest"
		i.Digest = strPtr("old")
	})
	out, err := checkImage(context.Background(), client, image, testLog())
	if err != nil {
		t.Fatalf("checkImage: %v", err)
	}
	if !out.result.UpdateAvailable || out.result.UpdateKind != compare.KindDigest {
		t.Errorf("got %+v, want digest update", out.result)
	}
}

func TestCheckImageLocalSourceUnsupported(t *testing.T) {
	client := &fakeClient{}
	image := img("myapp", "1.0", func(i *db.DockerImage) { i.Source = "local" })
	_, err := checkImage(context.Background(), client, image, testLog())
	var rerr *registry.Error
	if !errors.As(err, &rerr) || rerr.Kind != registry.KindUnsupported {
		t.Errorf("got %v, want unsupported", err)
	}
}

func TestCheckImageDigestWatchWithoutLocalDigest(t *testing.T) {
	client := &fakeClient{digests: map[string]string{
		"docker.io/library/nginx:latest": "sha256:new",
	}}
	_, err := checkImage(context.Background(), client, img("nginx", "latest"), testLog())
	var rerr *registry.Error
	if !errors.As(err, &rerr) || rerr.Kind != registry.KindUnsupported {
		t.Errorf("got %v, want unsupported (no local digest)", err)
	}
}

func TestCheckImageRegistryErrorPassesThrough(t *testing.T) {
	client := &fakeClient{tagsErr: &registry.Error{Kind: registry.KindRateLimited, Ref: "x", Err: errors.New("429")}}
	_, err := checkImage(context.Background(), client, img("nginx", "1.25.3"), testLog())
	var rerr *registry.Error
	if !errors.As(err, &rerr) || rerr.Kind != registry.KindRateLimited {
		t.Errorf("got %v, want rate_limited passthrough", err)
	}
}

func TestCheckImageTagFilters(t *testing.T) {
	client := &fakeClient{tags: map[string][]string{
		"docker.io/library/nginx": {"1.26.0", "1.99.0"},
	}}
	image := img("nginx", "1.25.3", func(i *db.DockerImage) {
		i.TagExcludeRegex = strPtr(`^1\.99\.`)
	})
	out, err := checkImage(context.Background(), client, image, testLog())
	if err != nil {
		t.Fatalf("checkImage: %v", err)
	}
	if out.availableTag != "1.26.0" {
		t.Errorf("availableTag = %q, want 1.26.0 (1.99.0 excluded)", out.availableTag)
	}
}

func TestCheckImageInvalidRegexDegradesToNoFilter(t *testing.T) {
	client := &fakeClient{tags: map[string][]string{
		"docker.io/library/nginx": {"1.26.0"},
	}}
	image := img("nginx", "1.25.3", func(i *db.DockerImage) {
		i.TagIncludeRegex = strPtr(`([`) // invalid
	})
	out, err := checkImage(context.Background(), client, image, testLog())
	if err != nil {
		t.Fatalf("checkImage: %v", err)
	}
	if !out.result.UpdateAvailable || out.availableTag != "1.26.0" {
		t.Errorf("got %+v, want update despite invalid filter", out.result)
	}
}
