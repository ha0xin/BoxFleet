package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/haoxin/boxfleet/internal/id"
	store "github.com/haoxin/boxfleet/internal/server/store/sqlc"
)

const MaxPathGroupMembers = 200

type PathGroup struct {
	SelectedUserCount int64    `json:"selected_user_count"`
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Enabled           bool     `json:"enabled"`
	Revision          int64    `json:"revision"`
	PathIDs           []string `json:"path_ids"`
	UserIDs           []string `json:"user_ids"`
}

// PathGroupChange is also the canonical input to the impact preview. Preview
// tokens bind the exact operation to all authorization state, not just the group.
type PathGroupChange struct {
	Operation    string   `json:"operation"` // save, delete
	GroupID      string   `json:"group_id"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Enabled      bool     `json:"enabled"`
	Revision     int64    `json:"revision"`
	PathIDs      []string `json:"path_ids"`
	PreviewToken string   `json:"preview_token"`
}

type PathGroupUserImpact struct {
	UserID   string   `json:"user_id"`
	UserName string   `json:"user_name"`
	Added    []string `json:"added"`
	Removed  []string `json:"removed"`
	Retained []string `json:"retained"`
}

type PathGroupImpact struct {
	PreviewToken string                `json:"preview_token"`
	GroupID      string                `json:"group_id"`
	Users        []PathGroupUserImpact `json:"users"`
	NodeIDs      []string              `json:"node_ids"`
}

type PathAccessSources struct {
	Direct bool           `json:"direct"`
	Groups []PathGroupRef `json:"groups"`
}

type PathGroupRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type PathGroupHistory struct {
	ID        string          `json:"id"`
	CreatedAt string          `json:"created_at"`
	Change    json.RawMessage `json:"change"`
	Impact    json.RawMessage `json:"impact"`
}

func (db *DB) ListPathGroupHistory(ctx context.Context, groupID string) ([]PathGroupHistory, error) {
	rows, err := db.q.ListPathGroupChanges(ctx, groupID)
	if err != nil {
		return nil, err
	}
	out := make([]PathGroupHistory, 0, len(rows))
	for _, r := range rows {
		out = append(out, PathGroupHistory{ID: r.ID, CreatedAt: r.CreatedAt, Change: json.RawMessage(r.ChangeJson), Impact: json.RawMessage(r.ImpactJson)})
	}
	return out, nil
}

func (db *DB) ListPathGroups(ctx context.Context) ([]PathGroup, error) {
	rows, err := db.q.ListPathGroups(ctx)
	if err != nil {
		return nil, err
	}
	members, err := db.q.ListPathGroupMembers(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := db.q.ListPathGroupSelectionCounts(ctx)
	if err != nil {
		return nil, err
	}
	selectedCounts := map[string]int64{}
	for _, c := range counts {
		selectedCounts[c.GroupID] = c.SelectedUserCount
	}
	membersByGroup := map[string][]string{}
	for _, m := range members {
		membersByGroup[m.GroupID] = append(membersByGroup[m.GroupID], m.PathID)
	}
	out := make([]PathGroup, 0, len(rows))
	for _, r := range rows {
		g := PathGroup{
			SelectedUserCount: selectedCounts[r.ID],
			ID:                r.ID,
			Name:              r.Name,
			Description:       r.Description,
			Enabled:           r.Enabled == 1,
			Revision:          r.Revision,
			PathIDs:           []string{},
			UserIDs:           []string{},
		}
		g.PathIDs = append(g.PathIDs, membersByGroup[g.ID]...)
		out = append(out, g)
	}
	return out, nil
}

func (db *DB) UserPathSources(ctx context.Context, userID string) (map[string]PathAccessSources, error) {
	user, err := db.GetProxyUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	direct, err := db.q.ListUserDirectPathGrants(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	out := map[string]PathAccessSources{}
	for _, d := range direct {
		if d.Enabled == 1 {
			out[d.PathID] = PathAccessSources{Direct: true, Groups: []PathGroupRef{}}
		}
	}
	return out, nil
}

func containsID(ids []string, id string) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

var errPathGroupPreview = errors.New("rollback path group preview")
var ErrPathGroupConflict = errors.New("authorization changed; reload the group and review the changes again")

// ChangePathGroup preflights and commits Path group inventory edits in one
// BEGIN IMMEDIATE transaction. Groups are selection shortcuts, so inventory
// edits never modify user permissions directly.
func (db *DB) ChangePathGroup(ctx context.Context, change PathGroupChange, preview bool) (impact PathGroupImpact, err error) {
	err = db.atomic(ctx, func(tx *DB) error {
		state, e := tx.q.PathGroupPreviewState(ctx)
		if e != nil {
			return e
		}
		canonical := change
		canonical.PreviewToken = ""
		raw, e := json.Marshal(canonical)
		if e != nil {
			return e
		}
		sum := sha256.Sum256(append([]byte(state), raw...))
		token := hex.EncodeToString(sum[:])
		if !preview && change.PreviewToken != token {
			return ErrPathGroupConflict
		}
		impact = PathGroupImpact{PreviewToken: token, GroupID: change.GroupID, Users: []PathGroupUserImpact{}, NodeIDs: []string{}}
		switch change.Operation {
		case "save":
			if e := tx.applySavePathGroupTx(ctx, &change, &impact); e != nil {
				return e
			}
		case "delete":
			if e := tx.applyDeletePathGroupTx(ctx, change); e != nil {
				return e
			}
		default:
			return fmt.Errorf("unsupported group operation %q", change.Operation)
		}
		if preview {
			return errPathGroupPreview
		}
		return tx.recordPathGroupChangeTx(ctx, change, impact)
	})
	if errors.Is(err, errPathGroupPreview) {
		err = nil
	}
	return
}

func (tx *DB) applySavePathGroupTx(ctx context.Context, change *PathGroupChange, impact *PathGroupImpact) error {
	name := strings.TrimSpace(change.Name)
	if name == "" || len(name) > 100 || len(change.Description) > 2000 {
		return fmt.Errorf("group name must contain 1–100 bytes; description at most 2000 bytes")
	}
	if len(change.PathIDs) > MaxPathGroupMembers {
		return fmt.Errorf("group may contain at most %d Paths", MaxPathGroupMembers)
	}
	seen := make(map[string]bool, len(change.PathIDs))
	for _, pid := range change.PathIDs {
		if seen[pid] {
			return fmt.Errorf("duplicate Path %q", pid)
		}
		seen[pid] = true
		p, err := tx.GetPath(ctx, pid)
		if err != nil {
			return err
		}
		if p.Visibility != PathVisibilitySelectable {
			return fmt.Errorf("Path %q is dependency-only", p.Name)
		}
		ep, err := tx.GetEndpoint(ctx, p.EndpointID)
		if err != nil {
			return err
		}
		if _, _, err = tx.ResolveEndpoint(ctx, ep); err != nil {
			return err
		}
	}
	if change.GroupID == "" {
		gid, err := id.New("pgrp")
		if err != nil {
			return err
		}
		change.GroupID = gid
		impact.GroupID = gid
		if err := tx.q.CreatePathGroup(ctx, store.CreatePathGroupParams{
			ID: gid, Name: name, Description: strings.TrimSpace(change.Description), Enabled: boolToInt64(change.Enabled),
		}); err != nil {
			return err
		}
	} else {
		n, err := tx.q.UpdatePathGroup(ctx, store.UpdatePathGroupParams{
			ID: change.GroupID, Name: name, Description: strings.TrimSpace(change.Description), Enabled: boolToInt64(change.Enabled), Revision: change.Revision,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrPathGroupConflict
		}
	}
	if err := tx.q.DeletePathGroupMembers(ctx, change.GroupID); err != nil {
		return err
	}
	for i, p := range change.PathIDs {
		if err := tx.q.AddPathGroupMember(ctx, store.AddPathGroupMemberParams{GroupID: change.GroupID, PathID: p, SortOrder: int64(i)}); err != nil {
			return err
		}
	}
	return nil
}

func (tx *DB) applyDeletePathGroupTx(ctx context.Context, change PathGroupChange) error {
	g, err := tx.q.GetPathGroup(ctx, change.GroupID)
	if err != nil {
		return err
	}
	if g.Revision != change.Revision {
		return ErrPathGroupConflict
	}
	_, err = tx.q.ArchivePathGroup(ctx, change.GroupID)
	return err
}

func (tx *DB) recordPathGroupChangeTx(ctx context.Context, change PathGroupChange, impact PathGroupImpact) error {
	change.PreviewToken = ""
	changeJSON, err := json.Marshal(change)
	if err != nil {
		return err
	}
	auditImpact := impact
	auditImpact.PreviewToken = ""
	impactJSON, err := json.Marshal(auditImpact)
	if err != nil {
		return err
	}
	eventID, err := id.New("gchange")
	if err != nil {
		return err
	}
	return tx.q.RecordPathGroupChange(ctx, store.RecordPathGroupChangeParams{
		ID: eventID, GroupID: impact.GroupID, ChangeJson: string(changeJSON), ImpactJson: string(impactJSON),
	})
}

// Rebuild the authorization projection from current selection. Previous
// PathAccess/credential flags are outputs, not authorization inputs.
func (db *DB) reconcilePathGrants(ctx context.Context, userID string) error {
	user, err := db.GetProxyUser(ctx, userID)
	if err != nil {
		return err
	}
	desired, err := db.q.ListUserDesiredPathIDs(ctx, user.ID)
	if err != nil {
		return err
	}
	rows, err := db.q.ListUserPathAccessesIncludingInactive(ctx, user.ID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if !containsID(desired, r.PathID) && r.Enabled == 1 && !r.DeletedAt.Valid {
			if _, err = db.q.SoftDeletePathAccess(ctx, store.SoftDeletePathAccessParams{PathID: r.PathID, ProxyUserID: user.ID}); err != nil {
				return err
			}
		}
	}
	for _, pid := range desired {
		if err = db.ensurePathCredentials(ctx, user, pid); err != nil {
			return err
		}
		if _, err = db.grantPathAccess(ctx, user.ID, pid); err != nil {
			return err
		}
	}
	if err = db.validatePublishedNamesForUser(ctx, user.ID, "", nil); err != nil {
		return err
	}
	return disableUnusedProxyCredentialsTx(ctx, db.q, user)
}
