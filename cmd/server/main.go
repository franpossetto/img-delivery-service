package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/franpossetto/img-delivery-service/internal/config"
	"github.com/franpossetto/img-delivery-service/internal/domain"
	"github.com/franpossetto/img-delivery-service/internal/httpapi"
	"github.com/franpossetto/img-delivery-service/internal/pipeline"
	"github.com/franpossetto/img-delivery-service/internal/processor/vips"
	"github.com/franpossetto/img-delivery-service/internal/storage/s3"
)

func main() {
	if err := config.LoadDotEnv(".env"); err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("failed to load .env file", "error", err)
		os.Exit(1)
	}

	cfg, err := config.Load()
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	logger := newLogger(cfg.Runtime.LogLevel)

	logSecurityWarnings(logger, cfg)

	var uploader domain.StorageUploader
	if cfg.Output.Mode == domain.OutputModeStorage {
		s3Uploader, err := s3.NewFromConfig(context.Background(), s3.Config{
			Endpoint:        cfg.Output.Storage.Endpoint,
			Region:          cfg.Output.Storage.Region,
			AccessKeyID:     cfg.Output.Storage.AccessKeyID,
			SecretAccessKey: cfg.Output.Storage.SecretAccessKey,
		})
		if err != nil {
			logger.Error("failed to initialize S3 storage uploader", "error", err)
			os.Exit(1)
		}
		uploader = s3Uploader
	}

	proc := vips.New(cfg.Runtime.VipsConcurrency)
	defer proc.Shutdown()

	pipe := pipeline.New(proc, uploader)

	srv := &http.Server{
		Addr: ":" + cfg.Runtime.Port,
		Handler: httpapi.NewRouter(httpapi.Dependencies{
			Config:    cfg,
			Processor: proc,
			Pipeline:  pipe,
			Logger:    logger,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server starting",
			"port", cfg.Runtime.Port,
			"auth_mode", cfg.Auth.Mode,
			"output_mode", cfg.Output.Mode,
			"presets", len(cfg.Presets),
			"allow_dynamic_variants", cfg.AllowDynamicVariants,
			"vips_concurrency", cfg.Runtime.VipsConcurrency,
			"max_concurrent_jobs", cfg.Runtime.MaxConcurrentJobs,
		)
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

func logSecurityWarnings(logger *slog.Logger, cfg config.Config) {
	if cfg.Auth.Mode == domain.AuthModeNone {
		logger.Warn("AUTH_MODE is none; do not expose this endpoint directly to the public internet")
		return
	}
	if cfg.Auth.Mode == domain.AuthModeFrontend {
		if slices.Contains(cfg.Auth.Frontend.AllowedOrigins, "*") {
			logger.Warn("AUTH_ALLOWED_ORIGINS contains wildcard '*'; restrict to explicit origins in production")
		}
		if !cfg.Auth.Frontend.RequireSignedToken {
			logger.Warn("AUTH_REQUIRE_SIGNED_TOKEN is false; CORS alone does not block non-browser scripts")
		} else if len(cfg.Auth.Frontend.SigningSecret) < 32 {
			logger.Warn("AUTH_SIGNING_SECRET is shorter than 32 characters; use a strong random secret in production")
		}
		return
	}
	if cfg.Auth.Mode == domain.AuthModeBackend {
		for _, k := range cfg.Auth.Backend.APIKeys {
			if len(k) < 32 {
				logger.Warn("AUTH_API_KEY entry is shorter than 32 characters; use a strong random key in production")
				break
			}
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
