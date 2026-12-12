package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	DefaultIssuer      = "https://passport.spark-app.store"
	DefaultClientID    = "deepin-sync"
	DefaultServerURL   = "https://sync.spark-app.store"
	DefaultRedirectURI = "http://127.0.0.1:53683/callback"
	DefaultKeyring     = "spark-pass-deepin-sync"
)

type Config struct {
	Issuer         string
	ClientID       string
	ServerURL      string
	RedirectURI    string
	StateDir       string
	KeyringService string
}

func LoadEnv() (Config, error) {
	stateDir, err := defaultStateDir()
	if err != nil {
		return Config{}, err
	}

	config := Config{
		Issuer:         envOr("SPARK_PASS_SYNC_ISSUER", DefaultIssuer),
		ClientID:       envOr("SPARK_PASS_SYNC_CLIENT_ID", DefaultClientID),
		ServerURL:      envOr("SPARK_PASS_SYNC_SERVER", DefaultServerURL),
		RedirectURI:    envOr("SPARK_PASS_SYNC_REDIRECT_URI", DefaultRedirectURI),
		StateDir:       envOr("SPARK_PASS_SYNC_STATE_DIR", stateDir),
		KeyringService: envOr("SPARK_PASS_SYNC_KEYRING_SERVICE", DefaultKeyring),
	}

	if err := config.validate(); err != nil {
		return Config{}, err
	}

	if err := os.MkdirAll(config.StateDir, 0o700); err != nil {
		return Config{}, fmt.Errorf("create state directory: %w", err)
	}

	return config, nil
}

func (c Config) validate() error {
	if c.ClientID == "" {
		return fmt.Errorf("client id is required")
	}

	issuer, err := url.Parse(c.Issuer)
	if err != nil || issuer.Host == "" {
		return fmt.Errorf("invalid issuer url")
	}
	if issuer.Scheme != "https" && !isLoopback(issuer.Hostname()) {
		return fmt.Errorf("issuer must use https unless it is a loopback address")
	}

	server, err := url.Parse(c.ServerURL)
	if err != nil || server.Host == "" {
		return fmt.Errorf("invalid sync server url")
	}
	if server.Scheme != "https" && !isLoopback(server.Hostname()) {
		return fmt.Errorf("sync server must use https unless it is a loopback address")
	}

	redirect, err := url.Parse(c.RedirectURI)
	if err != nil || redirect.Host == "" {
		return fmt.Errorf("invalid redirect uri")
	}
	if redirect.Scheme != "http" || !isLoopback(redirect.Hostname()) {
		return fmt.Errorf("redirect uri must be http on a loopback address")
	}

	if c.StateDir == "" {
		return fmt.Errorf("state directory is required")
	}

	return nil
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func defaultStateDir() (string, error) {
	if base := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); base != "" {
		return filepath.Join(base, "spark-pass-sync"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".local", "state", "spark-pass-sync"), nil
}

func isLoopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}
