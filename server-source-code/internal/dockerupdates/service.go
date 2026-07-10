package dockerupdates

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/dockerupdates/compare"
	"github.com/PatchMon/PatchMon/server-source-code/internal/dockerupdates/registry"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtime"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/PatchMon/PatchMon/server-source-code/internal/util"
	"github.com/google/uuid"
)

// updateSource marks docker_image_updates rows written by the registry
// sweep, distinguishing them from agent-reported findings so the sweep can
// replace its own stale rows without touching the agent's.
const updateSource = "registry_check"

// Service runs the registry version sweep: list stale images, query their
// registries, compare, persist findings.
type Service struct {
	// Log must be set.
	Log *slog.Logger
	// Enc decrypts registry credentials; nil means anonymous-only.
	Enc *util.Encryption
	// StaleAfter skips images checked more recently than this. Zero means 1h.
	StaleAfter time.Duration
	// Limit bounds images per sweep. Zero means 500.
	Limit int32
	// Workers is the sweep concurrency. Zero means 4 (matches the registry
	// client's default global semaphore).
	Workers int
	// ClientFactory overrides registry client construction (tests). Nil
	// builds a rate-limited client with credentials from docker_registries.
	ClientFactory func(d *database.DB) registry.Client
}

// SweepStats summarizes one sweep over one database.
type SweepStats struct {
	Checked int // images checked successfully
	Updates int // images with an update found
	Errors  int // images whose check failed (recorded in last_error)
}

func (s *Service) client(d *database.DB) registry.Client {
	if s.ClientFactory != nil {
		return s.ClientFactory(d)
	}
	creds := store.NewDockerRegistriesStore(d, s.Enc)
	return registry.WithRateLimit(registry.NewClient(registry.Options{Creds: creds}), registry.LimiterOptions{})
}

// Sweep checks every stale, non-ignored image in d against its registry.
// Failures are isolated per image: recorded to docker_images.last_error,
// never aborting the sweep.
func (s *Service) Sweep(ctx context.Context, d *database.DB) (SweepStats, error) {
	staleAfter := s.StaleAfter
	if staleAfter == 0 {
		staleAfter = time.Hour
	}
	limit := s.Limit
	if limit == 0 {
		limit = 500
	}
	workers := s.Workers
	if workers == 0 {
		workers = 4
	}

	images, err := d.Queries.ListImagesForVersionCheck(ctx, db.ListImagesForVersionCheckParams{
		LastChecked: pgtime.From(time.Now().Add(-staleAfter)),
		Limit:       limit,
	})
	if err != nil {
		return SweepStats{}, err
	}
	if len(images) == 0 {
		return SweepStats{}, nil
	}

	client := s.client(d)

	var (
		stats SweepStats
		mu    sync.Mutex
		wg    sync.WaitGroup
		jobs  = make(chan db.DockerImage)
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for img := range jobs {
				updated, ok := s.checkAndPersist(ctx, d, client, img)
				mu.Lock()
				switch {
				case !ok:
					stats.Errors++
				case updated:
					stats.Checked++
					stats.Updates++
				default:
					stats.Checked++
				}
				mu.Unlock()
			}
		}()
	}
	for _, img := range images {
		jobs <- img
	}
	close(jobs)
	wg.Wait()

	s.Log.Info("docker registry check sweep finished",
		"images", len(images), "checked", stats.Checked, "updates", stats.Updates, "errors", stats.Errors)
	return stats, nil
}

// checkAndPersist runs one image check and records the result. Returns
// (updateFound, checkSucceeded).
func (s *Service) checkAndPersist(ctx context.Context, d *database.DB, client registry.Client, img db.DockerImage) (bool, bool) {
	out, err := checkImage(ctx, client, img, s.Log)
	now := pgtime.Now()
	if err != nil {
		kind := registry.KindTransient
		var rerr *registry.Error
		if errors.As(err, &rerr) {
			kind = rerr.Kind
		}
		lastError := string(kind)
		if dbErr := d.Queries.SetImageCheckError(ctx, db.SetImageCheckErrorParams{
			ID:          img.ID,
			LastError:   &lastError,
			LastChecked: now,
		}); dbErr != nil {
			s.Log.Warn("record image check error failed", "image", img.Repository, "error", dbErr)
		}
		s.Log.Debug("image check failed", "image", img.Repository+":"+img.Tag, "kind", kind, "error", err)
		return false, false
	}

	// Replace this sweep's previous findings; agent-sourced rows are kept.
	if dbErr := d.Queries.DeleteImageUpdatesByImageIDAndSource(ctx, db.DeleteImageUpdatesByImageIDAndSourceParams{
		ImageID: img.ID,
		Source:  updateSource,
	}); dbErr != nil {
		s.Log.Warn("clear previous image updates failed", "image", img.Repository, "error", dbErr)
	}
	if out.result.UpdateAvailable {
		if dbErr := d.Queries.UpsertDockerImageUpdate(ctx, db.UpsertDockerImageUpdateParams{
			ID:               uuid.New().String(),
			ImageID:          img.ID,
			CurrentTag:       img.Tag,
			AvailableTag:     out.availableTag,
			IsSecurityUpdate: false,
			CurrentDigest:    out.currentDigest,
			AvailableDigest:  out.availableDigest,
			UpdateKind:       &out.result.UpdateKind,
			Source:           updateSource,
			CreatedAt:        now,
			UpdatedAt:        now,
		}); dbErr != nil {
			s.Log.Warn("persist image update failed", "image", img.Repository, "error", dbErr)
		}
	}
	if dbErr := d.Queries.SetImageChecked(ctx, db.SetImageCheckedParams{ID: img.ID, LastChecked: now}); dbErr != nil {
		s.Log.Warn("mark image checked failed", "image", img.Repository, "error", dbErr)
	}
	return out.result.UpdateAvailable, true
}

// outcome is the decision for one image.
type outcome struct {
	result          compare.Result
	availableTag    string
	currentDigest   *string
	availableDigest *string
}

// checkImage decides whether img has an update, talking to the registry via
// client. It is DB-free so the decision logic is unit-testable.
func checkImage(ctx context.Context, client registry.Client, img db.DockerImage, log *slog.Logger) (outcome, error) {
	refStr := img.Repository + ":" + img.Tag
	if img.Source == "local" {
		// Locally built (agent saw no RepoDigests) — no registry to ask.
		return outcome{}, &registry.Error{Kind: registry.KindUnsupported, Ref: refStr, Err: errors.New("locally built image")}
	}
	ref, err := ParseRef(img.Repository, img.Tag)
	if err != nil {
		return outcome{}, &registry.Error{Kind: registry.KindUnsupported, Ref: refStr, Err: err}
	}

	mode := compare.ModeFor(ref.Tag)
	switch img.WatchMode {
	case "tag":
		mode = compare.ModeTag
	case "digest":
		mode = compare.ModeDigest
	}

	switch mode {
	case compare.ModeTag:
		include := compileFilter(img.TagIncludeRegex, "include", refStr, log)
		exclude := compileFilter(img.TagExcludeRegex, "exclude", refStr, log)
		tags, err := client.Tags(ctx, ref.FullRepository())
		if err != nil {
			return outcome{}, err
		}
		res := compare.Tags(ref.Tag, tags, include, exclude)
		return outcome{result: res, availableTag: res.LatestTag, currentDigest: img.Digest}, nil

	default: // compare.ModeDigest
		if img.Digest == nil || *img.Digest == "" {
			return outcome{}, &registry.Error{Kind: registry.KindUnsupported, Ref: refStr, Err: errors.New("no local digest to compare")}
		}
		regDigest, err := client.Digest(ctx, ref.FullRepository(), ref.Tag)
		if err != nil {
			return outcome{}, err
		}
		res := compare.Digests(*img.Digest, regDigest)
		out := outcome{result: res}
		if res.UpdateAvailable {
			out.availableTag = ref.Tag // same tag, new content
			out.currentDigest = img.Digest
			out.availableDigest = &regDigest
		}
		return out, nil
	}
}

// compileFilter compiles an optional per-image tag filter. Invalid patterns
// are ignored with a warning rather than failing the check — a bad regex
// should degrade to "no filter", not block update visibility.
func compileFilter(pattern *string, which, ref string, log *slog.Logger) *regexp.Regexp {
	if pattern == nil || *pattern == "" {
		return nil
	}
	re, err := regexp.Compile(*pattern)
	if err != nil {
		log.Warn("invalid tag filter regex ignored", "image", ref, "filter", which, "pattern", *pattern, "error", err)
		return nil
	}
	return re
}
