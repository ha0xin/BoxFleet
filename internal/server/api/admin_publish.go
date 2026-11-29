package api

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/haoxin/boxfleet/internal/server/db"
	"github.com/haoxin/boxfleet/internal/server/render"
)

type adminConfigChange struct {
	Node           string `json:"node"`
	TargetHash     string `json:"target_hash"`
	RenderedHash   string `json:"rendered_hash"`
	TargetVersion  string `json:"target_version"`
	TargetConfig   string `json:"target_config"`
	RenderedConfig string `json:"rendered_config"`
}

type adminConfigPublishResult struct {
	Node    string `json:"node"`
	ID      string `json:"id"`
	Version int64  `json:"version"`
	Hash    string `json:"hash"`
	Created bool   `json:"created"`
}

func adminRenderConfigHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := render.RenderNodeConfig(r.Context(), store, chi.URLParam(r, "node"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
		_, _ = w.Write([]byte("\n"))
	}
}

func adminPublishConfigHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeName := chi.URLParam(r, "node")
		raw, err := render.RenderNodeConfig(r.Context(), store, nodeName)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		published, err := store.PublishConfig(r.Context(), nodeName, raw)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, map[string]any{
			"id":      published.ConfigVersion.ID,
			"version": published.ConfigVersion.Version,
			"hash":    published.ConfigVersion.ConfigHash,
			"created": published.Created,
		})
	}
}

func adminConfigChangesHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		changes, err := configChanges(r.Context(), store)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, map[string]any{"changed": changes})
	}
}

func adminPublishChangedConfigsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		changes, err := configChanges(r.Context(), store)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		results := make([]adminConfigPublishResult, 0, len(changes))
		for _, change := range changes {
			raw, err := render.RenderNodeConfig(r.Context(), store, change.Node)
			if err != nil {
				writeAdminError(w, err)
				return
			}
			published, err := store.PublishConfig(r.Context(), change.Node, raw)
			if err != nil {
				writeAdminError(w, err)
				return
			}
			results = append(results, adminConfigPublishResult{
				Node:    change.Node,
				ID:      published.ConfigVersion.ID,
				Version: published.ConfigVersion.Version,
				Hash:    published.ConfigVersion.ConfigHash,
				Created: published.Created,
			})
		}
		writeJSON(w, map[string]any{"published": results})
	}
}

func configChanges(ctx context.Context, store *db.DB) ([]adminConfigChange, error) {
	nodes, err := store.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	statuses, err := store.ListNodeConfigStatuses(ctx)
	if err != nil {
		return nil, err
	}
	statusByNode := make(map[string]db.NodeConfigStatus, len(statuses))
	for _, status := range statuses {
		statusByNode[status.NodeID] = status
	}
	changes := make([]adminConfigChange, 0)
	for _, node := range nodes {
		// Only disabled nodes are skipped: a disabled node is served the
		// no-inbound config directly. Pending nodes (enrolled, awaiting first
		// heartbeat) and degraded nodes are still rendered/published so their
		// agent pulls the right target as soon as it polls — otherwise Apply
		// would silently skip a freshly enrolled node.
		if node.Status == "disabled" {
			continue
		}
		raw, err := render.RenderNodeConfig(ctx, store, node.Name)
		if err != nil {
			return nil, err
		}
		renderedHash := db.SHA256Hex(raw)
		status := statusByNode[node.ID]
		targetHash := ""
		if status.TargetConfigHash.Valid {
			targetHash = status.TargetConfigHash.String
		}
		if targetHash == renderedHash {
			continue
		}
		targetConfig := ""
		if status.TargetConfigVersionID.Valid {
			target, err := store.GetTargetConfig(ctx, node.Name)
			if err != nil {
				return nil, err
			}
			targetConfig = target.ConfigJson
		}
		changes = append(changes, adminConfigChange{
			Node:           node.Name,
			TargetHash:     targetHash,
			RenderedHash:   renderedHash,
			TargetVersion:  nullInt(status.TargetVersion),
			TargetConfig:   targetConfig,
			RenderedConfig: string(raw),
		})
	}
	return changes, nil
}
