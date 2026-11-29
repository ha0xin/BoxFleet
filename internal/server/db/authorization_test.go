package db

import (
	"context"
	"reflect"
	"testing"
)

func TestDirectPublicationRecomputesAuthorizationAndReusesKey(t *testing.T) {
	for _, index := range []int{0, 2} {
		for _, enableFirst := range []bool{false, true} {
			name := "vless"
			if index == 2 {
				name = "ss2022"
			}
			if enableFirst {
				name += "-enable-first"
			} else {
				name += "-delete-first"
			}
			t.Run(name, func(t *testing.T) {
				ctx := context.Background()
				d := openTestDB(t)
				u, paths, _ := groupFixture(t, d)
				ep, err := d.GetEndpoint(ctx, paths[index].EndpointID)
				if err != nil {
					t.Fatal(err)
				}
				direct, err := d.SetProxyDirectPublication(ctx, ep.ProxyID, true)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = d.GrantPathToUser(ctx, u.ID, direct[0].ID); err != nil {
					t.Fatal(err)
				}
				if _, err = d.GrantPathToUser(ctx, u.ID, paths[index].ID); err != nil {
					t.Fatal(err)
				}
				original, err := d.GetProxyCredentialByIDs(ctx, u.ID, ep.ProxyID)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = d.SetProxyDirectPublication(ctx, ep.ProxyID, false); err != nil {
					t.Fatal(err)
				}
				enable := func() {
					t.Helper()
					if _, err = d.SetProxyDirectPublication(ctx, ep.ProxyID, true); err != nil {
						t.Fatal(err)
					}
				}
				if enableFirst {
					enable()
				}
				if err = d.DeletePath(ctx, paths[index].ID); err != nil {
					t.Fatal(err)
				}
				if !enableFirst {
					enable()
				}
				current, err := d.GetProxyCredentialByIDs(ctx, u.ID, ep.ProxyID)
				if err != nil {
					t.Fatal(err)
				}
				if !current.Enabled || current.ID != original.ID || current.AuthName != original.AuthName || current.CredentialJSON != original.CredentialJSON {
					t.Fatal("order changed authorization or retained authentication identity")
				}
				rows, err := d.ListProxyCredentialsByNode(ctx, original.NodeName)
				if err != nil || len(rows) != 1 {
					t.Fatalf("node credentials=%d err=%v", len(rows), err)
				}
				assertGroupPaths(t, d, u.ID, direct[0])
			})
		}
	}
}

func TestAuthorizationIgnoresHistoricalProjectionAndReadsDoNotWrite(t *testing.T) {
	ctx := context.Background()
	d := openTestDB(t)
	u, paths, proxies := groupFixture(t, d)
	if _, err := d.GrantPathToUser(ctx, u.ID, paths[0].ID); err != nil {
		t.Fatal(err)
	}
	expected, err := d.ListProxyCredentialsByNode(ctx, proxies[0].NodeName)
	if err != nil || len(expected) != 1 {
		t.Fatalf("fixture: %v", err)
	}
	// Simulate precisely the stale enabled flag observed in production, and an
	// independently lost PathAccess projection. Neither is an authorization input.
	if _, err = d.sql.Exec(`UPDATE proxy_accesses SET enabled=0,deleted_at='2000-01-01T00:00:00Z'; DELETE FROM path_accesses`); err != nil {
		t.Fatal(err)
	}
	before, err := d.q.PathGroupPreviewState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		actual, err := d.ListProxyCredentialsByNode(ctx, proxies[0].NodeName)
		if err != nil || !reflect.DeepEqual(expected, actual) {
			t.Fatalf("cached state changed effective credentials: %v", err)
		}
		assertGroupPaths(t, d, u.ID, paths[0])
	}
	after, err := d.q.PathGroupPreviewState(ctx)
	if err != nil || before != after {
		t.Fatal("authorization read mutated persistent state")
	}
	if err = d.ChangeUserPathSelection(ctx, u.ID, []PathSelectionChange{{PathID: paths[0].ID, Enabled: false}}); err != nil {
		t.Fatal(err)
	}
	actual, err := d.ListProxyCredentialsByNode(ctx, proxies[0].NodeName)
	if err != nil || len(actual) != 0 {
		t.Fatal("retained key granted unselected Path")
	}
	if err = d.ChangeUserPathSelection(ctx, u.ID, []PathSelectionChange{{PathID: paths[0].ID, Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	actual, err = d.ListProxyCredentialsByNode(ctx, proxies[0].NodeName)
	if err != nil || len(actual) != 1 || actual[0].CredentialJSON != expected[0].CredentialJSON {
		t.Fatal("regrant failed to reuse retained key")
	}
}

func TestRotateRetainedKeyIsUsedOnLaterRegrant(t *testing.T) {
	ctx := context.Background()
	d := openTestDB(t)
	u, paths, proxies := groupFixture(t, d)
	for _, p := range []Path{paths[0], paths[2]} {
		if _, err := d.GrantPathToUser(ctx, u.ID, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	original, err := d.getProxyCredentialByIDs(ctx, u.ID, proxies[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.RevokePathAccess(ctx, u.ID, paths[0].ID); err != nil {
		t.Fatal(err)
	}
	if count, err := d.RotateUserCredentials(ctx, u.ID); err != nil || count != 2 {
		t.Fatalf("rotation count=%d err=%v", count, err)
	}
	rotated, err := d.getProxyCredentialByIDs(ctx, u.ID, proxies[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if rotated.CredentialJSON == original.CredentialJSON || rotated.AuthName != original.AuthName || rotated.ID != original.ID {
		t.Fatal("rotation changed identity or failed to replace retained key")
	}
	if _, err = d.GrantPathToUser(ctx, u.ID, paths[0].ID); err != nil {
		t.Fatal(err)
	}
	regranted, err := d.getProxyCredentialByIDs(ctx, u.ID, proxies[0].ID)
	if err != nil || regranted.CredentialJSON != rotated.CredentialJSON {
		t.Fatal("regrant regenerated or reinstated pre-rotation key")
	}
}

func TestPathReassignmentMaterializesOnlyMissingKeysAndRollsBack(t *testing.T) {
	ctx := context.Background()
	d := openTestDB(t)
	u, paths, proxies := groupFixture(t, d)
	if _, err := d.GrantPathToUser(ctx, u.ID, paths[0].ID); err != nil {
		t.Fatal(err)
	}
	original, err := d.GetProxyCredentialByIDs(ctx, u.ID, proxies[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	other, err := d.GetEndpoint(ctx, paths[2].EndpointID)
	if err != nil {
		t.Fatal(err)
	}
	change := UpdatePathParams{ID: paths[0].ID, Name: paths[0].Name, EndpointID: other.ID, Enabled: true, Visibility: PathVisibilitySelectable}
	before, err := d.q.PathGroupPreviewState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.sql.Exec(`CREATE TRIGGER fail_new_key BEFORE INSERT ON proxy_accesses BEGIN SELECT RAISE(ABORT,'injected key failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err = d.UpdatePath(ctx, change); err == nil {
		t.Fatal("reassignment accepted without its required key")
	}
	after, err := d.q.PathGroupPreviewState(ctx)
	if err != nil || before != after {
		t.Fatal("failed reassignment changed graph or authorization")
	}
	if _, err = d.sql.Exec(`DROP TRIGGER fail_new_key`); err != nil {
		t.Fatal(err)
	}
	if _, err = d.UpdatePath(ctx, change); err != nil {
		t.Fatal(err)
	}
	rows, err := d.ListProxyCredentialsByNode(ctx, proxies[0].NodeName)
	if err != nil || len(rows) != 1 || rows[0].ProxyID != proxies[1].ID {
		t.Fatalf("new graph did not determine credentials: %v", err)
	}
	change.EndpointID = paths[0].EndpointID
	if _, err = d.UpdatePath(ctx, change); err != nil {
		t.Fatal(err)
	}
	rows, err = d.ListProxyCredentialsByNode(ctx, proxies[0].NodeName)
	if err != nil || len(rows) != 1 || rows[0].ID != original.ID || rows[0].CredentialJSON != original.CredentialJSON {
		t.Fatalf("returning to previous proxy changed key: %v", err)
	}
}

func TestEffectiveAuthorizationChecksWholeChainAndPreservesPausedBinding(t *testing.T) {
	ctx := context.Background()
	d := openTestDB(t)
	u, paths, proxies := groupFixture(t, d)
	root, err := d.UpdatePath(ctx, UpdatePathParams{ID: paths[2].ID, Name: paths[2].Name, EndpointID: paths[2].EndpointID, DialerPathID: paths[0].ID, Enabled: true, Visibility: PathVisibilitySelectable})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.GrantPathToUser(ctx, u.ID, root.ID); err != nil {
		t.Fatal(err)
	}
	original, err := d.ListProxyCredentialsByNode(ctx, proxies[0].NodeName)
	if err != nil || len(original) != 2 {
		t.Fatal("chain fixture failed")
	}
	if _, err = d.SetEndpointEnabled(ctx, paths[0].EndpointID, false); err != nil {
		t.Fatal(err)
	}
	rows, err := d.ListProxyCredentialsByNode(ctx, proxies[0].NodeName)
	if err != nil || len(rows) != 0 {
		t.Fatal("broken chain left a partial authorization")
	}
	if _, err = d.SetEndpointEnabled(ctx, paths[0].EndpointID, true); err != nil {
		t.Fatal(err)
	}
	rows, err = d.ListProxyCredentialsByNode(ctx, proxies[0].NodeName)
	if err != nil || !reflect.DeepEqual(rows, original) {
		t.Fatal("reenabling dependency changed retained keys")
	}
	if err = d.SetUserNodeBindingEnabled(ctx, u.ID, proxies[0].NodeID, false); err != nil {
		t.Fatal(err)
	}
	if err = d.reconcilePathGrants(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	binding, err := d.GetUserNodeBinding(ctx, u.ID, proxies[0].NodeID)
	if err != nil || binding.Enabled {
		t.Fatal("recalculation reenabled explicit paused binding")
	}
	rows, err = d.ListProxyCredentialsByNode(ctx, proxies[0].NodeName)
	if err != nil || len(rows) != 0 {
		t.Fatal("paused binding still authorizes traffic")
	}
	if err = d.SetUserNodeBindingEnabled(ctx, u.ID, proxies[0].NodeID, true); err != nil {
		t.Fatal(err)
	}
	rows, err = d.ListProxyCredentialsByNode(ctx, proxies[0].NodeName)
	if err != nil || len(rows) != 2 {
		t.Fatal("binding restoration depends on old credential flags")
	}
	for i := range rows {
		if rows[i].CredentialJSON != original[i].CredentialJSON {
			t.Fatal("binding restoration changed key")
		}
	}
}
