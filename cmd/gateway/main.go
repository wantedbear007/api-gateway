package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/yourorg/api-gateway/internal/app"
	"github.com/yourorg/api-gateway/internal/config"
	"github.com/yourorg/api-gateway/internal/logger"
	"go.uber.org/zap"
)

func main() {
	cfgPath := flag.String("config", "configs/config.yaml", "path to config file")
	flag.Parse()

	// ---- Config ----
	loader, err := config.NewLoader(*cfgPath)
	if err != nil {
		// Use a temporary logger before the real one is initialised.
		log, _ := zap.NewProduction()
		log.Fatal("failed to load config", zap.Error(err))
	}
	cfg := loader.Get()

	// ---- Wire ----
	srv, checker, gwStatus, err := app.Wire(cfg)
	if err != nil {
		logger.L().Fatal("failed to wire application", zap.Error(err))
	}

	// Hot-reload: re-wire on config change (logger level, IP lists, etc.)
	loader.OnChange(func(newCfg *config.Config) {
		logger.L().Info("config hot-reloaded")
		_ = logger.Init(logger.Config{
			Level:    newCfg.Logging.Level,
			Format:   newCfg.Logging.Format,
			Output:   newCfg.Logging.Output,
			FilePath: newCfg.Logging.FilePath,
		})
	})

	// ---- Health checker ----
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	checker.Start(ctx)

	// Mark gateway ready after initial health probes settle.
	go func() {
		time.Sleep(2 * time.Second)
		gwStatus.SetReady(true)
		logger.L().Info("gateway is ready")
	}()

	// ---- Start server in background ----
	errCh := make(chan error, 1)
	go func() {
		logger.L().Info("starting gateway",
			zap.String("host", cfg.Server.Host),
			zap.Int("port", cfg.Server.Port),
		)
		errCh <- srv.Start()
	}()

	// ---- Graceful shutdown ----
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		if err != nil {
			logger.L().Fatal("server error", zap.Error(err))
		}
	case sig := <-quit:
		logger.L().Info("received shutdown signal", zap.String("signal", sig.String()))
	}

	gwStatus.SetReady(false)
	cancel() // stop health checker

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.L().Error("shutdown error", zap.Error(err))
	}
	checker.Stop()
	logger.L().Info("gateway stopped")
}
