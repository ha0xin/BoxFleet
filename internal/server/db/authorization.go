package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	store "github.com/haoxin/boxfleet/internal/server/store/sqlc"
)

// pathProxyIDs derives demand from the current graph, never from credential or
// PathAccess enabled flags. In effective mode every hop must be usable; an
// invalid dependency suppresses the whole root, not just the broken hop.
func (db *DB) pathProxyIDs(ctx context.Context, userID, root string, effective bool) (map[string]bool, error) {
	ids := map[string]bool{}
	visiting := map[string]bool{}
	var visit func(string, int) (bool, error)
	visit = func(pid string, depth int) (bool, error) {
		if visiting[pid] || depth > MaxDialerPathDepth {
			return false, fmt.Errorf("invalid Path dependency graph")
		}
		visiting[pid] = true
		defer delete(visiting, pid)
		p, err := db.GetPath(ctx, pid)
		if err != nil {
			return false, err
		}
		if effective && !p.Enabled {
			return false, nil
		}
		ep, err := db.GetEndpoint(ctx, p.EndpointID)
		if err != nil {
			return false, err
		}
		if effective && !ep.Enabled {
			return false, nil
		}
		proxy, err := db.GetProxyByID(ctx, ep.ProxyID)
		if err != nil {
			return false, err
		}
		if effective {
			if !proxy.Enabled {
				return false, nil
			}
			n, err := db.GetNode(ctx, proxy.NodeID)
			if err != nil {
				return false, err
			}
			if n.Status != "active" {
				return false, nil
			}
			hostOK := false
			for _, host := range n.Hosts {
				if host.ID == ep.HostID && host.Selected {
					hostOK = true
					break
				}
			}
			if !hostOK {
				return false, nil
			}
			b, err := db.q.GetUserNodeBinding(ctx, store.GetUserNodeBindingParams{ProxyUserID: userID, NodeID: n.ID})
			if errors.Is(err, sql.ErrNoRows) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			if b.Enabled != 1 {
				return false, nil
			}
		}
		if p.DialerPathID.Valid {
			ok, err := visit(p.DialerPathID.String, depth+1)
			if err != nil || !ok {
				return false, err
			}
		}
		ids[proxy.ID] = true
		return true, nil
	}
	ok, err := visit(root, 1)
	if !ok {
		return map[string]bool{}, err
	}
	return ids, err
}

func (db *DB) requiredProxyIDs(ctx context.Context, userID string) (map[string]bool, error) {
	user, err := db.GetProxyUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.Status != "active" {
		return map[string]bool{}, nil
	}
	roots, err := db.q.ListUserDesiredPathIDs(ctx, userID)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, root := range roots {
		required, err := db.pathProxyIDs(ctx, userID, root, true)
		if err != nil {
			return nil, err
		}
		for id := range required {
			ids[id] = true
		}
	}
	return ids, nil
}

func (db *DB) filterRequiredCredentials(ctx context.Context, candidates []ProxyCredential) ([]ProxyCredential, error) {
	byUser := map[string]map[string]bool{}
	out := make([]ProxyCredential, 0, len(candidates))
	for _, c := range candidates {
		required, ok := byUser[c.ProxyUserID]
		if !ok {
			var err error
			required, err = db.requiredProxyIDs(ctx, c.ProxyUserID)
			if err != nil {
				return nil, err
			}
			byUser[c.ProxyUserID] = required
		}
		if required[c.ProxyID] {
			c.Enabled = true
			c.DeletedAt = sql.NullString{}
			out = append(out, c)
		}
	}
	return out, nil
}

// Materialization creates a secret only for a previously unseen user/proxy ID
// pair. It never enables a paused binding, and never rotates an existing secret.
func (db *DB) ensurePathCredentials(ctx context.Context, user ProxyUser, root string) error {
	ids, err := db.pathProxyIDs(ctx, user.ID, root, false)
	if err != nil {
		return err
	}
	for pid := range ids {
		p, err := db.GetProxyByID(ctx, pid)
		if err != nil {
			return err
		}
		_, err = db.q.GetUserNodeBinding(ctx, store.GetUserNodeBindingParams{ProxyUserID: user.ID, NodeID: p.NodeID})
		if errors.Is(err, sql.ErrNoRows) {
			_, err = db.BindUserToNode(ctx, user.ID, p.NodeID)
		}
		if err != nil {
			return err
		}
		if _, err = db.ensureProxyCredential(ctx, user, p, generateProxyCredential); err != nil {
			return err
		}
	}
	return nil
}

// Legacy credential removal is an authorization edit: remove the selectable
// grants that require the proxy, including transitive dialer dependencies.
func (db *DB) revokeProxyPathGrants(ctx context.Context, userID, proxyID string) error {
	roots, err := db.q.ListUserDesiredPathIDs(ctx, userID)
	if err != nil {
		return err
	}
	changes := []PathSelectionChange{}
	for _, root := range roots {
		ids, err := db.pathProxyIDs(ctx, userID, root, false)
		if err != nil {
			return err
		}
		if ids[proxyID] {
			changes = append(changes, PathSelectionChange{PathID: root, Enabled: false})
		}
	}
	if len(changes) == 0 {
		return nil
	}
	for start := 0; start < len(changes); start += MaxPathGroupMembers {
		end := min(start+MaxPathGroupMembers, len(changes))
		if err := db.ChangeUserPathSelection(ctx, userID, changes[start:end]); err != nil {
			return err
		}
	}
	return nil
}
