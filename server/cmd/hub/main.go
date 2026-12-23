package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/unownone/jobos/server/internal/blob"
	"github.com/unownone/jobos/server/internal/boardsync"
	"github.com/unownone/jobos/server/internal/cache"
	"github.com/unownone/jobos/server/internal/config"
	"github.com/unownone/jobos/server/internal/httpapi"
	"github.com/unownone/jobos/server/internal/realtime"
	"github.com/unownone/jobos/server/internal/store"
	"github.com/unownone/jobos/server/internal/telemetry"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "migrate":
			os.Exit(runMigrate(os.Args[2:]))
		case "help", "-h", "--help":
			printHelp()
			return
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
			printHelp()
			os.Exit(2)
		}
	}
	runServer()
}

func printHelp() {
	fmt.Fprintf(os.Stderr, `jobOS Hub

Usage:
  hub                 Start the HTTP API (migrates first only when HUB_MIGRATE_ON_START=true)
  hub migrate         Apply pending goose migrations, then exit
  hub migrate status  Print goose_db_version
  hub migrate down 1  Roll back one version (manual; baseline cannot go down)
  hub help            Show this help

Migrations are manual unless HUB_MIGRATE_ON_START=true. Run hub migrate against DATABASE_URL before deploying
a revision that needs new tables or indexes (Cloud Run Job, compose one-shot,
or docker run --rm ... hub migrate).
`)
}

func runMigrate(args []string) int {
	log := telemetry.Init(telemetry.Options{})
	defer func() { _ = telemetry.Shutdown(context.Background()) }()

	if len(args) > 0 {
		switch args[0] {
		case "status":
			if len(args) != 1 {
				fmt.Fprintf(os.Stderr, "usage: hub migrate status\n")
				return 2
			}
		case "down":
			if len(args) != 2 || args[1] != "1" {
				fmt.Fprintf(os.Stderr, "usage: hub migrate down 1\n")
				return 2
			}
		default:
			fmt.Fprintf(os.Stderr, "unknown migrate subcommand %q\n\n", args[0])
			printHelp()
			return 2
		}
	}

	cfg := config.Load()
	cfg.Plug()
	if cfg.DatabaseURL == "" {
		log.Error("migrate requires DATABASE_URL")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	p, err := store.OpenPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("migrate open failed", "error.message", err.Error())
		return 1
	}
	defer p.Close()

	switch {
	case len(args) == 0:
		if err := p.Migrate(ctx); err != nil {
			log.Error("migrate failed", "error.message", err.Error())
			return 1
		}
		log.Info("migrate ok", "store", "postgres")
		return 0
	case args[0] == "status":
		if err := p.MigrateStatus(ctx, os.Stdout); err != nil {
			log.Error("migrate status failed", "error.message", err.Error())
			return 1
		}
		return 0
	case args[0] == "down":
		if len(args) != 2 || args[1] != "1" {
			fmt.Fprintf(os.Stderr, "usage: hub migrate down 1\n")
			return 2
		}
		if err := p.MigrateDown(ctx); err != nil {
			log.Error("migrate down failed", "error.message", err.Error())
			return 1
		}
		log.Info("migrate down ok", "store", "postgres")
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown migrate subcommand %q\n\n", args[0])
		printHelp()
		return 2
	}
}

func runServer() {
	log := telemetry.Init(telemetry.Options{})
	defer func() { _ = telemetry.Shutdown(context.Background()) }()

	cfg := config.Load()
	cfg.Plug()
	if err := cfg.ResolveFirebase(context.Background()); err != nil {
		log.Error("Firebase discovery failed", "error.message", err.Error())
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var db store.Store
	var err error
	for {
		db, err = store.Open(ctx, cfg.DatabaseURL)
		if err == nil || cfg.DatabaseURL == "" {
			break
		}
		if !store.RetryableOpenError(err) {
			log.Error("store open failed", "error.message", err.Error())
			os.Exit(1)
		}
		if ctx.Err() != nil {
			log.Error("store open failed", "error.message", err.Error())
			os.Exit(1)
		}
		log.Warn("store open retrying", "error.message", err.Error())
		time.Sleep(time.Second)
	}
	defer db.Close()

	if cfg.MigrateOnStart {
		if pg, ok := db.(*store.Postgres); ok {
			if err := migrateOnStart(pg); err != nil {
				log.Error("migrate on start failed", "error.message", err.Error())
				os.Exit(1)
			}
			log.Info("migrate on start ok", "store", "postgres")
			// Migrating may have used up the startup deadline.
			cancel()
			ctx, cancel = context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
		}
	}

	if checker, ok := db.(interface{ RequireSchema(context.Context) error }); ok {
		if err := checker.RequireSchema(ctx); err != nil {
			log.Error("store schema not ready", "error.message", err.Error())
			os.Exit(1)
		}
	}

	blobs, err := blob.Open(blob.Settings{
		Driver: cfg.BlobDriver, Root: cfg.BlobRoot, Endpoint: cfg.S3Endpoint, Region: cfg.S3Region,
		Bucket: cfg.S3Bucket, AccessKey: cfg.S3AccessKey, SecretKey: cfg.S3SecretKey, UsePathStyle: cfg.S3UsePathStyle,
	})
	if err != nil {
		log.Error("blob open failed", "error.message", err.Error())
		os.Exit(1)
	}
	if ready, ok := blobs.(interface{ EnsureBucket(context.Context) error }); ok {
		if err := ready.EnsureBucket(ctx); err != nil {
			log.Error("blob bucket failed", "error.message", err.Error())
			os.Exit(1)
		}
	}
	hot, err := cache.Open(cfg.RedisURL, os.Getenv("CACHE_DRIVER"))
	if err != nil {
		log.Error("cache open failed", "error.message", err.Error())
		os.Exit(1)
	}
	rt := realtime.New()
	srv := httpapi.New(cfg, db, blobs, hot, rt)
	if pg, ok := db.(*store.Postgres); ok && cfg.FirestoreBoardSync && cfg.FirebaseProjectID != "" && cfg.FirebaseAPIKey != "" {
		workerCtx, stopWorker := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			boardsync.Run(workerCtx, pg, cfg.FirebaseProjectID, boardsync.NewPublisher(cfg.FirebaseProjectID))
		}()
		defer func() { stopWorker(); <-done }()
	}
	seeded := srv.Seed(ctx)
	expiryCtx, stopExpiry := context.WithCancel(context.Background())
	defer stopExpiry()
	sweep := func() {
		if err := srv.SweepExpiry(expiryCtx); err != nil {
			log.Error("expiry sweep failed", "error", err)
		}
	}
	sweep()
	go srv.RunAlerts(expiryCtx, func(err error) { log.Error("expiry notifications failed", "error", err) })
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-expiryCtx.Done():
				return
			case <-ticker.C:
				sweep()
			}
		}
	}()
	log.Info("hub listening",
		"server.address", cfg.Addr,
		"store", db.Name(),
		"cache", hot.Name(),
		"blob", blobs.Name(),
		"seeded_skills", seeded,
		"otel.service.name", telemetry.ServiceName(),
		"otel.logs.exporter", first(os.Getenv("OTEL_LOGS_EXPORTER"), "console"),
	)

	httpSrv := &http.Server{Addr: cfg.Addr, Handler: srv.Router()}
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("http server stopped", "error.message", err.Error())
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	log.Info("hub shutting down")
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Warn("hub graceful shutdown incomplete", "error.message", err.Error())
		_ = httpSrv.Close()
	}
}

func migrateOnStart(pg *store.Postgres) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return pg.Migrate(ctx)
}

func first(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
