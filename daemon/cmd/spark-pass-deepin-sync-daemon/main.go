package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	godbus "github.com/godbus/dbus/v5"

	"spark-pass-deepin-sync-daemon/internal/config"
	"spark-pass-deepin-sync-daemon/internal/credentials"
	dbusservice "spark-pass-deepin-sync-daemon/internal/dbus"
	"spark-pass-deepin-sync-daemon/internal/logging"
	"spark-pass-deepin-sync-daemon/internal/modules"
	"spark-pass-deepin-sync-daemon/internal/session"
	"spark-pass-deepin-sync-daemon/internal/state"
)

func main() {
	logger := logging.Setup(os.Getenv("SPARK_PASS_SYNC_LOG_LEVEL"))

	cfg, err := config.LoadEnv()
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	conn, err := godbus.SessionBus()
	if err != nil {
		logger.Error("connect session bus", "error", err)
		os.Exit(1)
	}
	defer conn.Close()

	store, keyringAvailable := credentials.New(cfg.KeyringService, filepath.Join(cfg.StateDir, "credentials.json"))
	if !keyringAvailable {
		logger.Warn("system keyring unavailable, using protected file fallback")
	}

	syncState, err := state.Load(filepath.Join(cfg.StateDir, "state.json"))
	if err != nil {
		logger.Error("load sync state", "error", err)
		os.Exit(1)
	}

	registry := modules.NewRegistry(conn)
	manager := session.New(cfg, store, registry, syncState, logger)

	service := dbusservice.NewService(conn, manager, dbusservice.Info{
		HardwareID:  machineID(),
		MachineName: hostname(),
	})
	manager.Attach(service)
	if err := service.Own(); err != nil {
		logger.Error("own dbus names", "error", err)
		os.Exit(1)
	}
	defer service.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manager.Restore(ctx)
	defer manager.Close()

	logger.Info("spark pass deepin sync daemon ready",
		"issuer", cfg.Issuer,
		"server", cfg.ServerURL,
	)

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	<-signals
	logger.Info("spark pass deepin sync daemon stopping")
}

func machineID() string {
	data, err := os.ReadFile("/etc/machine-id")
	if err == nil {
		if value := strings.TrimSpace(string(data)); value != "" {
			return value
		}
	}
	return hostname()
}

func hostname() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return "GXDE"
	}
	return name
}
