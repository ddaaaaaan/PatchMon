package store

import (
	"context"
	"errors"
	"time"

	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/dockerupdates/registry"
	"github.com/PatchMon/PatchMon/server-source-code/internal/pgtime"
	"github.com/PatchMon/PatchMon/server-source-code/internal/util"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// DockerRegistriesStore manages registry credentials for the docker image
// version check. Secrets are encrypted at rest with the shared
// util.Encryption pattern (same as the OIDC client secret) and are never
// returned by List/Get — only CredentialForHost decrypts, for the sweep.
type DockerRegistriesStore struct {
	db  database.DBProvider
	enc *util.Encryption
}

// NewDockerRegistriesStore creates a new docker registries store. enc may be
// nil only in tests; Create/Update then reject secrets.
func NewDockerRegistriesStore(db database.DBProvider, enc *util.Encryption) *DockerRegistriesStore {
	return &DockerRegistriesStore{db: db, enc: enc}
}

// DockerRegistry is the redacted representation exposed to the API layer.
type DockerRegistry struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Username  string    `json:"username"`
	HasSecret bool      `json:"has_secret"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func redact(row db.DockerRegistry) DockerRegistry {
	out := DockerRegistry{
		ID:        row.ID,
		Name:      row.Name,
		URL:       row.Url,
		HasSecret: row.SecretEnc != nil && *row.SecretEnc != "",
		CreatedAt: row.CreatedAt.Time,
		UpdatedAt: row.UpdatedAt.Time,
	}
	if row.Username != nil {
		out.Username = *row.Username
	}
	return out
}

// List returns all registry credential entries, secrets redacted.
func (s *DockerRegistriesStore) List(ctx context.Context) ([]DockerRegistry, error) {
	rows, err := s.db.DB(ctx).Queries.ListDockerRegistries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DockerRegistry, 0, len(rows))
	for _, r := range rows {
		out = append(out, redact(r))
	}
	return out, nil
}

// Create stores a new registry credential entry. secret is the plaintext
// password/token; empty means anonymous-with-known-host (still useful to
// pin a display name to a URL).
func (s *DockerRegistriesStore) Create(ctx context.Context, name, url, username, secret string) (DockerRegistry, error) {
	var secretEnc *string
	if secret != "" {
		if s.enc == nil {
			return DockerRegistry{}, errors.New("encryption unavailable")
		}
		enc, err := s.enc.Encrypt(secret)
		if err != nil {
			return DockerRegistry{}, err
		}
		secretEnc = &enc
	}
	var usernamePtr *string
	if username != "" {
		usernamePtr = &username
	}
	row, err := s.db.DB(ctx).Queries.CreateDockerRegistry(ctx, db.CreateDockerRegistryParams{
		ID:        uuid.New().String(),
		Name:      name,
		Url:       registry.NormalizeHost(url),
		Username:  usernamePtr,
		SecretEnc: secretEnc,
		CreatedAt: pgtime.Now(),
	})
	if err != nil {
		return DockerRegistry{}, err
	}
	return redact(row), nil
}

// Update modifies a registry entry. An empty secret keeps the stored one
// (COALESCE in the query); pass a new secret to rotate it.
func (s *DockerRegistriesStore) Update(ctx context.Context, id, name, url, username, secret string) error {
	var secretEnc *string
	if secret != "" {
		if s.enc == nil {
			return errors.New("encryption unavailable")
		}
		enc, err := s.enc.Encrypt(secret)
		if err != nil {
			return err
		}
		secretEnc = &enc
	}
	var usernamePtr *string
	if username != "" {
		usernamePtr = &username
	}
	return s.db.DB(ctx).Queries.UpdateDockerRegistry(ctx, db.UpdateDockerRegistryParams{
		ID:        id,
		Name:      name,
		Url:       registry.NormalizeHost(url),
		Username:  usernamePtr,
		SecretEnc: secretEnc,
		UpdatedAt: pgtime.Now(),
	})
}

// Delete removes a registry entry.
func (s *DockerRegistriesStore) Delete(ctx context.Context, id string) error {
	return s.db.DB(ctx).Queries.DeleteDockerRegistry(ctx, id)
}

// CredentialForHost implements registry.CredentialSource: it returns the
// decrypted credential for a normalized registry host, or (nil, nil) for
// anonymous access when no entry matches.
func (s *DockerRegistriesStore) CredentialForHost(ctx context.Context, host string) (*registry.Credential, error) {
	row, err := s.db.DB(ctx).Queries.GetDockerRegistryByURL(ctx, registry.NormalizeHost(host))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if row.SecretEnc == nil || *row.SecretEnc == "" {
		return nil, nil
	}
	if s.enc == nil {
		return nil, errors.New("encryption unavailable")
	}
	secret, err := s.enc.Decrypt(*row.SecretEnc)
	if err != nil {
		return nil, err
	}
	cred := &registry.Credential{Secret: secret}
	if row.Username != nil {
		cred.Username = *row.Username
	}
	return cred, nil
}
