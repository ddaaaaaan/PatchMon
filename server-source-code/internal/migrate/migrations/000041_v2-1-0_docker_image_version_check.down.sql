-- Revert 000041.
--
-- Note: per-image watch settings (watch_mode, regex filters) and error
-- bookkeeping are discarded. Digest data is NOT lost: the UP migration left
-- the legacy changelog_url JSON blob intact, so rows written before 000041
-- keep their digest info; rows written after it lose only the split-out
-- columns, which the pre-000041 code never read.

DROP TABLE IF EXISTS docker_registries;

ALTER TABLE docker_images
    DROP COLUMN IF EXISTS watch_mode,
    DROP COLUMN IF EXISTS tag_include_regex,
    DROP COLUMN IF EXISTS tag_exclude_regex,
    DROP COLUMN IF EXISTS last_error,
    DROP COLUMN IF EXISTS error_count;

ALTER TABLE docker_image_updates
    DROP COLUMN IF EXISTS current_digest,
    DROP COLUMN IF EXISTS available_digest,
    DROP COLUMN IF EXISTS update_kind,
    DROP COLUMN IF EXISTS source;
