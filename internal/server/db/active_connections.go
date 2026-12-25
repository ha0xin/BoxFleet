package db

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/haoxin/boxfleet/internal/model"
)

const (
	defaultActiveConnStaleTimeout = 5 * time.Minute
	defaultActiveConnSweepEvery   = 1 * time.Minute
	defaultActiveConnMaxEntries   = 50_000
	defaultActiveConnLimit        = 200
	maxActiveConnLimit            = 1000
)

// ConnectionEventRow is the normalized, storage-agnostic representation of a
// single stream connection event (either in-flight in ActiveConnectionTracker
// or finalized for columnar persistence).
type ConnectionEventRow struct {
	ID                string
	EventTime         time.Time
	NodeID            string
	NodeName          string
	ProxyUserID       string
	UserName          string
	AuthName          string
	SourceIP          string
	TargetHost        string
	TargetPort        int64
	Domain            string
	Network           string
	IPVersion         int64
	Protocol          string
	Inbound           string
	InboundType       string
	Rule              string
	Outbound          string
	OutboundType      string
	Chain             string
	ConnectionID      string
	ConnectionsOpened int64
	ConnectionsClosed int64
	UplinkBytes       int64
	DownlinkBytes     int64
	DurationMsTotal   int64
	WindowStart       time.Time
	WindowEnd         time.Time
	CreatedAt         time.Time
}

// ActiveConnection is a live, in-flight proxy session held in server memory
// until its close event arrives or its node stops refreshing it.
type ActiveConnection struct {
	ConnectionID    string `json:"connection_id"`
	NodeName        string `json:"node_name"`
	UserName        string `json:"user_name"`
	AuthName        string `json:"auth_name"`
	SourceIP        string `json:"source_ip"`
	TargetHost      string `json:"target_host"`
	TargetPort      int64  `json:"target_port"`
	Domain          string `json:"domain"`
	Service         string `json:"service"`
	ServiceLabel    string `json:"service_label"`
	ServiceCategory string `json:"service_category"`
	Network         string `json:"network"`
	IPVersion       int64  `json:"ip_version"`
	Protocol        string `json:"protocol"`
	Inbound         string `json:"inbound"`
	InboundType     string `json:"inbound_type"`
	Rule            string `json:"rule"`
	Outbound        string `json:"outbound"`
	OutboundType    string `json:"outbound_type"`
	Chain           string `json:"chain"`
	UplinkBytes     int64  `json:"uplink_bytes"`
	DownlinkBytes   int64  `json:"downlink_bytes"`
	DurationMs      int64  `json:"duration_ms"`
	StartedAt       string `json:"started_at"`
	LastSeenAt      string `json:"last_seen_at"`
}

type ActiveConnectionFilter struct {
	NodeName string
	UserName string
	Search   string
	Service  string
	Category string
	Limit    int64
}

type ActiveConnectionsPage struct {
	Connections        []ActiveConnection `json:"connections"`
	Total              int64              `json:"total"`
	TotalUplinkBytes   int64              `json:"total_uplink_bytes"`
	TotalDownlinkBytes int64              `json:"total_downlink_bytes"`
	UpdatedAt          string             `json:"updated_at"`
}

type activeConnKey struct {
	nodeID       string
	connectionID string
}

type trackedActiveSession struct {
	row       ConnectionEventRow
	lastTouch time.Time
}

// ActiveConnectionTracker buffers live, unclosed sessions in memory.
//
// In columnar (ClickHouse) mode, sessions are held here until closed (or swept
// as stale/orphaned), turning connection telemetry into pure append-only writes
// while simultaneously powering the real-time Active Connections view.
type ActiveConnectionTracker struct {
	mu           sync.RWMutex
	entries      map[activeConnKey]*trackedActiveSession
	staleTimeout time.Duration
	maxEntries   int
	now          func() time.Time
}

func newActiveConnectionTracker() *ActiveConnectionTracker {
	return &ActiveConnectionTracker{
		entries:      make(map[activeConnKey]*trackedActiveSession, 256),
		staleTimeout: defaultActiveConnStaleTimeout,
		maxEntries:   defaultActiveConnMaxEntries,
		now:          time.Now,
	}
}

// Record ingests one connection event row.
//
// Returns (finalized, evicted):
//   - If the row is already closed (or an aggregated bucket with empty
//     ConnectionID), finalized is non-nil and ready to append to storage.
//   - If the row is still open (ConnectionsClosed == 0), finalized is nil and
//     the session is retained/updated in memory; if the cap was reached, the
//     oldest session is returned in evicted so it can be flushed without loss.
func (t *ActiveConnectionTracker) Record(row ConnectionEventRow) (finalized *ConnectionEventRow, evicted *ConnectionEventRow) {
	if row.ConnectionID == "" {
		copied := row
		return &copied, nil
	}
	now := t.now().UTC()
	key := activeConnKey{nodeID: row.NodeID, connectionID: row.ConnectionID}

	t.mu.Lock()
	defer t.mu.Unlock()

	if row.ConnectionsClosed > 0 {
		if existing, ok := t.entries[key]; ok {
			merged := mergeSessionRows(existing.row, row)
			delete(t.entries, key)
			return &merged, nil
		}
		copied := row
		return &copied, nil
	}

	if existing, ok := t.entries[key]; ok {
		existing.row = mergeSessionRows(existing.row, row)
		existing.lastTouch = now
		return nil, nil
	}

	if len(t.entries) >= t.maxEntries {
		var oldestKey activeConnKey
		var oldestTime time.Time
		first := true
		for k, v := range t.entries {
			if first || v.lastTouch.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.lastTouch
				first = false
			}
		}
		if !first {
			ev := t.entries[oldestKey].row
			delete(t.entries, oldestKey)
			evicted = &ev
		}
	}

	copied := row
	t.entries[key] = &trackedActiveSession{
		row:       copied,
		lastTouch: now,
	}
	return nil, evicted
}

// SweepStale pops sessions that have not received an update within staleTimeout.
func (t *ActiveConnectionTracker) SweepStale() []ConnectionEventRow {
	cutoff := t.now().UTC().Add(-t.staleTimeout)
	t.mu.Lock()
	defer t.mu.Unlock()

	var flushed []ConnectionEventRow
	for key, entry := range t.entries {
		if entry.lastTouch.Before(cutoff) {
			flushed = append(flushed, entry.row)
			delete(t.entries, key)
		}
	}
	return flushed
}

// DrainAll pops every buffered session (used during graceful server shutdown).
func (t *ActiveConnectionTracker) DrainAll() []ConnectionEventRow {
	t.mu.Lock()
	defer t.mu.Unlock()

	if len(t.entries) == 0 {
		return nil
	}
	flushed := make([]ConnectionEventRow, 0, len(t.entries))
	for key, entry := range t.entries {
		flushed = append(flushed, entry.row)
		delete(t.entries, key)
	}
	return flushed
}

// Snapshot returns matching currently active sessions sorted by total bytes desc.
func (t *ActiveConnectionTracker) Snapshot(nodeID, userID, search string, limit int) (items []ConnectionEventRow, total, totalUp, totalDown int64) {
	tokens := tokenizeSearch(search)
	cutoff := t.now().UTC().Add(-t.staleTimeout)

	t.mu.RLock()
	matched := make([]ConnectionEventRow, 0, min(len(t.entries), 64))
	for _, entry := range t.entries {
		if entry.lastTouch.Before(cutoff) {
			continue
		}
		row := entry.row
		if nodeID != "" && row.NodeID != nodeID {
			continue
		}
		if userID != "" && row.ProxyUserID != userID {
			continue
		}
		if len(tokens) > 0 && !activeRowMatchesTokens(row, tokens) {
			continue
		}
		total++
		totalUp += row.UplinkBytes
		totalDown += row.DownlinkBytes
		matched = append(matched, row)
	}
	t.mu.RUnlock()

	slices.SortFunc(matched, func(a, b ConnectionEventRow) int {
		aBytes := a.UplinkBytes + a.DownlinkBytes
		bBytes := b.UplinkBytes + b.DownlinkBytes
		return cmp.Or(
			cmp.Compare(bBytes, aBytes),
			b.WindowEnd.Compare(a.WindowEnd),
			cmp.Compare(a.ConnectionID, b.ConnectionID),
		)
	})
	if limit > 0 && len(matched) > limit {
		matched = matched[:limit]
	}
	return matched, total, totalUp, totalDown
}

func mergeSessionRows(prev, next ConnectionEventRow) ConnectionEventRow {
	out := next
	if prev.ID != "" {
		out.ID = prev.ID
	}
	if out.ProxyUserID == "" {
		out.ProxyUserID = prev.ProxyUserID
	}
	if out.UserName == "" {
		out.UserName = prev.UserName
	}
	if out.NodeName == "" {
		out.NodeName = prev.NodeName
	}
	if out.Domain == "" {
		out.Domain = prev.Domain
	}
	if out.Protocol == "" {
		out.Protocol = prev.Protocol
	}
	if out.Inbound == "" {
		out.Inbound = prev.Inbound
	}
	if out.InboundType == "" {
		out.InboundType = prev.InboundType
	}
	if out.Rule == "" {
		out.Rule = prev.Rule
	}
	if out.Outbound == "" {
		out.Outbound = prev.Outbound
	}
	if out.OutboundType == "" {
		out.OutboundType = prev.OutboundType
	}
	if out.Chain == "" {
		out.Chain = prev.Chain
	}
	if !prev.EventTime.IsZero() && (out.EventTime.IsZero() || prev.EventTime.Before(out.EventTime)) {
		out.EventTime = prev.EventTime
	}
	if !prev.WindowStart.IsZero() && (out.WindowStart.IsZero() || prev.WindowStart.Before(out.WindowStart)) {
		out.WindowStart = prev.WindowStart
	}
	if !prev.WindowEnd.IsZero() && prev.WindowEnd.After(out.WindowEnd) {
		out.WindowEnd = prev.WindowEnd
	}
	if !prev.CreatedAt.IsZero() {
		out.CreatedAt = prev.CreatedAt
	}
	out.ConnectionsOpened = max(prev.ConnectionsOpened, next.ConnectionsOpened)
	out.ConnectionsClosed = max(prev.ConnectionsClosed, next.ConnectionsClosed)
	out.UplinkBytes = max(prev.UplinkBytes, next.UplinkBytes)
	out.DownlinkBytes = max(prev.DownlinkBytes, next.DownlinkBytes)
	out.DurationMsTotal = max(prev.DurationMsTotal, next.DurationMsTotal)
	return out
}

func tokenizeSearch(search string) []string {
	raw := strings.TrimSpace(search)
	if raw == "" {
		return nil
	}
	tokens := strings.FieldsFunc(raw, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	for i := range tokens {
		tokens[i] = strings.ToLower(tokens[i])
	}
	return tokens
}

func activeRowMatchesTokens(row ConnectionEventRow, tokens []string) bool {
	haystack := strings.ToLower(strings.Join([]string{
		row.NodeName,
		row.UserName,
		row.AuthName,
		row.SourceIP,
		row.TargetHost,
		row.Domain,
		row.Network,
		row.Protocol,
		row.Inbound,
		row.Rule,
		row.Outbound,
		row.Chain,
	}, " "))
	for _, tok := range tokens {
		if !strings.Contains(haystack, tok) {
			return false
		}
	}
	return true
}

// ListActiveConnections returns live, in-flight sessions currently held in
// memory, enriched with current node/user names and read-time service labels.
func (db *DB) ListActiveConnections(ctx context.Context, filter ActiveConnectionFilter) (ActiveConnectionsPage, error) {
	scope, err := db.resolveLogEventScope(ctx, LogEventFilter{
		NodeName: filter.NodeName,
		UserName: filter.UserName,
		Search:   filter.Search,
	})
	if err != nil {
		return ActiveConnectionsPage{}, err
	}
	limit := int(filter.Limit)
	if limit <= 0 {
		limit = defaultActiveConnLimit
	}
	if limit > maxActiveConnLimit {
		limit = maxActiveConnLimit
	}

	now := time.Now().UTC()
	if db.activeConns == nil {
		return ActiveConnectionsPage{
			Connections: []ActiveConnection{},
			UpdatedAt:   now.Format(model.ConnectionInstantLayout),
		}, nil
	}
	wantedService := strings.ToLower(strings.TrimSpace(filter.Service))
	wantedCategory := strings.ToLower(strings.TrimSpace(filter.Category))
	snapshotLimit := limit
	if wantedService != "" || wantedCategory != "" {
		snapshotLimit = 0
	}
	rows, total, totalUp, totalDown := db.activeConns.Snapshot(scope.NodeID, scope.UserID, scope.Search, snapshotLimit)
	catalog, err := db.serviceCatalog(ctx)
	if err != nil {
		return ActiveConnectionsPage{}, err
	}
	nodeNames, userNames, err := db.loadIdentityMaps(ctx)
	if err != nil {
		return ActiveConnectionsPage{}, err
	}

	if wantedService != "" || wantedCategory != "" {
		total, totalUp, totalDown = 0, 0, 0
	}
	out := make([]ActiveConnection, 0, min(len(rows), limit))
	for _, row := range rows {
		classified := catalog.Classify(row.TargetHost)
		if wantedService != "" && strings.ToLower(classified.Service) != wantedService {
			continue
		}
		if wantedCategory != "" && strings.ToLower(classified.Category) != wantedCategory {
			continue
		}
		if wantedService != "" || wantedCategory != "" {
			total++
			totalUp += row.UplinkBytes
			totalDown += row.DownlinkBytes
			if len(out) >= limit {
				continue
			}
		}
		nodeName := row.NodeName
		if name, ok := nodeNames[row.NodeID]; ok {
			nodeName = name
		}
		userName := row.UserName
		if row.ProxyUserID != "" {
			if name, ok := userNames[row.ProxyUserID]; ok {
				userName = name
			}
		}
		durationMs := row.DurationMsTotal
		if !row.EventTime.IsZero() {
			if elapsed := now.Sub(row.EventTime).Milliseconds(); elapsed > durationMs {
				durationMs = elapsed
			}
		}
		out = append(out, ActiveConnection{
			ConnectionID:    row.ConnectionID,
			NodeName:        nodeName,
			UserName:        userName,
			AuthName:        row.AuthName,
			SourceIP:        row.SourceIP,
			TargetHost:      row.TargetHost,
			TargetPort:      row.TargetPort,
			Domain:          row.Domain,
			Service:         classified.Service,
			ServiceLabel:    classified.Label,
			ServiceCategory: classified.Category,
			Network:         row.Network,
			IPVersion:       row.IPVersion,
			Protocol:        row.Protocol,
			Inbound:         row.Inbound,
			InboundType:     row.InboundType,
			Rule:            row.Rule,
			Outbound:        row.Outbound,
			OutboundType:    row.OutboundType,
			Chain:           row.Chain,
			UplinkBytes:     row.UplinkBytes,
			DownlinkBytes:   row.DownlinkBytes,
			DurationMs:      durationMs,
			StartedAt:       row.EventTime.UTC().Format(model.ConnectionInstantLayout),
			LastSeenAt:      row.WindowEnd.UTC().Format(model.ConnectionInstantLayout),
		})
	}
	return ActiveConnectionsPage{
		Connections:        out,
		Total:              total,
		TotalUplinkBytes:   totalUp,
		TotalDownlinkBytes: totalDown,
		UpdatedAt:          now.Format(model.ConnectionInstantLayout),
	}, nil
}

// StartConnectionEventMaintenance periodically sweeps stale/orphaned in-memory
// sessions and flushes them to the columnar event store when enabled.
func (db *DB) StartConnectionEventMaintenance(ctx context.Context, onErr func(error)) {
	if db.activeConns == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(defaultActiveConnSweepEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				stale := db.activeConns.SweepStale()
				if len(stale) == 0 || db.eventStore == nil {
					continue
				}
				flushCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				err := db.eventStore.InsertConnectionEvents(flushCtx, stale)
				cancel()
				if err != nil && onErr != nil {
					onErr(err)
				}
			}
		}
	}()
}

// FlushActiveConnections drains all remaining buffered sessions into the
// columnar event store during graceful shutdown.
func (db *DB) FlushActiveConnections(ctx context.Context) error {
	if db.activeConns == nil || db.eventStore == nil {
		return nil
	}
	remaining := db.activeConns.DrainAll()
	if len(remaining) == 0 {
		return nil
	}
	return db.eventStore.InsertConnectionEvents(ctx, remaining)
}

func (db *DB) loadIdentityMaps(ctx context.Context) (nodeNames map[string]string, userNames map[string]string, err error) {
	nodeNames = make(map[string]string, 32)
	rows, err := db.sql.QueryContext(ctx, `SELECT id, name FROM nodes`)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			_ = rows.Close()
			return nil, nil, err
		}
		nodeNames[id] = name
	}
	if err := rows.Close(); err != nil {
		return nil, nil, err
	}

	userNames = make(map[string]string, 64)
	urows, err := db.sql.QueryContext(ctx, `SELECT id, name FROM proxy_users`)
	if err != nil {
		return nil, nil, err
	}
	for urows.Next() {
		var id, name string
		if err := urows.Scan(&id, &name); err != nil {
			_ = urows.Close()
			return nil, nil, err
		}
		userNames[id] = name
	}
	if err := urows.Close(); err != nil {
		return nil, nil, err
	}
	return nodeNames, userNames, nil
}

func (db *DB) deletedProxyUserIDs(ctx context.Context) ([]string, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT id FROM proxy_users WHERE deleted_at IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func parseInstantOrNow(value string, fallback time.Time) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value)); err == nil {
		return t.UTC()
	}
	return fallback.UTC()
}

func nullStringValue(s sql.NullString) string {
	if s.Valid {
		return s.String
	}
	return ""
}
