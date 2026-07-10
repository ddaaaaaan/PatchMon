package queue

import (
	"context"
	"fmt"
	"log/slog"

	hostctx "github.com/PatchMon/PatchMon/server-source-code/internal/context"
	"github.com/PatchMon/PatchMon/server-source-code/internal/database"
	"github.com/PatchMon/PatchMon/server-source-code/internal/dockerupdates"
	"github.com/PatchMon/PatchMon/server-source-code/internal/notifications"
	"github.com/PatchMon/PatchMon/server-source-code/internal/util"
	"github.com/hibiken/asynq"
)

// DockerRegistryCheckHandler handles docker-registry-check jobs: the
// server-side sweep that compares running image versions against their
// registries.
type DockerRegistryCheckHandler struct {
	defaultDB *database.DB
	poolCache *hostctx.PoolCache
	emit      *notifications.Emitter
	svc       *dockerupdates.Service
	log       *slog.Logger
}

// NewDockerRegistryCheckHandler creates a docker registry check handler.
func NewDockerRegistryCheckHandler(defaultDB *database.DB, poolCache *hostctx.PoolCache, emit *notifications.Emitter, enc *util.Encryption, log *slog.Logger) *DockerRegistryCheckHandler {
	return &DockerRegistryCheckHandler{
		defaultDB: defaultDB,
		poolCache: poolCache,
		emit:      emit,
		svc:       &dockerupdates.Service{Log: log, Enc: enc},
		log:       log,
	}
}

// ProcessTask implements asynq.Handler.
func (h *DockerRegistryCheckHandler) ProcessTask(ctx context.Context, t *asynq.Task) error {
	if len(t.Payload()) > 0 {
		d := resolveDBFromPayload(ctx, t.Payload(), h.defaultDB, h.poolCache)
		th := tenantHostFromPayload(t.Payload())
		return h.sweepDB(ctx, d, th)
	}
	forEachDB(ctx, h.defaultDB, h.poolCache, func(ctx context.Context, d *database.DB, host string) {
		if err := h.sweepDB(ctx, d, host); err != nil {
			h.log.Warn("docker registry check failed", "host", host, "error", err)
		}
	})
	h.log.Info("docker registry check completed")
	return nil
}

func (h *DockerRegistryCheckHandler) sweepDB(ctx context.Context, d *database.DB, tenantHost string) error {
	stats, err := h.svc.Sweep(ctx, d)
	if err != nil {
		return err
	}
	if stats.Updates > 0 && h.emit != nil {
		// Same event type the agent ingest path emits, so existing
		// notification routes and automations keep working. Fleet-level:
		// no single host reference.
		h.emit.EmitEvent(ctx, d, tenantHost, notifications.Event{
			Type:          "container_image_update_available",
			Severity:      "informational",
			Title:         "Docker Image Updates - Registry Check",
			Message:       fmt.Sprintf("%d Docker image update(s) found by the registry version check.", stats.Updates),
			ReferenceType: "host",
			ReferenceID:   "",
			Metadata: map[string]interface{}{
				"updates_found":  stats.Updates,
				"images_checked": stats.Checked,
				"check_errors":   stats.Errors,
				"source":         "registry_check",
			},
		})
	}
	return nil
}
