package api

import (
	"github.com/go-chi/chi/v5"

	"github.com/haoxin/boxfleet/internal/server/db"
)

// registerTelemetryRoutes mounts the bucketed telemetry series and service
// classification views. It is called from inside the admin route group, so
// every route here inherits adminAuthMiddleware.
func registerTelemetryRoutes(r chi.Router, store *db.DB) {
	r.Get("/traffic/series", adminTrafficSeriesHandler(store))
	r.Get("/network-events/series", adminNetworkEventSeriesHandler(store))
	r.Get("/network-events/services", adminNetworkEventServicesHandler(store))
	r.Get("/network-events/hosts", adminNetworkEventHostsHandler(store))
	r.Get("/network-events/active", adminActiveConnectionsHandler(store))
}
