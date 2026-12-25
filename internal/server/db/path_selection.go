package db

import (
	"context"
	"fmt"

	store "github.com/haoxin/boxfleet/internal/server/store/sqlc"
)

type PathSelectionChange struct {
	PathID  string `json:"path_id"`
	Enabled bool   `json:"enabled"`
}

type PathGroupSelectionChange struct {
	GroupID string `json:"group_id"`
	Enabled bool   `json:"enabled"`
}

// ChangeUserPathSelection atomically applies direct Path selection changes
// while preserving any dynamic PathGroup subscriptions on the user.
func (db *DB) ChangeUserPathSelection(ctx context.Context, userID string, changes []PathSelectionChange) error {
	return db.ChangeUserAccessSelection(ctx, userID, changes, nil, nil)
}

// ChangeUserAccessSelection atomically updates a user's direct Path grants,
// dynamic PathGroup subscriptions, and optional group detachments (which expand
// a group's current Paths into direct grants and unsubscribe the user from it).
func (db *DB) ChangeUserAccessSelection(
	ctx context.Context,
	userID string,
	changes []PathSelectionChange,
	groupChanges []PathGroupSelectionChange,
	detachGroupIDs []string,
) error {
	totalOps := len(changes) + len(groupChanges) + len(detachGroupIDs)
	if totalOps == 0 || len(changes) > MaxPathGroupMembers || len(groupChanges) > MaxPathGroupMembers {
		return fmt.Errorf("select between 1 and %d access changes", MaxPathGroupMembers)
	}
	return db.atomic(ctx, func(tx *DB) error {
		user, err := tx.GetProxyUser(ctx, userID)
		if err != nil {
			return err
		}

		// 1. Validate direct Path changes.
		seenPaths := map[string]bool{}
		for _, c := range changes {
			if seenPaths[c.PathID] {
				return fmt.Errorf("duplicate Path %q", c.PathID)
			}
			seenPaths[c.PathID] = true
			p, err := tx.GetPath(ctx, c.PathID)
			if err != nil {
				return err
			}
			if p.Visibility != PathVisibilitySelectable {
				return fmt.Errorf("Path is dependency-only")
			}
			if c.Enabled && !p.Enabled {
				return fmt.Errorf("Path is disabled")
			}
		}

		// 2. Validate group subscription changes.
		seenGroups := map[string]bool{}
		for _, gc := range groupChanges {
			if seenGroups[gc.GroupID] {
				return fmt.Errorf("duplicate group %q", gc.GroupID)
			}
			seenGroups[gc.GroupID] = true
			if gc.Enabled {
				g, err := tx.q.GetPathGroup(ctx, gc.GroupID)
				if err != nil {
					return err
				}
				if g.Enabled != 1 {
					return fmt.Errorf("group %q is disabled", g.Name)
				}
			}
		}

		// 3. Apply group detachments first (copy current group member Paths into
		// direct grants, then unsubscribe) so subsequent direct changes in the same
		// request can immediately uncheck individual Paths if desired.
		if len(detachGroupIDs) > 0 {
			members, err := tx.q.ListPathGroupMembers(ctx)
			if err != nil {
				return err
			}
			for _, gid := range detachGroupIDs {
				for _, m := range members {
					if m.GroupID != gid {
						continue
					}
					if err := tx.q.SetDirectPathGrant(ctx, store.SetDirectPathGrantParams{
						ProxyUserID: user.ID,
						PathID:      m.PathID,
					}); err != nil {
						return err
					}
				}
				if err := tx.q.RemoveUserPathGroupGrant(ctx, store.RemoveUserPathGroupGrantParams{
					ProxyUserID: user.ID,
					GroupID:     gid,
				}); err != nil {
					return err
				}
			}
		}

		// 4. Apply dynamic group subscription changes.
		for _, gc := range groupChanges {
			if gc.Enabled {
				err = tx.q.AddUserPathGroupGrant(ctx, store.AddUserPathGroupGrantParams{
					ProxyUserID: user.ID,
					GroupID:     gc.GroupID,
				})
			} else {
				err = tx.q.RemoveUserPathGroupGrant(ctx, store.RemoveUserPathGroupGrantParams{
					ProxyUserID: user.ID,
					GroupID:     gc.GroupID,
				})
			}
			if err != nil {
				return err
			}
		}

		// 5. Apply direct Path changes.
		for _, c := range changes {
			if c.Enabled {
				err = tx.q.SetDirectPathGrant(ctx, store.SetDirectPathGrantParams{
					ProxyUserID: user.ID,
					PathID:      c.PathID,
				})
			} else {
				err = tx.q.DeleteDirectPathGrant(ctx, store.DeleteDirectPathGrantParams{
					ProxyUserID: user.ID,
					PathID:      c.PathID,
				})
			}
			if err != nil {
				return err
			}
		}

		return tx.reconcilePathGrants(ctx, user.ID)
	})
}
