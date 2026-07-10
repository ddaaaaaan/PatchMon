package store

import (
	"context"
	"fmt"
	"regexp"

	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtime"
	"github.com/PatchMon/PatchMon/server-source-code/internal/safeconv"
)

// ImageUpdateWithImage is one update finding joined with its image identity.
type ImageUpdateWithImage struct {
	models.DockerImageUpdate
	ImageRepository string `json:"image_repository"`
	ImageSource     string `json:"image_source"`
}

// ListUpdates returns update findings newest-first with the owning image's
// repository, for the updates list endpoint.
func (s *DockerStore) ListUpdates(ctx context.Context, page, limit int) ([]ImageUpdateWithImage, int, error) {
	d := s.db.DB(ctx)
	skip, take := validatePagination(page, limit, 1000)

	total, err := d.Queries.CountImageUpdates(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := d.Queries.ListImageUpdatesPaginated(ctx, db.ListImageUpdatesPaginatedParams{
		Limit:  safeconv.ClampToInt32(take),
		Offset: safeconv.ClampToInt32(skip),
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]ImageUpdateWithImage, len(rows))
	for i, r := range rows {
		out[i] = ImageUpdateWithImage{
			DockerImageUpdate: dbDockerImageUpdateToModel(db.DockerImageUpdate{
				ID:               r.ID,
				ImageID:          r.ImageID,
				CurrentTag:       r.CurrentTag,
				AvailableTag:     r.AvailableTag,
				IsSecurityUpdate: r.IsSecurityUpdate,
				Severity:         r.Severity,
				ChangelogUrl:     r.ChangelogUrl,
				CreatedAt:        r.CreatedAt,
				UpdatedAt:        r.UpdatedAt,
				CurrentDigest:    r.CurrentDigest,
				AvailableDigest:  r.AvailableDigest,
				UpdateKind:       r.UpdateKind,
				Source:           r.Source,
			}),
			ImageRepository: r.ImageRepository,
			ImageSource:     r.ImageSource,
		}
	}
	return out, int(total), nil
}

// UpdatesSummary is the dashboard-card shape for the version check.
type UpdatesSummary struct {
	TotalImages int `json:"total_images"`
	WithUpdates int `json:"with_updates"`
	CheckErrors int `json:"check_errors"`
}

// UpdatesSummary returns fleet-level counts for the version check.
func (s *DockerStore) UpdatesSummary(ctx context.Context) (UpdatesSummary, error) {
	row, err := s.db.DB(ctx).Queries.GetDockerUpdatesSummary(ctx)
	if err != nil {
		return UpdatesSummary{}, err
	}
	return UpdatesSummary{
		TotalImages: int(row.Column1),
		WithUpdates: int(row.Column2),
		CheckErrors: int(row.Column3),
	}, nil
}

// validWatchModes are the accepted docker_images.watch_mode values.
var validWatchModes = map[string]bool{"auto": true, "tag": true, "digest": true, "ignored": true}

// SetImageWatchSettings validates and persists per-image watch settings.
func (s *DockerStore) SetImageWatchSettings(ctx context.Context, id, watchMode string, includeRegex, excludeRegex string) error {
	if !validWatchModes[watchMode] {
		return fmt.Errorf("invalid watch_mode %q (want auto|tag|digest|ignored)", watchMode)
	}
	var includePtr, excludePtr *string
	if includeRegex != "" {
		if _, err := regexp.Compile(includeRegex); err != nil {
			return fmt.Errorf("invalid tag_include_regex: %w", err)
		}
		includePtr = &includeRegex
	}
	if excludeRegex != "" {
		if _, err := regexp.Compile(excludeRegex); err != nil {
			return fmt.Errorf("invalid tag_exclude_regex: %w", err)
		}
		excludePtr = &excludeRegex
	}
	return s.db.DB(ctx).Queries.UpdateImageWatchSettings(ctx, db.UpdateImageWatchSettingsParams{
		ID:              id,
		WatchMode:       watchMode,
		TagIncludeRegex: includePtr,
		TagExcludeRegex: excludePtr,
		UpdatedAt:       pgtime.Now(),
	})
}
