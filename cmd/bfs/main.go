package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/haoxin/boxfleet/internal/server/api"
	"github.com/haoxin/boxfleet/internal/server/db"
	"github.com/haoxin/boxfleet/internal/server/install"
)

var (
	version      = "dev"
	agentVersion = "dev"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := newServerCommand().ExecuteContext(ctx); err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
}

func newServerCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "bfs",
		Short:         "Run the BoxFleet management server",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runServer(cmd.Context())
		},
	}
	cmd.Flags().String("addr", "127.0.0.1:8080", "HTTP listen address")
	cmd.Flags().String("db", "boxfleet.db", "SQLite database path")
	cmd.Flags().String("clickhouse-dsn", "", "optional ClickHouse DSN for columnar connection_events telemetry")
	cmd.Flags().String("artifact-dir", "", "directory served under /artifacts")
	cmd.Flags().String("node-release", "", "published release supplying node artifacts (defaults to server version)")
	cmd.Flags().String("admin-token", "", "admin API bearer token")
	cmd.Flags().String("admin-path-token", "", "path segment that gates admin UI and admin API routes")
	cmd.Flags().String("client-ip-source", "direct", "node source IP observation: direct or cloudflare")
	cmd.Flags().String("trusted-proxy-cidrs", "", "comma-separated CIDRs of directly connecting trusted proxies")
	cmd.Flags().Bool("allow-insecure-admin", false, "allow admin API without a bearer token")

	viper.SetEnvPrefix("BOXFLEET")
	viper.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	viper.AutomaticEnv()
	for _, name := range []string{"addr", "db", "clickhouse-dsn", "artifact-dir", "node-release", "admin-token", "admin-path-token", "allow-insecure-admin", "client-ip-source", "trusted-proxy-cidrs"} {
		_ = viper.BindPFlag(name, cmd.Flags().Lookup(name))
	}
	return cmd
}

func runServer(ctx context.Context) error {
	addr := viper.GetString("addr")
	dbPath := viper.GetString("db")
	artifactDir := viper.GetString("artifact-dir")
	adminToken := strings.TrimSpace(viper.GetString("admin-token"))
	adminPathToken := strings.Trim(strings.TrimSpace(viper.GetString("admin-path-token")), "/")
	allowInsecureAdmin := viper.GetBool("allow-insecure-admin")
	if adminToken == "" && !allowInsecureAdmin {
		return errors.New("admin token is required; set BOXFLEET_ADMIN_TOKEN or pass --allow-insecure-admin for local development")
	}

	source := viper.GetString("client-ip-source")
	var proxyCIDRs []string
	for _, cidr := range strings.Split(viper.GetString("trusted-proxy-cidrs"), ",") {
		if cidr = strings.TrimSpace(cidr); cidr != "" {
			proxyCIDRs = append(proxyCIDRs, cidr)
		}
	}
	if err := api.ValidateClientIPOptions(source, proxyCIDRs); err != nil {
		return err
	}
	logger := zerolog.New(os.Stderr).With().Timestamp().Logger()
	store, err := db.OpenSQLite(dbPath)
	if err != nil {
		logger.Error().Err(err).Str("db", dbPath).Msg("open database")
		return err
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		logger.Error().Err(err).Msg("migrate database")
		return err
	}
	clickhouseDSN := strings.TrimSpace(viper.GetString("clickhouse-dsn"))
	if clickhouseDSN != "" {
		retentionDays, err := store.ConnectionEventRetentionDays(ctx)
		if err != nil {
			logger.Error().Err(err).Msg("read connection event retention days")
			return err
		}
		chCtx, chCancel := context.WithTimeout(ctx, 15*time.Second)
		chStore, err := db.OpenClickHouseEventStore(chCtx, clickhouseDSN, retentionDays)
		chCancel()
		if err != nil {
			logger.Error().Err(err).Msg("open clickhouse event store")
			return err
		}
		store.SetConnectionEventStore(chStore)
		logger.Info().Int64("retention_days", retentionDays).Msg("clickhouse connection event store enabled")
	}
	store.StartConnectionEventMaintenance(ctx, func(err error) {
		logger.Warn().Err(err).Msg("flush stale active connections")
	})
	store.StartTrafficProviderSync(ctx, func(nodeID string, err error) {
		logger.Warn().Str("node_id", nodeID).Err(err).Msg("sync node traffic provider")
	})
	if allowInsecureAdmin {
		logger.Warn().Msg("admin API authentication disabled by --allow-insecure-admin")
	}
	faviconCacheDir := ""
	if dbPath != "" && dbPath != ":memory:" {
		faviconCacheDir = filepath.Join(filepath.Dir(dbPath), "favicons")
	}
	router := api.NewRouter(api.Options{
		Logger:             &logger,
		MaintenanceContext: ctx,
		ClientIPSource:     source,
		TrustedProxyCIDRs:  proxyCIDRs,
		DB:                 store,
		ArtifactDir:        artifactDir,
		FaviconCacheDir:    faviconCacheDir,
		AdminToken:         adminToken,
		AdminPathToken:     adminPathToken,
		AllowInsecureAdmin: allowInsecureAdmin,
		Version:            version,
		NodeRelease:        strings.TrimSpace(viper.GetString("node-release")),
		AgentVersion:       agentVersion,
		Repo:               install.DefaultRepo,
		SingBoxVersion:     install.DefaultSingBoxVersion,
	})

	server := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		// The node operations long-poll blocks up to 45s server-side, so the write
		// deadline has to stay comfortably above that or claims would be cut off.
		WriteTimeout: 90 * time.Second,
		IdleTimeout:  2 * time.Minute,
	}

	logger.Info().Str("addr", addr).Str("db", dbPath).Str("artifact_dir", artifactDir).Str("version", version).Bool("admin_auth", adminToken != "").Bool("admin_path_token", adminPathToken != "").Msg("starting boxfleet-server")
	serveErr := make(chan error, 1)
	go func() {
		err := server.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	select {
	case err := <-serveErr:
		if err != nil {
			logger.Error().Err(err).Msg("server stopped")
			return err
		}
		return nil
	case <-ctx.Done():
	}

	// Idle long-poll claims exit immediately when ctx cancels; 15s is plenty
	// for normal in-flight HTTP requests to drain.
	logger.Info().Msg("shutting down boxfleet-server")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error().Err(err).Msg("graceful shutdown")
		return err
	}
	if err := store.FlushActiveConnections(shutdownCtx); err != nil {
		logger.Warn().Err(err).Msg("flush active connections on shutdown")
	}
	return <-serveErr
}
