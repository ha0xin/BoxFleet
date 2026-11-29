package render

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/haoxin/boxfleet/internal/server/db"
)

func TestServerAndSubscriptionIgnoreAuthorizationProjectionState(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "authorization.db")
	store, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	seedVLESSRealityFixture(t, ctx, store)
	server, err := RenderNodeConfig(ctx, store, "azus")
	if err != nil {
		t.Fatal(err)
	}
	client, err := RenderMihomoProxyProvider(ctx, store, "alice")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err = raw.ExecContext(ctx, `UPDATE proxy_accesses SET enabled=0,deleted_at='2000-01-01';DELETE FROM path_accesses`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		got, err := RenderNodeConfig(ctx, store, "azus")
		if err != nil || !bytes.Equal(server, got) {
			t.Fatalf("server config depends on projection history: %v", err)
		}
		got, err = RenderMihomoProxyProvider(ctx, store, "alice")
		if err != nil || !bytes.Equal(client, got) {
			t.Fatalf("subscription depends on projection history: %v", err)
		}
	}
	var count int
	if err = raw.QueryRowContext(ctx, "SELECT COUNT(*) FROM path_accesses").Scan(&count); err != nil || count != 0 {
		t.Fatal("render repaired projection")
	}
}
