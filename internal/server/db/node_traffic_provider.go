package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	store "github.com/haoxin/boxfleet/internal/server/store/sqlc"
)

const (
	TrafficProviderKiwiVM = "kiwivm"

	defaultKiwiVMBaseURL        = "https://api.64clouds.com/v1"
	trafficProviderHTTPTimeout  = 12 * time.Second
	trafficProviderSyncInterval = 15 * time.Minute
	trafficProviderStaleAfter   = 14 * time.Minute
)

// NodeTrafficProviderInput is the write payload accepted by PATCH /api/admin/nodes/{node}.
type NodeTrafficProviderInput struct {
	Provider string `json:"provider"`
	VEID     string `json:"veid,omitempty"`
	// APIKey is optional when updating an existing provider configuration:
	// leaving it empty preserves the previously stored secret.
	APIKey string `json:"api_key,omitempty"`
}

// NodeTrafficProviderStatus is the sanitized read representation returned to the admin UI.
// Secrets such as api_key are never included.
type NodeTrafficProviderStatus struct {
	Provider       string  `json:"provider"`
	VEID           string  `json:"veid,omitempty"`
	HasAPIKey      bool    `json:"has_api_key"`
	LastSyncedAt   string  `json:"last_synced_at,omitempty"`
	LastError      string  `json:"last_error,omitempty"`
	QuotaBytes     int64   `json:"quota_bytes,omitempty"`
	UsedBytes      int64   `json:"used_bytes,omitempty"`
	ResetAt        string  `json:"reset_at,omitempty"`
	Plan           string  `json:"plan,omitempty"`
	NodeDatacenter string  `json:"node_datacenter,omitempty"`
	NodeLocation   string  `json:"node_location,omitempty"`
	DataMultiplier float64 `json:"data_multiplier,omitempty"`
	Suspended      bool    `json:"suspended,omitempty"`
}

type kiwiVMConfig struct {
	VEID   string `json:"veid"`
	APIKey string `json:"api_key"`
}

type kiwiVMMeta struct {
	Plan           string  `json:"plan,omitempty"`
	NodeDatacenter string  `json:"node_datacenter,omitempty"`
	NodeLocation   string  `json:"node_location,omitempty"`
	DataMultiplier float64 `json:"data_multiplier,omitempty"`
	Suspended      bool    `json:"suspended,omitempty"`
}

type kiwiVMServiceInfo struct {
	Error                 int     `json:"error"`
	Message               string  `json:"message"`
	Plan                  string  `json:"plan"`
	PlanMonthlyData       int64   `json:"plan_monthly_data"`
	MonthlyDataMultiplier float64 `json:"monthly_data_multiplier"`
	DataCounter           int64   `json:"data_counter"`
	DataNextReset         int64   `json:"data_next_reset"`
	NodeLocation          string  `json:"node_location"`
	NodeDatacenter        string  `json:"node_datacenter"`
	Suspended             bool    `json:"suspended"`
}

type providerSyncSnapshot struct {
	QuotaBytes int64
	UsedBytes  int64
	ResetAt    string
	MetaJSON   string
}

func (db *DB) providerBaseURLKiwiVM() string {
	if strings.TrimSpace(db.kiwiVMBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(db.kiwiVMBaseURL), "/")
	}
	return defaultKiwiVMBaseURL
}

func (db *DB) providerClient() *http.Client {
	if db.providerHTTPClient != nil {
		return db.providerHTTPClient
	}
	return &http.Client{Timeout: trafficProviderHTTPTimeout}
}

func sanitizeProviderRequestError(err error) string {
	if err == nil {
		return ""
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		return fmt.Sprintf("request failed: %v", urlErr.Err)
	}
	return err.Error()
}

func fetchKiwiVMServiceInfo(ctx context.Context, baseURL string, client *http.Client, veid, apiKey string) (providerSyncSnapshot, error) {
	reqCtx, cancel := context.WithTimeout(ctx, trafficProviderHTTPTimeout)
	defer cancel()

	endpoint := fmt.Sprintf("%s/getServiceInfo?veid=%s&api_key=%s",
		strings.TrimRight(baseURL, "/"),
		url.QueryEscape(veid),
		url.QueryEscape(apiKey),
	)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return providerSyncSnapshot{}, errors.New("invalid kiwivm request")
	}
	req.Header.Set("User-Agent", "BoxFleet/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return providerSyncSnapshot{}, fmt.Errorf("kiwivm %s", sanitizeProviderRequestError(err))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return providerSyncSnapshot{}, fmt.Errorf("kiwivm read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return providerSyncSnapshot{}, fmt.Errorf("kiwivm HTTP %d", resp.StatusCode)
	}

	var info kiwiVMServiceInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return providerSyncSnapshot{}, fmt.Errorf("kiwivm invalid JSON response: %w", err)
	}
	if info.Error != 0 {
		msg := strings.TrimSpace(info.Message)
		if msg == "" {
			msg = "API returned error"
		}
		return providerSyncSnapshot{}, fmt.Errorf("kiwivm error %d: %s", info.Error, msg)
	}

	mult := info.MonthlyDataMultiplier
	if mult <= 0 || math.IsNaN(mult) || math.IsInf(mult, 0) {
		mult = 1
	}
	quotaBytes := max(int64(0), int64(math.Round(float64(info.PlanMonthlyData)*mult)))
	usedBytes := max(int64(0), int64(math.Round(float64(info.DataCounter)*mult)))
	resetAt := ""
	if info.DataNextReset > 0 {
		resetAt = time.Unix(info.DataNextReset, 0).UTC().Format(time.RFC3339)
	}

	meta := kiwiVMMeta{
		Plan:           strings.TrimSpace(info.Plan),
		NodeDatacenter: strings.TrimSpace(info.NodeDatacenter),
		NodeLocation:   strings.TrimSpace(info.NodeLocation),
		DataMultiplier: mult,
		Suspended:      info.Suspended,
	}
	metaRaw, err := json.Marshal(meta)
	if err != nil {
		return providerSyncSnapshot{}, err
	}
	return providerSyncSnapshot{
		QuotaBytes: quotaBytes,
		UsedBytes:  usedBytes,
		ResetAt:    resetAt,
		MetaJSON:   string(metaRaw),
	}, nil
}

func decodeNodeTrafficProviderStatus(row store.NodeTrafficProvider) NodeTrafficProviderStatus {
	status := NodeTrafficProviderStatus{
		Provider:     row.Provider,
		LastSyncedAt: row.LastSyncedAt,
		LastError:    row.LastError,
		QuotaBytes:   row.ProviderQuotaBytes,
		UsedBytes:    row.ProviderUsedBytes,
		ResetAt:      row.ProviderResetAt,
	}
	if row.Provider == TrafficProviderKiwiVM {
		var cfg kiwiVMConfig
		if json.Unmarshal([]byte(row.ConfigJson), &cfg) == nil {
			status.VEID = cfg.VEID
			status.HasAPIKey = strings.TrimSpace(cfg.APIKey) != ""
		}
		var meta kiwiVMMeta
		if json.Unmarshal([]byte(row.ProviderMetaJson), &meta) == nil {
			status.Plan = meta.Plan
			status.NodeDatacenter = meta.NodeDatacenter
			status.NodeLocation = meta.NodeLocation
			status.DataMultiplier = meta.DataMultiplier
			status.Suspended = meta.Suspended
		}
	}
	return status
}

func (db *DB) ListNodeTrafficProviders(ctx context.Context) (map[string]NodeTrafficProviderStatus, error) {
	rows, err := db.q.ListNodeTrafficProviders(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]NodeTrafficProviderStatus, len(rows))
	for _, row := range rows {
		out[row.NodeID] = decodeNodeTrafficProviderStatus(row)
	}
	return out, nil
}

func (db *DB) listNodeTrafficProviderRows(ctx context.Context) (map[string]store.NodeTrafficProvider, error) {
	rows, err := db.q.ListNodeTrafficProviders(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]store.NodeTrafficProvider, len(rows))
	for _, row := range rows {
		out[row.NodeID] = row
	}
	return out, nil
}

// ConfigureNodeTrafficProvider creates, updates, or removes a node's provider
// traffic sync integration. When credentials are added or changed, it validates
// and fetches the initial snapshot from the provider immediately.
func (db *DB) ConfigureNodeTrafficProvider(ctx context.Context, nodeRef string, input NodeTrafficProviderInput) (*NodeTrafficProviderStatus, error) {
	node, err := db.GetNode(ctx, nodeRef)
	if err != nil {
		return nil, err
	}
	provider := strings.ToLower(strings.TrimSpace(input.Provider))
	if provider == "" || provider == "none" {
		if err := db.q.DeleteNodeTrafficProvider(ctx, node.ID); err != nil {
			return nil, err
		}
		return nil, nil
	}
	if provider != TrafficProviderKiwiVM {
		return nil, fmt.Errorf("unsupported traffic provider %q", input.Provider)
	}

	veid := strings.TrimSpace(input.VEID)
	if veid == "" {
		return nil, errors.New("kiwivm veid is required")
	}
	if strings.ContainsAny(veid, " \t\r\n") {
		return nil, errors.New("kiwivm veid must not contain whitespace")
	}

	var existing *store.NodeTrafficProvider
	if row, err := db.q.GetNodeTrafficProvider(ctx, node.ID); err == nil {
		existing = &row
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	apiKey := strings.TrimSpace(input.APIKey)
	unchangedSynced := false
	if apiKey == "" {
		if existing == nil || existing.Provider != TrafficProviderKiwiVM {
			return nil, errors.New("kiwivm api_key is required")
		}
		var prevCfg kiwiVMConfig
		if err := json.Unmarshal([]byte(existing.ConfigJson), &prevCfg); err != nil || strings.TrimSpace(prevCfg.APIKey) == "" {
			return nil, errors.New("kiwivm api_key is required")
		}
		apiKey = prevCfg.APIKey
		if prevCfg.VEID == veid && existing.LastSyncedAt != "" {
			unchangedSynced = true
		}
	}

	if unchangedSynced && existing != nil {
		status := decodeNodeTrafficProviderStatus(*existing)
		return &status, nil
	}

	snap, err := fetchKiwiVMServiceInfo(ctx, db.providerBaseURLKiwiVM(), db.providerClient(), veid, apiKey)
	if err != nil {
		return nil, err
	}

	cfgRaw, err := json.Marshal(kiwiVMConfig{VEID: veid, APIKey: apiKey})
	if err != nil {
		return nil, err
	}
	syncedAt := time.Now().UTC().Format(time.RFC3339)
	if err := db.q.UpsertNodeTrafficProvider(ctx, store.UpsertNodeTrafficProviderParams{
		NodeID:             node.ID,
		Provider:           TrafficProviderKiwiVM,
		ConfigJson:         string(cfgRaw),
		LastSyncedAt:       syncedAt,
		LastError:          "",
		ProviderQuotaBytes: snap.QuotaBytes,
		ProviderUsedBytes:  snap.UsedBytes,
		ProviderResetAt:    snap.ResetAt,
		ProviderMetaJson:   snap.MetaJSON,
	}); err != nil {
		return nil, err
	}

	row, err := db.q.GetNodeTrafficProvider(ctx, node.ID)
	if err != nil {
		return nil, err
	}
	status := decodeNodeTrafficProviderStatus(row)
	return &status, nil
}

// SyncNodeTrafficProvider immediately refreshes a node's traffic quota, usage,
// and next reset timestamp from its configured provider API.
func (db *DB) SyncNodeTrafficProvider(ctx context.Context, nodeRef string) (NodeTrafficProviderStatus, error) {
	node, err := db.GetNode(ctx, nodeRef)
	if err != nil {
		return NodeTrafficProviderStatus{}, err
	}
	row, err := db.q.GetNodeTrafficProvider(ctx, node.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return NodeTrafficProviderStatus{}, fmt.Errorf("node %q has no traffic provider configured", node.Name)
		}
		return NodeTrafficProviderStatus{}, err
	}
	return db.syncNodeTrafficProviderRow(ctx, row)
}

func (db *DB) syncNodeTrafficProviderRow(ctx context.Context, row store.NodeTrafficProvider) (NodeTrafficProviderStatus, error) {
	if row.Provider != TrafficProviderKiwiVM {
		err := fmt.Errorf("unsupported traffic provider %q", row.Provider)
		_ = db.q.UpdateNodeTrafficProviderError(ctx, store.UpdateNodeTrafficProviderErrorParams{
			LastError: err.Error(),
			NodeID:    row.NodeID,
		})
		return decodeNodeTrafficProviderStatus(row), err
	}
	var cfg kiwiVMConfig
	if err := json.Unmarshal([]byte(row.ConfigJson), &cfg); err != nil || cfg.VEID == "" || cfg.APIKey == "" {
		err := errors.New("stored kiwivm credentials are incomplete")
		_ = db.q.UpdateNodeTrafficProviderError(ctx, store.UpdateNodeTrafficProviderErrorParams{
			LastError: err.Error(),
			NodeID:    row.NodeID,
		})
		return decodeNodeTrafficProviderStatus(row), err
	}

	snap, err := fetchKiwiVMServiceInfo(ctx, db.providerBaseURLKiwiVM(), db.providerClient(), cfg.VEID, cfg.APIKey)
	if err != nil {
		_ = db.q.UpdateNodeTrafficProviderError(ctx, store.UpdateNodeTrafficProviderErrorParams{
			LastError: err.Error(),
			NodeID:    row.NodeID,
		})
		return decodeNodeTrafficProviderStatus(row), err
	}

	syncedAt := time.Now().UTC().Format(time.RFC3339)
	if err := db.q.UpdateNodeTrafficProviderSync(ctx, store.UpdateNodeTrafficProviderSyncParams{
		LastSyncedAt:       syncedAt,
		ProviderQuotaBytes: snap.QuotaBytes,
		ProviderUsedBytes:  snap.UsedBytes,
		ProviderResetAt:    snap.ResetAt,
		ProviderMetaJson:   snap.MetaJSON,
		NodeID:             row.NodeID,
	}); err != nil {
		return NodeTrafficProviderStatus{}, err
	}

	updated, err := db.q.GetNodeTrafficProvider(ctx, row.NodeID)
	if err != nil {
		return NodeTrafficProviderStatus{}, err
	}
	return decodeNodeTrafficProviderStatus(updated), nil
}

func providerNeedsSync(row store.NodeTrafficProvider, now time.Time) bool {
	if strings.TrimSpace(row.LastSyncedAt) == "" {
		return true
	}
	synced, err := time.Parse(time.RFC3339, row.LastSyncedAt)
	if err != nil || now.Sub(synced) >= trafficProviderStaleAfter {
		return true
	}
	if strings.TrimSpace(row.ProviderResetAt) != "" {
		if resetAt, err := time.Parse(time.RFC3339, row.ProviderResetAt); err == nil && !now.Before(resetAt) {
			return true
		}
	}
	return false
}

// StartTrafficProviderSync periodically refreshes configured provider traffic
// snapshots (e.g. BandwagonHost KiwiVM) in the background.
func (db *DB) StartTrafficProviderSync(ctx context.Context, onError func(nodeID string, err error)) {
	go func() {
		// Short initial delay so server startup stays instantaneous.
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
		db.syncStaleTrafficProviders(ctx, onError)

		ticker := time.NewTicker(trafficProviderSyncInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				db.syncStaleTrafficProviders(ctx, onError)
			}
		}
	}()
}

func (db *DB) syncStaleTrafficProviders(ctx context.Context, onError func(nodeID string, err error)) {
	rows, err := db.q.ListNodeTrafficProviders(ctx)
	if err != nil {
		if onError != nil {
			onError("", err)
		}
		return
	}
	now := time.Now().UTC()
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if !providerNeedsSync(row, now) {
			continue
		}
		if _, err := db.syncNodeTrafficProviderRow(ctx, row); err != nil && onError != nil {
			onError(row.NodeID, err)
		}
	}
}
