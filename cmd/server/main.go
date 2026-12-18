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

	"github.com/gin-gonic/gin"

	"lite-preview/internal/api"
	"lite-preview/internal/archive"
	"lite-preview/internal/cache"
	"lite-preview/internal/config"
	"lite-preview/internal/detector"
	"lite-preview/internal/gotenberg"
	"lite-preview/internal/service"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}

	cfg := config.Load()

	store, err := cache.NewStore(cfg.CacheDir, cfg.CacheTTL, cfg.CacheMaxBytes())
	if err != nil {
		slog.Error("failed to initialize local cache store", "dir", cfg.CacheDir, "err", err)
		os.Exit(1)
	}

	evictCtx, cancelEvict := context.WithCancel(context.Background())
	defer cancelEvict()
	store.StartEvictor(evictCtx, cfg.CacheCleanupInterval)

	det := detector.New(cfg.EnableDWGPlugin)
	gotClient := gotenberg.NewClient(cfg.GotenbergURL, cfg.GotenbergTimeout)
	vfs := archive.NewVFS(archive.Limits{
		MaxEntries:    cfg.MaxArchiveEntries,
		MaxEntryBytes: cfg.MaxArchiveEntryBytes(),
		MaxTotalBytes: cfg.MaxArchiveTotalBytes(),
	})

	svc := service.NewPreviewService(cfg, store, det, gotClient, vfs)
	router := api.NewRouter(cfg, svc)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		slog.Info("LitePreview server starting",
			"port", cfg.Port,
			"cacheDir", cfg.CacheDir,
			"gotenberg", cfg.GotenbergURL,
			"urlFetch", cfg.EnableURLFetch,
			"urlAllowPrivate", cfg.URLAllowPrivate,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server listen error", "err", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, syscall.SIGINT)
	sig := <-quit
	slog.Info("received shutdown signal", "signal", sig.String())

	cancelEvict()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelShutdown()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown failed", "err", err)
		os.Exit(1)
	}
	slog.Info("LitePreview server stopped cleanly")
}
