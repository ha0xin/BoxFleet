package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"cmp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
	"github.com/pressly/goose/v3"

	store "github.com/haoxin/boxfleet/internal/server/store/sqlc"
	"github.com/haoxin/boxfleet/migrations"
)

const sqliteDriver = "sqlite3"
const sqliteMaxOpenConnections = 4

type DB struct {
	sql  *sql.DB
	sqlx *sqlx.DB
	q    *store.Queries
	// lastTrafficDeltaPruneUnix throttles traffic_usage_deltas retention sweeps
	// across concurrent node reports so pruning never contends on the write lock.
	lastTrafficDeltaPruneUnix *atomic.Int64
	// activeConns tracks live unclosed proxy sessions in memory.
	activeConns *ActiveConnectionTracker
	// liveMetrics tracks each node's latest probe metrics snapshot in memory.
	liveMetrics *NodeMetricsTracker
	// eventStore is an optional columnar backend (ClickHouse) for connection_events.
	eventStore ConnectionEventStore
	// Optional overrides for traffic provider API tests (e.g. KiwiVM).
	kiwiVMBaseURL      string
	providerHTTPClient *http.Client
	// transactional is only set on a private, transaction-scoped facade.
	transactional bool
}

// SetConnectionEventStore attaches a columnar backend (such as ClickHouse) for
// connection_events reads and writes. Must be called during server startup
// before serving traffic.
func (db *DB) SetConnectionEventStore(eventStore ConnectionEventStore) {
	db.eventStore = eventStore
}

func (db *DB) withTx(ctx context.Context, fn func(*store.Queries) error) error {
	if db.transactional {
		return fn(db.q)
	}
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	qtx := db.q.WithTx(tx)
	if err := fn(qtx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// atomic gives composed domain operations the same query handle and transaction.
// The scoped facade never escapes the callback; it does not mutate the shared DB.
func (db *DB) atomic(ctx context.Context, fn func(*DB) error) error {
	return db.withTx(ctx, func(q *store.Queries) error {
		return fn(&DB{
			sql:                       db.sql,
			sqlx:                      db.sqlx,
			q:                         q,
			lastTrafficDeltaPruneUnix: db.lastTrafficDeltaPruneUnix,
			activeConns:               db.activeConns,
			liveMetrics:               db.liveMetrics,
			eventStore:                db.eventStore,
			kiwiVMBaseURL:             db.kiwiVMBaseURL,
			providerHTTPClient:        db.providerHTTPClient,
			transactional:             true,
		})
	})
}

type MigrationStatus struct {
	CurrentVersion int
	LatestVersion  int
	Pending        []Migration
}

type Migration struct {
	Version int
	Name    string
	Path    string
	SQL     string
}

func OpenSQLite(path string) (*DB, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("database path is required")
	}
	sqlDB, err := sql.Open(sqliteDriver, sqliteDSN(path))
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(sqliteMaxOpenConnections)
	sqlDB.SetMaxIdleConns(sqliteMaxOpenConnections)
	sqlDB.SetConnMaxLifetime(0)

	db := &DB{
		sql:                       sqlDB,
		sqlx:                      sqlx.NewDb(sqlDB, sqliteDriver),
		q:                         store.New(sqlDB),
		lastTrafficDeltaPruneUnix: &atomic.Int64{},
		activeConns:               newActiveConnectionTracker(),
		liveMetrics:               newNodeMetricsTracker(),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.configure(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return db, nil
}

// sqliteDSN opens every pooled connection with BEGIN IMMEDIATE. Several
// transactions read before they write, and in WAL mode a deferred transaction
// whose read snapshot goes stale fails the first write with SQLITE_BUSY_SNAPSHOT
// straight away — busy_timeout does not cover snapshot upgrades. Taking the
// write lock up front turns that spurious failure into a normal busy wait.
func sqliteDSN(path string) string {
	escaped := strings.ReplaceAll(url.PathEscape(path), "%2F", "/")
	return "file:" + escaped +
		"?_foreign_keys=on&_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000&_txlock=immediate"
}

func (db *DB) Close() error {
	if db == nil {
		return nil
	}
	var errs []error
	if db.eventStore != nil {
		if err := db.eventStore.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if db.sql != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = db.sql.ExecContext(ctx, "PRAGMA optimize")
		cancel()
		if err := db.sql.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (db *DB) configure(ctx context.Context) error {
	pragmas := []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA journal_mode = WAL",
		"PRAGMA synchronous = NORMAL",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA cache_size = -16000",
		"PRAGMA temp_store = MEMORY",
	}
	for _, pragma := range pragmas {
		if _, err := db.sql.ExecContext(ctx, pragma); err != nil {
			return fmt.Errorf("%s: %w", pragma, err)
		}
	}
	return nil
}

func (db *DB) Migrate(ctx context.Context) (resultErr error) {
	if err := goose.SetDialect("sqlite3"); err != nil {
		return err
	}
	goose.SetLogger(goose.NopLogger())
	goose.SetBaseFS(migrations.FS)
	// SQLite table rebuilds must not cascade through historical foreign keys.
	// Keep migrations on one connection so the pragma cannot land on another
	// pooled connection. Migration 028 checks every foreign key before commit.
	db.sql.SetMaxOpenConns(1)
	db.sql.SetMaxIdleConns(1)
	defer func() {
		if _, err := db.sql.ExecContext(context.Background(), "PRAGMA foreign_keys = ON"); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("restore foreign key enforcement: %w", err))
		}
		db.sql.SetMaxOpenConns(sqliteMaxOpenConnections)
		db.sql.SetMaxIdleConns(sqliteMaxOpenConnections)
	}()
	if _, err := db.sql.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	return goose.UpContext(ctx, db.sql, ".")
}

func (db *DB) Status(ctx context.Context) (MigrationStatus, error) {
	if err := goose.SetDialect("sqlite3"); err != nil {
		return MigrationStatus{}, err
	}
	all, err := LoadMigrations()
	if err != nil {
		return MigrationStatus{}, err
	}
	status := MigrationStatus{}
	if len(all) > 0 {
		status.LatestVersion = all[len(all)-1].Version
	}
	current, err := goose.GetDBVersionContext(ctx, db.sql)
	if err != nil {
		return MigrationStatus{}, err
	}
	if current < 0 {
		current = 0
	}
	status.CurrentVersion = int(current)
	for _, migration := range all {
		if migration.Version > status.CurrentVersion {
			status.Pending = append(status.Pending, migration)
		}
	}
	return status, nil
}

func LoadMigrations() ([]Migration, error) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return nil, err
	}
	var out []Migration
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version, name, ok := parseMigrationName(entry.Name())
		if !ok {
			continue
		}
		content, err := fs.ReadFile(migrations.FS, entry.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, Migration{
			Version: version,
			Name:    name,
			Path:    entry.Name(),
			SQL:     string(content),
		})
	}
	slices.SortFunc(out, func(a, b Migration) int {
		return cmp.Compare(a.Version, b.Version)
	})
	return out, nil
}

func parseMigrationName(filename string) (int, string, bool) {
	base := strings.TrimSuffix(filename, ".sql")
	parts := strings.SplitN(base, "_", 2)
	if len(parts) != 2 {
		return 0, "", false
	}
	version, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, "", false
	}
	return version, parts[1], true
}
