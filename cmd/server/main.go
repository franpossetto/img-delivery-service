package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/config"
	"github.com/franpossetto/img-delivery-service/internal/config/sqlite"
	"github.com/franpossetto/img-delivery-service/internal/crypto"
	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/httpapi"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
	"github.com/franpossetto/img-delivery-service/internal/processor/vips"
	"github.com/franpossetto/img-delivery-service/internal/storage"
	"github.com/franpossetto/img-delivery-service/internal/storage/s3"
)

func main() {
	runtimeCfg, err := config.LoadRuntimeFromEnv()
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("failed to load runtime config", "error", err)
		os.Exit(1)
	}

	logger := newLogger(runtimeCfg.LogLevel)

	var (
		cfgStore domain.ConfigStore
		resolver domain.UploaderResolver
		cleanup  func()
	)

	switch runtimeCfg.StorageDriver {
	case "sqlite":
		cipher, err := crypto.NewCipherFromString(runtimeCfg.MasterKey)
		if err != nil {
			logger.Error("failed to initialize MASTER_KEY cipher", "error", err)
			os.Exit(1)
		}
		sqlStore, err := sqlite.Open(runtimeCfg.SQLitePath, cipher)
		if err != nil {
			logger.Error("failed to open sqlite config store", "path", runtimeCfg.SQLitePath, "error", err)
			os.Exit(1)
		}
		cleanup = func() { _ = sqlStore.Close() }
		cfgStore = sqlStore
		resolver = storage.NewRegistry(sqlStore)
		logger.Info("config store initialized", "driver", "sqlite", "path", runtimeCfg.SQLitePath)
	case "env", "":
		envStore, err := config.LoadStoreFromEnv()
		if err != nil {
			logger.Error("failed to load APP_CONFIG", "error", err)
			os.Exit(1)
		}
		uploader, err := s3.NewFromEnv(context.Background())
		if err != nil {
			logger.Error("failed to initialize S3 uploader", "error", err)
			os.Exit(1)
		}
		cfgStore = envStore
		resolver = storage.StaticResolver{Uploader: uploader}
		logger.Info("config store initialized", "driver", "env")
	default:
		logger.Error("unsupported STORAGE_DRIVER", "driver", runtimeCfg.StorageDriver)
		os.Exit(1)
	}
	if cleanup != nil {
		defer cleanup()
	}

	proc := vips.New(runtimeCfg.VipsConcurrency)
	defer proc.Shutdown()

	pipe := pipeline.NewWithResolver(proc, resolver)

	if runtimeCfg.AdminToken != "" && len(runtimeCfg.AdminToken) < 16 {
		logger.Warn("ADMIN_TOKEN is shorter than 16 characters; use a strong random token in production")
	}

	srv := &http.Server{
		Addr: ":" + runtimeCfg.Port,
		Handler: httpapi.NewRouter(httpapi.Dependencies{
			Processor:         proc,
			ConfigStore:       cfgStore,
			Pipeline:          pipe,
			Logger:            logger,
			MaxConcurrentJobs: runtimeCfg.MaxConcurrentJobs,
			MaxQueueWait:      runtimeCfg.MaxQueueWait,
			AllowedOrigins:    runtimeCfg.AllowedOrigins,
			AdminToken:        runtimeCfg.AdminToken,
			StudioEnabled:     runtimeCfg.StudioEnabled,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server starting", "port", runtimeCfg.Port, "vips_concurrency", runtimeCfg.VipsConcurrency)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("server exited unexpectedly", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
		}
	}
}

func newLogger(level string) *slog.Logger {
	var lvl slog.Level
	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))
}
