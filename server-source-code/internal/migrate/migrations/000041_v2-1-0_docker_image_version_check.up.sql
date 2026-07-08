-- 000041: server-side Docker image version checking.
-- Extends the existing docker_image_updates and docker_images tables and adds
-- a docker_registries credentials table, in preparation for the server-side
-- registry sweep (replacing the agent-driven check dropped in the 2.0 rewrite).

-- 1) docker_image_updates: first-class digest columns (previously serialized
--    as a JSON blob into changelog_url by the agent ingest path), semver
--    classification of the update, and provenance of the finding.
ALTER TABLE docker_image_updates
    ADD COLUMN IF NOT EXISTS current_digest TEXT,
    ADD COLUMN IF NOT EXISTS available_digest TEXT,
    ADD COLUMN IF NOT EXISTS update_kind TEXT,     -- 'major'|'minor'|'patch'|'digest'|NULL
    ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'agent';  -- 'agent'|'registry_check'

-- 2) Backfill digests out of the legacy changelog_url JSON blob. Only the Go
--    ingest path ever wrote severity='digest_changed', and it always wrote
--    either '' or a valid JSON object, so the guarded cast below is safe.
--    changelog_url is left intact as a read fallback for one release.
UPDATE docker_image_updates
SET current_digest   = NULLIF(changelog_url::jsonb ->> 'current_digest', ''),
    available_digest = NULLIF(changelog_url::jsonb ->> 'available_digest', ''),
    update_kind      = 'digest'
WHERE severity = 'digest_changed'
  AND changelog_url LIKE '{%';

-- 3) docker_images: per-image watch settings and check bookkeeping for the
--    registry sweep. docker_images already carries digest/last_checked/source.
ALTER TABLE docker_images
    ADD COLUMN IF NOT EXISTS watch_mode TEXT NOT NULL DEFAULT 'auto',  -- 'auto'|'tag'|'digest'|'ignored'
    ADD COLUMN IF NOT EXISTS tag_include_regex TEXT,
    ADD COLUMN IF NOT EXISTS tag_exclude_regex TEXT,
    ADD COLUMN IF NOT EXISTS last_error TEXT,
    ADD COLUMN IF NOT EXISTS error_count INTEGER NOT NULL DEFAULT 0;

-- 4) Registry credentials (global, not per-host). secret_enc holds the
--    util.Encryption "iv:authTag:ciphertext" hex string, same pattern as the
--    OIDC client secret and settings.ai_api_key.
CREATE TABLE IF NOT EXISTS docker_registries (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    url TEXT NOT NULL,
    username TEXT,
    secret_enc TEXT,
    created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(url)
);
