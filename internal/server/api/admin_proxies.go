package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/haoxin/boxfleet/internal/secret"
	"github.com/haoxin/boxfleet/internal/server/db"
)

type adminProxiesPage struct {
	Proxies []adminProxy `json:"proxies"`
	Total   int64        `json:"total"`
	Limit   int64        `json:"limit"`
	Offset  int64        `json:"offset"`
}

type adminProxy struct {
	ID                string  `json:"id"`
	NodeName          string  `json:"node_name"`
	Name              string  `json:"name"`
	Protocol          string  `json:"protocol"`
	Listen            string  `json:"listen"`
	ListenPort        int     `json:"listen_port"`
	Transport         string  `json:"transport"`
	Enabled           bool    `json:"enabled"`
	TrafficMultiplier float64 `json:"traffic_multiplier"`
	DirectPublish     bool    `json:"direct_publish"`
	ShortID           string  `json:"short_id"`
	SettingsJSON      string  `json:"settings_json"`
	InboundRulesJSON  string  `json:"inbound_rules_json"`
	OutboundRulesJSON string  `json:"outbound_rules_json"`
	RouteRulesJSON    string  `json:"route_rules_json"`
	DeletedAt         string  `json:"deleted_at"`
	CreatedAt         string  `json:"created_at"`
	UpdatedAt         string  `json:"updated_at"`
}

type adminProxyPayload struct {
	// For PATCH, omitted and null fields both mean "leave the existing value".
	Name              string   `json:"name"`
	ShortID           *string  `json:"short_id"`
	Protocol          string   `json:"protocol"`
	Listen            *string  `json:"listen"`
	ListenPort        *int     `json:"listen_port"`
	Transport         *string  `json:"transport"`
	Enabled           *bool    `json:"enabled"`
	TrafficMultiplier *float64 `json:"traffic_multiplier"`
	SettingsJSON      *string  `json:"settings_json"`
	InboundRulesJSON  *string  `json:"inbound_rules_json"`
	OutboundRulesJSON *string  `json:"outbound_rules_json"`
	RouteRulesJSON    *string  `json:"route_rules_json"`
	DirectPublish     *bool    `json:"direct_publish"`
}

func adminProxiesHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if adminPageRequested(r) {
			page, err := store.ListProxiesPage(r.Context(), db.ProxyFilter{
				Search:    strings.TrimSpace(r.URL.Query().Get("search")),
				NodeName:  strings.TrimSpace(r.URL.Query().Get("node")),
				Enabled:   strings.TrimSpace(r.URL.Query().Get("enabled")),
				Deleted:   deletedFilter(r),
				Sort:      strings.TrimSpace(r.URL.Query().Get("sort")),
				Direction: strings.TrimSpace(r.URL.Query().Get("direction")),
				Limit:     queryLimit(r, 50),
				Offset:    queryOffset(r),
			})
			if err != nil {
				writeAdminError(w, err)
				return
			}
			writeJSON(w, adminProxiesPage{
				Proxies: adminProxies(page.Proxies),
				Total:   page.Total,
				Limit:   page.Limit,
				Offset:  page.Offset,
			})
			return
		}
		proxies, err := store.ListProxies(r.Context(), "")
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminProxies(proxies))
	}
}

func adminNodeProxiesHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if adminPageRequested(r) {
			page, err := store.ListProxiesPage(r.Context(), db.ProxyFilter{
				Search:    strings.TrimSpace(r.URL.Query().Get("search")),
				NodeName:  chi.URLParam(r, "node"),
				Enabled:   strings.TrimSpace(r.URL.Query().Get("enabled")),
				Deleted:   deletedFilter(r),
				Sort:      strings.TrimSpace(r.URL.Query().Get("sort")),
				Direction: strings.TrimSpace(r.URL.Query().Get("direction")),
				Limit:     queryLimit(r, 50),
				Offset:    queryOffset(r),
			})
			if err != nil {
				writeAdminError(w, err)
				return
			}
			writeJSON(w, adminProxiesPage{
				Proxies: adminProxies(page.Proxies),
				Total:   page.Total,
				Limit:   page.Limit,
				Offset:  page.Offset,
			})
			return
		}
		proxies, err := store.ListProxies(r.Context(), chi.URLParam(r, "node"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminProxies(proxies))
	}
}

func adminCreateProxyHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var payload adminProxyPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if payload.Protocol == "" {
			payload.Protocol = db.ProtocolVLESSReality
		}
		settingsJSON, err := proxySettingsJSON(payload)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		enabled := true
		if payload.Enabled != nil {
			enabled = *payload.Enabled
		}
		multiplier := 1.0
		if payload.TrafficMultiplier != nil {
			multiplier = *payload.TrafficMultiplier
		}
		proxy, err := store.CreateProxy(r.Context(), db.CreateProxyParams{
			NodeName:          chi.URLParam(r, "node"),
			Name:              payload.Name,
			Protocol:          payload.Protocol,
			Listen:            stringValue(payload.Listen, ""),
			ListenPort:        intValue(payload.ListenPort, 0),
			Transport:         stringValue(payload.Transport, ""),
			Enabled:           enabled,
			TrafficMultiplier: multiplier,
			SettingsJSON:      settingsJSON,
			InboundRulesJSON:  stringValue(payload.InboundRulesJSON, ""),
			OutboundRulesJSON: stringValue(payload.OutboundRulesJSON, ""),
			RouteRulesJSON:    stringValue(payload.RouteRulesJSON, ""),
			DirectPublish:     payload.DirectPublish,
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminProxyFromDB(proxy))
	}
}

func adminUpdateProxyHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		existing, err := store.GetProxy(r.Context(), chi.URLParam(r, "node"), chi.URLParam(r, "proxy"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		var payload adminProxyPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		enabled := existing.Enabled
		if payload.Enabled != nil {
			enabled = *payload.Enabled
		}
		multiplier := existing.TrafficMultiplier
		if payload.TrafficMultiplier != nil {
			multiplier = *payload.TrafficMultiplier
		}
		settingsJSON := existing.SettingsJSON
		if payload.SettingsJSON != nil || payload.ShortID != nil {
			payload.Protocol = existing.Protocol
			if payload.SettingsJSON == nil {
				payload.SettingsJSON = &existing.SettingsJSON
			}
			var err error
			settingsJSON, err = proxySettingsJSON(payload)
			if err != nil {
				writeAdminError(w, err)
				return
			}
		}
		name := existing.Name
		if strings.TrimSpace(payload.Name) != "" {
			name = payload.Name
		}
		proxy, err := store.UpdateProxyByName(r.Context(), chi.URLParam(r, "node"), chi.URLParam(r, "proxy"), db.UpdateProxyParams{
			NodeName:          existing.NodeName,
			Name:              name,
			Listen:            stringValue(payload.Listen, existing.Listen),
			ListenPort:        intValue(payload.ListenPort, existing.ListenPort),
			Transport:         stringValue(payload.Transport, existing.Transport),
			Enabled:           enabled,
			TrafficMultiplier: multiplier,
			SettingsJSON:      settingsJSON,
			InboundRulesJSON:  stringValue(payload.InboundRulesJSON, existing.InboundRulesJSON),
			OutboundRulesJSON: stringValue(payload.OutboundRulesJSON, existing.OutboundRulesJSON),
			RouteRulesJSON:    stringValue(payload.RouteRulesJSON, existing.RouteRulesJSON),
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		if payload.DirectPublish != nil {
			if _, err := store.SetProxyDirectPublication(r.Context(), proxy.ID, *payload.DirectPublish); err != nil {
				writeAdminError(w, err)
				return
			}
			proxy.DirectPublish = *payload.DirectPublish
		}
		writeJSON(w, adminProxyFromDB(proxy))
	}
}

func adminDeleteProxyHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		proxy, err := store.SoftDeleteProxy(r.Context(), chi.URLParam(r, "node"), chi.URLParam(r, "proxy"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminProxyFromDB(proxy))
	}
}

func adminRestoreProxyHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		proxy, err := store.RestoreProxy(r.Context(), chi.URLParam(r, "node"), chi.URLParam(r, "proxy"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminProxyFromDB(proxy))
	}
}

func adminProxies(proxies []db.Proxy) []adminProxy {
	out := make([]adminProxy, 0, len(proxies))
	for _, proxy := range proxies {
		out = append(out, adminProxyFromDB(proxy))
	}
	return out
}

func adminProxyFromDB(proxy db.Proxy) adminProxy {
	return adminProxy{
		ID:                proxy.ID,
		NodeName:          proxy.NodeName,
		Name:              proxy.Name,
		Protocol:          proxy.Protocol,
		Listen:            proxy.Listen,
		ListenPort:        proxy.ListenPort,
		Transport:         proxy.Transport,
		Enabled:           proxy.Enabled,
		TrafficMultiplier: proxy.TrafficMultiplier,
		DirectPublish:     proxy.DirectPublish,
		ShortID:           proxyShortID(proxy.SettingsJSON),
		SettingsJSON:      proxy.SettingsJSON,
		InboundRulesJSON:  proxy.InboundRulesJSON,
		OutboundRulesJSON: proxy.OutboundRulesJSON,
		RouteRulesJSON:    proxy.RouteRulesJSON,
		DeletedAt:         nullString(proxy.DeletedAt),
		CreatedAt:         proxy.CreatedAt,
		UpdatedAt:         proxy.UpdatedAt,
	}
}

func proxyShortID(settingsJSON string) string {
	var settings struct {
		ShortID string `json:"short_id"`
	}
	if err := json.Unmarshal([]byte(settingsJSON), &settings); err != nil {
		return ""
	}
	return settings.ShortID
}

func proxySettingsJSON(payload adminProxyPayload) (string, error) {
	settingsJSON := ""
	if payload.SettingsJSON != nil {
		settingsJSON = strings.TrimSpace(*payload.SettingsJSON)
	}
	if settingsJSON != "" && payload.Protocol != db.ProtocolVLESSReality {
		if !json.Valid([]byte(settingsJSON)) {
			return "", errInvalidJSON("settings_json")
		}
		return settingsJSON, nil
	}
	if payload.Protocol != db.ProtocolVLESSReality {
		return "{}", nil
	}
	settings := map[string]any{}
	if settingsJSON != "" {
		if err := json.Unmarshal([]byte(settingsJSON), &settings); err != nil {
			return "", errInvalidJSON("settings_json")
		}
	}
	serverName, _ := settings["server_name"].(string)
	serverName = strings.TrimSpace(serverName)
	if serverName == "" {
		serverName = "www.amazon.com"
	}
	handshakeServer, _ := settings["handshake_server"].(string)
	handshakeServer = strings.TrimSpace(handshakeServer)
	if handshakeServer == "" {
		handshakeServer = serverName
	}
	if _, ok := settings["handshake_port"]; !ok {
		settings["handshake_port"] = 443
	}
	privateKey, _ := settings["reality_private_key"].(string)
	publicKey, _ := settings["reality_public_key"].(string)
	if strings.TrimSpace(privateKey) == "" || strings.TrimSpace(publicKey) == "" {
		keyPair, err := secret.RealityKeyPairX25519()
		if err != nil {
			return "", err
		}
		settings["reality_private_key"] = keyPair.PrivateKey
		settings["reality_public_key"] = keyPair.PublicKey
	}
	shortID := ""
	if existing, ok := settings["short_id"].(string); ok {
		shortID = existing
	}
	if payload.ShortID != nil {
		shortID = *payload.ShortID
	}
	normalizedShortID, err := db.NormalizeRealityShortID(shortID)
	if err != nil {
		return "", err
	}
	settings["short_id"] = normalizedShortID
	settings["server_name"] = serverName
	settings["handshake_server"] = handshakeServer
	raw, err := json.Marshal(settings)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
