package main

import (
	"os"

	"spark-pass-deepin-sync-daemon/internal/config"
	"spark-pass-deepin-sync-daemon/internal/credentials"
	"spark-pass-deepin-sync-daemon/internal/logging"
)

func main() {
	logger := logging.Setup(os.Getenv("SPARK_PASS_SYNC_LOG_LEVEL"))

	cfg, err := config.LoadEnv()
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	store, keyringAvailable := credentials.New(
		cfg.KeyringService,
		cfg.StateDir+"/credentials.json",
	)
	if !keyringAvailable {
		logger.Warn("system keyring unavailable, using protected file fallback")
	}

	logger.Info("spark pass deepin sync daemon starting",
		"issuer", cfg.Issuer,
		"server", cfg.ServerURL,
		"state_dir", cfg.StateDir,
	)

	if _, err := store.Get("access_token"); err != nil {
		logger.Debug("no stored access token")
	}
}
