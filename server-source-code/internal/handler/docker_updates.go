package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/PatchMon/PatchMon/server-source-code/internal/queue"
	"github.com/PatchMon/PatchMon/server-source-code/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynq"
)

// DockerUpdatesHandler serves the docker image version check API: update
// findings, manual sweep trigger, per-image watch settings, and registry
// credentials.
type DockerUpdatesHandler struct {
	docker      *store.DockerStore
	registries  *store.DockerRegistriesStore
	queueClient *asynq.Client
	log         *slog.Logger
}

// NewDockerUpdatesHandler creates a docker updates handler.
func NewDockerUpdatesHandler(docker *store.DockerStore, registries *store.DockerRegistriesStore, queueClient *asynq.Client, log *slog.Logger) *DockerUpdatesHandler {
	return &DockerUpdatesHandler{docker: docker, registries: registries, queueClient: queueClient, log: log}
}

// ListUpdates handles GET /docker/updates.
func (h *DockerUpdatesHandler) ListUpdates(w http.ResponseWriter, r *http.Request) {
	page := parseIntQuery(r, "page", 1)
	limit := parseIntQuery(r, "limit", 50)
	updates, total, err := h.docker.ListUpdates(r.Context(), page, limit)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to fetch image updates")
		return
	}
	pages := (total + limit - 1) / limit
	if pages < 1 {
		pages = 1
	}
	JSON(w, http.StatusOK, map[string]interface{}{
		"updates": updates,
		"pagination": map[string]interface{}{
			"page":       page,
			"limit":      limit,
			"total":      total,
			"totalPages": pages,
		},
	})
}

// Summary handles GET /docker/updates/summary.
func (h *DockerUpdatesHandler) Summary(w http.ResponseWriter, r *http.Request) {
	summary, err := h.docker.UpdatesSummary(r.Context())
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to fetch updates summary")
		return
	}
	JSON(w, http.StatusOK, summary)
}

// TriggerCheck handles POST /docker/updates/check: enqueues a manual sweep.
func (h *DockerUpdatesHandler) TriggerCheck(w http.ResponseWriter, r *http.Request) {
	if h.queueClient == nil {
		Error(w, http.StatusServiceUnavailable, "Queue service unavailable")
		return
	}
	task, err := queue.NewDockerRegistryCheckTask(hostFromRequest(r))
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to create task")
		return
	}
	info, err := h.queueClient.Enqueue(task)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to enqueue registry check")
		return
	}
	JSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Registry version check queued",
		"jobId":   info.ID,
	})
}

type watchSettingsReq struct {
	WatchMode       string `json:"watch_mode"`
	TagIncludeRegex string `json:"tag_include_regex"`
	TagExcludeRegex string `json:"tag_exclude_regex"`
}

// UpdateWatchSettings handles PATCH /docker/images/{id}/watch.
func (h *DockerUpdatesHandler) UpdateWatchSettings(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		Error(w, http.StatusBadRequest, "Image ID is required")
		return
	}
	var req watchSettingsReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.WatchMode == "" {
		req.WatchMode = "auto"
	}
	if err := h.docker.SetImageWatchSettings(r.Context(), id, req.WatchMode, req.TagIncludeRegex, req.TagExcludeRegex); err != nil {
		Error(w, http.StatusBadRequest, err.Error())
		return
	}
	JSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "Watch settings updated"})
}

// ListRegistries handles GET /docker/registries (secrets redacted).
func (h *DockerUpdatesHandler) ListRegistries(w http.ResponseWriter, r *http.Request) {
	regs, err := h.registries.List(r.Context())
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to fetch registries")
		return
	}
	JSON(w, http.StatusOK, map[string]interface{}{"registries": regs})
}

type registryReq struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Username string `json:"username"`
	Secret   string `json:"secret"`
}

// CreateRegistry handles POST /docker/registries.
func (h *DockerUpdatesHandler) CreateRegistry(w http.ResponseWriter, r *http.Request) {
	var req registryReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.Name == "" || req.URL == "" {
		Error(w, http.StatusBadRequest, "name and url are required")
		return
	}
	reg, err := h.registries.Create(r.Context(), req.Name, req.URL, req.Username, req.Secret)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to create registry")
		return
	}
	JSON(w, http.StatusCreated, reg)
}

// UpdateRegistry handles PUT /docker/registries/{id}. An empty secret keeps
// the stored one.
func (h *DockerUpdatesHandler) UpdateRegistry(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		Error(w, http.StatusBadRequest, "Registry ID is required")
		return
	}
	var req registryReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if req.Name == "" || req.URL == "" {
		Error(w, http.StatusBadRequest, "name and url are required")
		return
	}
	if err := h.registries.Update(r.Context(), id, req.Name, req.URL, req.Username, req.Secret); err != nil {
		Error(w, http.StatusInternalServerError, "Failed to update registry")
		return
	}
	JSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "Registry updated"})
}

// DeleteRegistry handles DELETE /docker/registries/{id}.
func (h *DockerUpdatesHandler) DeleteRegistry(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		Error(w, http.StatusBadRequest, "Registry ID is required")
		return
	}
	if err := h.registries.Delete(r.Context(), id); err != nil {
		Error(w, http.StatusInternalServerError, "Failed to delete registry")
		return
	}
	JSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "Registry deleted"})
}
