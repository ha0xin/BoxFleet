package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/haoxin/boxfleet/internal/id"
	store "github.com/haoxin/boxfleet/internal/server/store/sqlc"
)

// NodeHost is one reachable address for a node (domain, IPv4, or IPv6). Selected
// hosts each produce a client connection profile; the first host is the primary
// and is mirrored into the node's public_host column.
type NodeHost struct {
	ID       string `json:"id"`
	Host     string `json:"host"`
	Tag      string `json:"tag,omitempty"`
	Selected bool   `json:"selected"`
}

type Node struct {
	ID             string         `db:"id"`
	Name           string         `db:"name"`
	PublicHost     string         `db:"public_host"`
	Hosts          []NodeHost     `db:"-"`
	CountryCode    string         `db:"country_code"`
	Status         string         `db:"status"`
	SingBoxVersion string         `db:"sing_box_version"`
	LastSeenAt     sql.NullString `db:"last_seen_at"`
	DeletedAt      sql.NullString `db:"deleted_at"`
	CreatedAt      string         `db:"created_at"`
	UpdatedAt      string         `db:"updated_at"`
}

type UpdateNodeParams struct {
	Name       string
	PublicHost string
	// Hosts, when non-empty, replaces the node's full host list. Callers that
	// only deal with a single address may leave it nil and set PublicHost.
	Hosts []NodeHost
	// CountryCode, when non-nil, replaces the node's ISO 3166-1 alpha-2 country
	// code ("" clears it). Nil preserves the existing code.
	CountryCode *string
	// TrafficQuota, when non-nil, replaces the node's monthly traffic quota
	// configuration. Nil preserves the existing configuration.
	TrafficQuota *NodeTrafficQuota
	Status       string
}

func normalizeCountryCode(raw string) (string, error) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if code == "" {
		return "", nil
	}
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return "", fmt.Errorf("country_code %q must be a 2-letter ISO code", raw)
	}
	return code, nil
}

// normalizeNodeHosts trims, drops empty/duplicate hosts (keeping first), and
// guarantees a usable list: at least one host, with the first selected when
// nothing else is. It errors only when no non-empty host remains.
func normalizeNodeHosts(hosts []NodeHost) ([]NodeHost, error) {
	seen := make(map[string]bool, len(hosts))
	out := make([]NodeHost, 0, len(hosts))
	for _, h := range hosts {
		host := strings.TrimSpace(h.Host)
		if host == "" || seen[host] {
			continue
		}
		seen[host] = true
		out = append(out, NodeHost{
			ID:       strings.TrimSpace(h.ID),
			Host:     host,
			Tag:      strings.TrimSpace(h.Tag),
			Selected: h.Selected,
		})
	}
	if len(out) == 0 {
		return nil, errors.New("node public host is required")
	}
	anySelected := false
	for _, h := range out {
		if h.Selected {
			anySelected = true
			break
		}
	}
	if !anySelected {
		out[0].Selected = true
	}
	return out, nil
}

func ensureNodeHostIDs(hosts, existing []NodeHost) ([]NodeHost, error) {
	existingByHost := make(map[string]string, len(existing))
	for _, host := range existing {
		if host.ID != "" {
			existingByHost[host.Host] = host.ID
		}
	}
	seen := make(map[string]bool, len(hosts))
	// Preserve exact address matches before using positional compatibility, so
	// inserting a new primary host cannot steal an existing host's identity.
	for i := range hosts {
		if hosts[i].ID == "" {
			hosts[i].ID = existingByHost[hosts[i].Host]
		}
		if hosts[i].ID == "" {
			continue
		}
		if seen[hosts[i].ID] {
			return nil, fmt.Errorf("node host id %q is duplicated", hosts[i].ID)
		}
		seen[hosts[i].ID] = true
	}
	for i := range hosts {
		if hosts[i].ID != "" {
			continue
		}
		// Backward-compatible callers do not send host IDs. Preserve identity by
		// position when an existing address is edited in place.
		if i < len(existing) && !seen[existing[i].ID] {
			hosts[i].ID = existing[i].ID
		}
		if hosts[i].ID == "" {
			var err error
			hosts[i].ID, err = id.New("host")
			if err != nil {
				return nil, err
			}
		}
		seen[hosts[i].ID] = true
	}
	return hosts, nil
}

func validateNodeHostTags(hosts []NodeHost) error {
	seen := make(map[string]bool, len(hosts))
	for i, host := range hosts {
		tag := strings.TrimSpace(host.Tag)
		if i > 0 && tag == "" {
			return fmt.Errorf("tag is required for additional host %q", host.Host)
		}
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > 32 {
			return fmt.Errorf("host tag %q must be at most 32 characters", tag)
		}
		for _, r := range tag {
			if unicode.IsControl(r) {
				return fmt.Errorf("host tag %q must not contain control characters", tag)
			}
		}
		key := strings.ToLower(tag)
		if seen[key] {
			return fmt.Errorf("host tag %q is duplicated", tag)
		}
		seen[key] = true
	}
	return nil
}

func encodeNodeHosts(hosts []NodeHost) (string, error) {
	raw, err := json.Marshal(hosts)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// parseNodeHosts decodes the stored hosts_json, falling back to the legacy
// single public_host for rows written before multi-host support.
func parseNodeHosts(raw, fallbackHost, nodeID string) []NodeHost {
	if trimmed := strings.TrimSpace(raw); trimmed != "" && trimmed != "[]" {
		var hosts []NodeHost
		if err := json.Unmarshal([]byte(trimmed), &hosts); err == nil {
			if normalized, err := normalizeNodeHosts(hosts); err == nil {
				for i := range normalized {
					if normalized[i].ID == "" {
						normalized[i].ID = legacyNodeHostID(nodeID, normalized[i].Host)
					}
				}
				return normalized
			}
		}
	}
	if fallbackHost = strings.TrimSpace(fallbackHost); fallbackHost != "" {
		return []NodeHost{{ID: legacyNodeHostID(nodeID, fallbackHost), Host: fallbackHost, Selected: true}}
	}
	return nil
}

func legacyNodeHostID(nodeID, host string) string {
	digest := sha256.Sum256([]byte(nodeID + "\x00" + host))
	return fmt.Sprintf("host_%x", digest[:16])
}

type NodeFilter struct {
	Search    string
	Status    string
	Deleted   string
	Sort      string
	Direction string
	Limit     int64
	Offset    int64
}

type NodePage struct {
	Nodes  []Node
	Total  int64
	Limit  int64
	Offset int64
}

func (db *DB) CreateNode(ctx context.Context, name, publicHost string) (Node, error) {
	name = normalizeName(name)
	publicHost = strings.TrimSpace(publicHost)
	if name == "" {
		return Node{}, errors.New("node name is required")
	}
	if err := validateNameForAuth(name, "node"); err != nil {
		return Node{}, err
	}
	if publicHost == "" {
		return Node{}, errors.New("node public host is required")
	}
	if _, err := db.q.GetNodeIDByNameOrAlias(ctx, name); err == nil {
		return Node{}, fmt.Errorf("node name %q is already in use", name)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Node{}, err
	}
	nodeID, err := id.New("node")
	if err != nil {
		return Node{}, err
	}
	// A node is created with a single primary host; additional hosts are added
	// later via UpdateNode. Keep hosts_json in sync with public_host from the start.
	hosts, err := ensureNodeHostIDs([]NodeHost{{Host: publicHost, Selected: true}}, nil)
	if err != nil {
		return Node{}, err
	}
	hostsJSON, err := encodeNodeHosts(hosts)
	if err != nil {
		return Node{}, err
	}
	err = db.q.CreateNode(ctx, store.CreateNodeParams{
		ID:         nodeID,
		Name:       name,
		PublicHost: publicHost,
		HostsJson:  hostsJSON,
	})
	if err != nil {
		return Node{}, err
	}
	updated, err := db.GetNode(ctx, nodeID)
	if err != nil {
		return Node{}, err
	}
	if err := db.SyncLegacyDirectPathsForNode(ctx, updated.Name); err != nil {
		return Node{}, err
	}
	return updated, nil
}

func (db *DB) UpdateNode(ctx context.Context, params UpdateNodeParams) (Node, error) {
	currentName := normalizeName(params.Name)
	if currentName == "" {
		return Node{}, errors.New("node name is required")
	}
	existing, err := db.GetNode(ctx, currentName)
	if err != nil {
		return Node{}, err
	}
	params.Name = existing.Name
	return db.UpdateNodeByName(ctx, currentName, params)
}

// UpdateNodeByName atomically updates a node selected by currentName. Params.Name
// is the desired canonical name and may rename the node in the same transaction.
func (db *DB) UpdateNodeByName(ctx context.Context, currentName string, params UpdateNodeParams) (Node, error) {
	currentName = normalizeName(currentName)
	name := normalizeName(params.Name)
	status := strings.TrimSpace(params.Status)
	if currentName == "" {
		return Node{}, errors.New("current node name is required")
	}
	if name == "" {
		return Node{}, errors.New("node name is required")
	}
	if err := validateNameForAuth(name, "node"); err != nil {
		return Node{}, err
	}
	if !validNodeStatus(status) {
		return Node{}, fmt.Errorf("unsupported node status %q", status)
	}
	existingNode, err := db.GetNode(ctx, currentName)
	if err != nil {
		return Node{}, err
	}
	// Hosts is the source of truth when provided; single-host callers may leave it
	// nil and set PublicHost instead. A non-nil but empty Hosts is an explicit
	// "replace with no hosts" — it must NOT fall back to PublicHost, so that an
	// empty host-list replacement is rejected by normalizeNodeHosts rather than
	// silently collapsing the node back to its primary host. nil != empty in Go.
	hosts := params.Hosts
	if hosts == nil {
		hosts = []NodeHost{{Host: strings.TrimSpace(params.PublicHost), Selected: true}}
	}
	normalized, err := normalizeNodeHosts(hosts)
	if err != nil {
		return Node{}, err
	}
	if err := validateNodeHostTags(normalized); err != nil {
		return Node{}, err
	}
	normalized, err = ensureNodeHostIDs(normalized, existingNode.Hosts)
	if err != nil {
		return Node{}, err
	}
	nextHosts := make(map[string]NodeHost, len(normalized))
	for _, host := range normalized {
		nextHosts[host.ID] = host
	}
	for _, host := range existingNode.Hosts {
		_, present := nextHosts[host.ID]
		if present {
			continue
		}
		count, err := db.q.CountEndpointsByHostID(ctx, host.ID)
		if err != nil {
			return Node{}, err
		}
		if count > 0 {
			return Node{}, fmt.Errorf("host %q is used by %d endpoint(s)", host.ID, count)
		}
	}
	hostsJSON, err := encodeNodeHosts(normalized)
	if err != nil {
		return Node{}, err
	}
	var nextCountryCode *string
	if params.CountryCode != nil {
		code, err := normalizeCountryCode(*params.CountryCode)
		if err != nil {
			return Node{}, err
		}
		nextCountryCode = &code
	}
	var nextTrafficQuota *NodeTrafficQuota
	if params.TrafficQuota != nil {
		normalizedQuota, err := normalizeNodeTrafficQuota(*params.TrafficQuota)
		if err != nil {
			return Node{}, err
		}
		resolvedQuota, err := db.resolveNodeTrafficQuotaCalibration(ctx, existingNode.ID, normalizedQuota, time.Now().UTC())
		if err != nil {
			return Node{}, err
		}
		nextTrafficQuota = &resolvedQuota
	}
	err = db.withTx(ctx, func(qtx *store.Queries) error {
		existing, err := resolveNode(ctx, qtx, currentName, false)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("node %q not found", currentName)
			}
			return err
		}
		if err := renameNodeTx(ctx, qtx, existing.ID, existing.Name, name); err != nil {
			return err
		}
		affected, err := qtx.UpdateNode(ctx, store.UpdateNodeParams{
			PublicHost: normalized[0].Host,
			HostsJson:  hostsJSON,
			Status:     status,
			ID:         existing.ID,
		})
		if err != nil {
			return err
		}
		if err := requireAffected(affected, "node", currentName); err != nil {
			return err
		}
		if nextCountryCode != nil {
			if *nextCountryCode == "" {
				if err := qtx.DeleteNodeLocation(ctx, existing.ID); err != nil {
					return err
				}
			} else if err := qtx.UpsertNodeLocation(ctx, store.UpsertNodeLocationParams{
				NodeID:      existing.ID,
				CountryCode: *nextCountryCode,
			}); err != nil {
				return err
			}
		}
		if nextTrafficQuota != nil {
			if isDefaultNodeTrafficQuota(*nextTrafficQuota) {
				if err := qtx.DeleteNodeTrafficQuota(ctx, existing.ID); err != nil {
					return err
				}
			} else if err := qtx.UpsertNodeTrafficQuota(ctx, store.UpsertNodeTrafficQuotaParams{
				NodeID:                 existing.ID,
				QuotaBytes:             nextTrafficQuota.QuotaBytes,
				ResetAt:                nextTrafficQuota.ResetAt,
				BillingMode:            nextTrafficQuota.BillingMode,
				TrafficSource:          nextTrafficQuota.TrafficSource,
				CalibrationOffsetBytes: nextTrafficQuota.CalibrationOffsetBytes,
				CalibrationCycleStart:  nextTrafficQuota.CalibrationCycleStart,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Node{}, err
	}
	updated, err := db.GetNode(ctx, existingNode.ID)
	if err != nil {
		return Node{}, err
	}
	if err := db.SyncLegacyDirectPathsForNode(ctx, updated.Name); err != nil {
		return Node{}, err
	}
	return updated, nil
}

func renameNodeTx(ctx context.Context, qtx *store.Queries, nodeID, currentName, newName string) error {
	if currentName == newName {
		return nil
	}
	ownerID, err := qtx.GetNodeIDByNameOrAlias(ctx, newName)
	switch {
	case err == nil && ownerID != nodeID:
		return fmt.Errorf("node name %q is already in use", newName)
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return err
	case err == nil:
		if err := qtx.DeleteNodeNameAlias(ctx, store.DeleteNodeNameAliasParams{
			Alias:  newName,
			NodeID: nodeID,
		}); err != nil {
			return err
		}
	}
	if err := qtx.CreateNodeNameAlias(ctx, store.CreateNodeNameAliasParams{
		Alias:  currentName,
		NodeID: nodeID,
	}); err != nil {
		return err
	}
	affected, err := qtx.RenameNodeByID(ctx, store.RenameNodeByIDParams{
		Name: newName,
		ID:   nodeID,
	})
	if err != nil {
		return err
	}
	return requireAffected(affected, "node", currentName)
}

// RenameNode changes a node's canonical name while preserving its prior name as
// an alias. Existing tokens and all ID-based relationships remain unchanged.
func (db *DB) RenameNode(ctx context.Context, oldName, newName string) (Node, error) {
	oldName = normalizeName(oldName)
	newName = normalizeName(newName)
	if oldName == "" {
		return Node{}, errors.New("node name is required")
	}
	if newName == "" {
		return Node{}, errors.New("new node name is required")
	}
	if err := validateNameForAuth(newName, "node"); err != nil {
		return Node{}, err
	}
	var nodeID string
	err := db.withTx(ctx, func(qtx *store.Queries) error {
		existing, err := resolveNode(ctx, qtx, oldName, false)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("node %q not found", oldName)
			}
			return err
		}
		nodeID = existing.ID
		if existing.Name == newName {
			return nil
		}
		return renameNodeTx(ctx, qtx, existing.ID, existing.Name, newName)
	})
	if err != nil {
		return Node{}, err
	}
	node, err := db.GetNode(ctx, newName)
	if err != nil {
		return Node{}, err
	}
	if node.ID != nodeID {
		return Node{}, fmt.Errorf("renamed node %q resolved to an unexpected record", newName)
	}
	return node, nil
}

func (db *DB) ListNodes(ctx context.Context) ([]Node, error) {
	rows, err := db.q.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	nodes := make([]Node, 0, len(rows))
	for _, row := range rows {
		nodes = append(nodes, mapNode(row))
	}
	return nodes, nil
}

func (db *DB) ListNodesPage(ctx context.Context, filter NodeFilter) (NodePage, error) {
	limit := pageLimit(filter.Limit, 50)
	offset := pageOffset(filter.Offset)
	where, args := nodePageWhere(filter)
	whereSQL := strings.Join(where, " AND ")
	var total int64
	countQuery := `
SELECT COUNT(*)
FROM nodes n
LEFT JOIN node_locations nl ON nl.node_id = n.id
WHERE ` + whereSQL
	if err := db.sql.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return NodePage{}, err
	}
	sortSQL := nodePageSort(filter.Sort, filter.Direction)
	listArgs := append([]any{}, args...)
	listArgs = append(listArgs, limit, offset)
	listQuery := `
SELECT
  n.id,
  n.name,
  n.public_host,
  n.hosts_json,
  COALESCE(nl.country_code, '') AS country_code,
  n.status,
  n.sing_box_version,
  n.last_seen_at,
  n.deleted_at,
  n.created_at,
  n.updated_at
FROM nodes n
LEFT JOIN node_locations nl ON nl.node_id = n.id
WHERE ` + whereSQL + `
ORDER BY ` + sortSQL + `
LIMIT ?
OFFSET ?`
	type nodePageRow struct {
		Node
		HostsJSON string `db:"hosts_json"`
	}
	var scanned []nodePageRow
	if err := db.sqlx.SelectContext(ctx, &scanned, listQuery, listArgs...); err != nil {
		return NodePage{}, err
	}
	nodes := make([]Node, 0, len(scanned))
	for _, row := range scanned {
		row.Node.Hosts = parseNodeHosts(row.HostsJSON, row.Node.PublicHost, row.Node.ID)
		nodes = append(nodes, row.Node)
	}
	return NodePage{
		Nodes:  nodes,
		Total:  total,
		Limit:  limit,
		Offset: offset,
	}, nil
}

func nodePageWhere(filter NodeFilter) ([]string, []any) {
	where := []string{"n.deleted_at IS NULL"}
	args := make([]any, 0, 2)
	if strings.EqualFold(strings.TrimSpace(filter.Deleted), "only") {
		where[0] = "n.deleted_at IS NOT NULL"
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		where = append(where, "n.status = ?")
		args = append(args, status)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		like := "%" + strings.ToLower(search) + "%"
		where = append(where, `(LOWER(n.name) LIKE ? OR LOWER(n.public_host) LIKE ? OR LOWER(COALESCE(nl.country_code, '')) LIKE ? OR LOWER(n.status) LIKE ? OR LOWER(n.sing_box_version) LIKE ?)`)
		args = append(args, like, like, like, like, like)
	}
	return where, args
}

func nodePageSort(sort, direction string) string {
	dir := "ASC"
	if strings.EqualFold(direction, "desc") {
		dir = "DESC"
	}
	sortColumn := "n.name"
	switch strings.TrimSpace(sort) {
	case "status":
		sortColumn = "n.status"
	case "public_host":
		sortColumn = "n.public_host"
	case "last_seen_at":
		sortColumn = "COALESCE(n.last_seen_at, '')"
	case "sing_box_version":
		sortColumn = "n.sing_box_version"
	case "created_at":
		sortColumn = "n.created_at"
	case "updated_at":
		sortColumn = "n.updated_at"
	}
	return sortColumn + " " + dir + ", n.name ASC"
}

func (db *DB) GetNode(ctx context.Context, name string) (Node, error) {
	node, err := resolveNode(ctx, db.q, name, false)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Node{}, fmt.Errorf("node %q not found: %w", name, sql.ErrNoRows)
		}
		return Node{}, err
	}
	return mapNode(node), nil
}

func (db *DB) SetNodeStatus(ctx context.Context, name, status string) error {
	if !validNodeStatus(status) {
		return fmt.Errorf("unsupported node status %q", status)
	}
	node, err := db.GetNode(ctx, name)
	if err != nil {
		return err
	}
	affected, err := db.q.SetNodeStatus(ctx, store.SetNodeStatusParams{
		Status: status,
		Name:   node.ID,
	})
	if err != nil {
		return err
	}
	return requireAffected(affected, "node", name)
}

// SoftDeleteNode decommissions a node: the soft delete and the token revocation
// that cuts its agent off must commit together, otherwise a decommissioned node
// keeps authenticating and the retry is blocked because the node no longer
// resolves. Pausing a node goes through UpdateNodeByName and never revokes.
func (db *DB) SoftDeleteNode(ctx context.Context, name string) (Node, error) {
	node, err := db.GetNode(ctx, name)
	if err != nil {
		return Node{}, err
	}
	err = db.withTx(ctx, func(qtx *store.Queries) error {
		affected, err := qtx.SoftDeleteNode(ctx, node.ID)
		if err != nil {
			return err
		}
		if err := requireAffected(affected, "node", name); err != nil {
			return err
		}
		if err := qtx.DeleteNodeAliases(ctx, node.ID); err != nil {
			return err
		}
		if err := qtx.ArchiveNodeProxies(ctx, node.ID); err != nil {
			return err
		}
		if err := qtx.DeleteArchivedProxyAliases(ctx); err != nil {
			return err
		}
		if err := retireResourceDependenciesTx(ctx, qtx); err != nil {
			return err
		}
		return qtx.RevokeNodeTokensByNodeID(ctx, node.ID)
	})
	if err != nil {
		return Node{}, err
	}
	return db.getNodeIncludingDeleted(ctx, node.ID)
}

func (db *DB) RestoreNode(ctx context.Context, name string) (Node, error) {
	return Node{}, errors.New("deleted nodes cannot be restored; enroll a new node")
}

func (db *DB) getNodeIncludingDeleted(ctx context.Context, name string) (Node, error) {
	node, err := resolveNode(ctx, db.q, name, true)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Node{}, fmt.Errorf("node %q not found", name)
		}
		return Node{}, err
	}
	return mapNode(node), nil
}

func validNodeStatus(status string) bool {
	switch status {
	case "pending", "active", "disabled", "degraded":
		return true
	default:
		return false
	}
}

func mapNode(row store.Node) Node {
	return Node{
		ID:             row.ID,
		Name:           row.Name,
		PublicHost:     row.PublicHost,
		Hosts:          parseNodeHosts(row.HostsJson, row.PublicHost, row.ID),
		Status:         row.Status,
		SingBoxVersion: row.SingBoxVersion,
		LastSeenAt:     row.LastSeenAt,
		DeletedAt:      row.DeletedAt,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
	}
}

func (db *DB) ListNodeCountryCodes(ctx context.Context) (map[string]string, error) {
	rows, err := db.q.ListNodeLocations(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		if row.CountryCode != "" {
			out[row.NodeID] = row.CountryCode
		}
	}
	return out, nil
}

func resolveNode(ctx context.Context, q *store.Queries, reference string, includingDeleted bool) (store.Node, error) {
	reference = normalizeName(reference)
	node, err := q.GetNodeByIDIncludingDeleted(ctx, reference)
	if errors.Is(err, sql.ErrNoRows) {
		if includingDeleted {
			return q.GetNodeByNameIncludingDeleted(ctx, reference)
		}
		return q.GetNodeByName(ctx, reference)
	}
	if err == nil && node.DeletedAt.Valid && !includingDeleted {
		return store.Node{}, sql.ErrNoRows
	}
	return node, err
}
