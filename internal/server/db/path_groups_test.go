package db

import (
	"context"
	"errors"
	"testing"

	"github.com/haoxin/boxfleet/migrations"
	"github.com/pressly/goose/v3"
)

func groupFixture(t *testing.T, d *DB) (ProxyUser, []Path, []Proxy) {
	t.Helper()
	ctx := context.Background()
	u, err := d.CreateProxyUser(ctx, CreateProxyUserParams{Name: "group-alice"})
	if err != nil {
		t.Fatal(err)
	}
	n, err := d.CreateNode(ctx, "group-node", "192.0.2.10")
	if err != nil {
		t.Fatal(err)
	}
	publish := false
	proxies := []Proxy{}
	paths := []Path{}
	for i, name := range []string{"group-a", "group-b", "group-c"} {
		proxyIndex := 0
		if i != 1 {
			protocol := ProtocolVLESSReality
			if i == 2 {
				protocol = ProtocolShadowsocks2022
			}
			p, e := d.CreateProxy(ctx, CreateProxyParams{NodeName: n.ID, Name: name, Protocol: protocol, ListenPort: 42000 + i, Enabled: true, SettingsJSON: `{}`, DirectPublish: &publish})
			if e != nil {
				t.Fatal(e)
			}
			proxies = append(proxies, p)
			proxyIndex = len(proxies) - 1
		}
		ep, e := d.EnsureEndpoint(ctx, proxies[proxyIndex].ID, n.Hosts[0].ID)
		if e != nil {
			t.Fatal(e)
		}
		p, e := d.CreatePath(ctx, CreatePathParams{Name: name, EndpointID: ep.ID, Enabled: true, Visibility: PathVisibilitySelectable})
		if e != nil {
			t.Fatal(e)
		}
		paths = append(paths, p)
	}
	return u, paths, proxies
}

func applyGroup(t *testing.T, d *DB, c PathGroupChange) PathGroupImpact {
	t.Helper()
	ctx := context.Background()
	preview, e := d.ChangePathGroup(ctx, c, true)
	if e != nil {
		t.Fatal(e)
	}
	c.PreviewToken = preview.PreviewToken
	result, e := d.ChangePathGroup(ctx, c, false)
	if e != nil {
		t.Fatal(e)
	}
	return result
}
func saveGroup(t *testing.T, d *DB, name string, paths ...Path) PathGroup {
	t.Helper()
	ids := []string{}
	for _, p := range paths {
		ids = append(ids, p.ID)
	}
	r := applyGroup(t, d, PathGroupChange{Operation: "save", Name: name, Enabled: true, PathIDs: ids})
	groups, e := d.ListPathGroups(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	for _, g := range groups {
		if g.ID == r.GroupID {
			return g
		}
	}
	t.Fatal("missing saved group")
	return PathGroup{}
}
func assertGroupPaths(t *testing.T, d *DB, user string, want ...Path) {
	t.Helper()
	got, e := d.ListActivePathAccessesByUser(context.Background(), user)
	if e != nil {
		t.Fatal(e)
	}
	ids := map[string]bool{}
	for _, p := range got {
		ids[p.PathID] = true
	}
	if len(ids) != len(want) {
		t.Fatalf("got Paths %v; want %v", ids, want)
	}
	for _, p := range want {
		if !ids[p.ID] {
			t.Fatalf("missing Path %s", p.Name)
		}
	}
}

func TestPathGroupsRejectLegacyGrantAndDeleteCleanly(t *testing.T) {
	ctx := context.Background()
	d := openTestDB(t)
	_, p, proxies := groupFixture(t, d)
	g := saveGroup(t, d, "shortcut", p[0], p[2])
	if _, err := d.ChangePathGroup(ctx, PathGroupChange{Operation: "grant", GroupID: g.ID}, true); err == nil {
		t.Fatal("accepted unsupported grant operation")
	}
	if _, err := d.ChangePathGroup(ctx, PathGroupChange{Operation: "revoke", GroupID: g.ID}, true); err == nil {
		t.Fatal("accepted unsupported revoke operation")
	}
	if _, err := d.SoftDeleteProxy(ctx, proxies[0].NodeID, proxies[0].ID); err != nil {
		t.Fatal(err)
	}
	groups, err := d.ListPathGroups(ctx)
	if err != nil || len(groups) != 1 || containsID(groups[0].PathIDs, p[0].ID) {
		t.Fatalf("retired Path remained a group member: %+v %v", groups, err)
	}
	applyGroup(t, d, PathGroupChange{Operation: "delete", GroupID: groups[0].ID, Revision: groups[0].Revision})
	groups, err = d.ListPathGroups(ctx)
	if err != nil || len(groups) != 0 {
		t.Fatalf("deleted group still listed: %+v %v", groups, err)
	}
}

func TestPathGroupConcurrentUpdatesRequireNewReview(t *testing.T) {
	ctx := context.Background()
	d := openTestDB(t)
	_, p, _ := groupFixture(t, d)
	g := saveGroup(t, d, "concurrent", p[0])
	changes := []PathGroupChange{{Operation: "save", GroupID: g.ID, Name: "first", Enabled: true, Revision: g.Revision, PathIDs: []string{p[0].ID}}, {Operation: "save", GroupID: g.ID, Name: "second", Enabled: true, Revision: g.Revision, PathIDs: []string{p[2].ID}}}
	for i := range changes {
		r, e := d.ChangePathGroup(ctx, changes[i], true)
		if e != nil {
			t.Fatal(e)
		}
		changes[i].PreviewToken = r.PreviewToken
	}
	results := make(chan error, 2)
	for _, c := range changes {
		go func(c PathGroupChange) { _, e := d.ChangePathGroup(ctx, c, false); results <- e }(c)
	}
	succeeded, conflicted := 0, 0
	for range changes {
		e := <-results
		if e == nil {
			succeeded++
		} else if errors.Is(e, ErrPathGroupConflict) {
			conflicted++
		} else {
			t.Fatal(e)
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("success=%d conflict=%d", succeeded, conflicted)
	}
}

// Seed the historical schema without invoking current authorization readers.
func grantLegacyPathForMigration(ctx context.Context, d *DB, userID, pathID string) (PathAccess, error) {
	user, err := d.GetProxyUser(ctx, userID)
	if err != nil {
		return PathAccess{}, err
	}
	if err = d.ensurePathCredentials(ctx, user, pathID); err != nil {
		return PathAccess{}, err
	}
	return d.grantPathAccess(ctx, user.ID, pathID)
}

func TestPathGroupsMigrationPreservesDirectGrants(t *testing.T) {
	ctx := context.Background()
	d := openTestDB(t)
	goose.SetBaseFS(migrations.FS)
	if e := goose.DownToContext(ctx, d.sql, ".", 33); e != nil {
		t.Fatal(e)
	}
	u, p, _ := groupFixture(t, d)
	if _, e := grantLegacyPathForMigration(ctx, d, u.ID, p[0].ID); e != nil {
		t.Fatal(e)
	}
	if _, e := grantLegacyPathForMigration(ctx, d, u.ID, p[1].ID); e != nil {
		t.Fatal(e)
	}
	if _, e := d.sql.Exec(`UPDATE path_accesses SET enabled=0,deleted_at='2026-10-01' WHERE path_id=?`, p[1].ID); e != nil {
		t.Fatal(e)
	}
	if e := d.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	sources, e := d.UserPathSources(ctx, u.ID)
	if e != nil {
		t.Fatal(e)
	}
	if len(sources) != 1 || !sources[p[0].ID].Direct {
		t.Fatalf("incorrect migration sources: %+v", sources)
	}
	assertGroupPaths(t, d, u.ID, p[0])
}

func TestDynamicPathGroupAutoSyncsSubscribersAndDetach(t *testing.T) {
	ctx := context.Background()
	d := openTestDB(t)
	u, p, _ := groupFixture(t, d)

	// 1. Create group with p[0] and subscribe user u.
	g := saveGroup(t, d, "private-jet", p[0])
	if err := d.ChangeUserAccessSelection(ctx, u.ID, nil, []PathGroupSelectionChange{{GroupID: g.ID, Enabled: true}}, nil); err != nil {
		t.Fatal(err)
	}
	assertGroupPaths(t, d, u.ID, p[0])
	sources, err := d.UserPathSources(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sources[p[0].ID].Direct || len(sources[p[0].ID].Groups) != 1 || sources[p[0].ID].Groups[0].ID != g.ID {
		t.Fatalf("expected group-only source for p[0], got %+v", sources[p[0].ID])
	}

	// 2. Add an extra direct grant p[1]; dynamic group subscription stays intact.
	if err := d.ChangeUserPathSelection(ctx, u.ID, []PathSelectionChange{{PathID: p[1].ID, Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	assertGroupPaths(t, d, u.ID, p[0], p[1])

	// 3. Add p[2] to the group -> user u automatically receives p[2] + credentials!
	impact := applyGroup(t, d, PathGroupChange{
		Operation: "save",
		GroupID:   g.ID,
		Revision:  g.Revision,
		Name:      g.Name,
		Enabled:   true,
		PathIDs:   []string{p[0].ID, p[2].ID},
	})
	if len(impact.Users) != 1 || impact.Users[0].UserID != u.ID || !containsID(impact.Users[0].Added, p[2].ID) {
		t.Fatalf("unexpected group save impact: %+v", impact.Users)
	}
	assertGroupPaths(t, d, u.ID, p[0], p[1], p[2])

	// 4. Remove p[0] from the group -> revoked from user u; direct p[1] and group p[2] remain.
	groups, err := d.ListPathGroups(ctx)
	if err != nil || len(groups) != 1 || len(groups[0].UserIDs) != 1 || groups[0].SelectedUserCount != 1 {
		t.Fatalf("unexpected groups listing: %+v %v", groups, err)
	}
	applyGroup(t, d, PathGroupChange{
		Operation: "save",
		GroupID:   g.ID,
		Revision:  groups[0].Revision,
		Name:      g.Name,
		Enabled:   true,
		PathIDs:   []string{p[2].ID},
	})
	assertGroupPaths(t, d, u.ID, p[1], p[2])

	// 5. Detach group -> p[2] becomes a direct grant; archiving the group keeps p[1], p[2].
	if err := d.ChangeUserAccessSelection(ctx, u.ID, nil, nil, []string{g.ID}); err != nil {
		t.Fatal(err)
	}
	sources, err = d.UserPathSources(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !sources[p[2].ID].Direct || len(sources[p[2].ID].Groups) != 0 {
		t.Fatalf("expected detached direct source for p[2], got %+v", sources[p[2].ID])
	}
	groups, _ = d.ListPathGroups(ctx)
	applyGroup(t, d, PathGroupChange{Operation: "delete", GroupID: g.ID, Revision: groups[0].Revision})
	assertGroupPaths(t, d, u.ID, p[1], p[2])
}
