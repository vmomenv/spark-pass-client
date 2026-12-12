package config

import (
	"os"
	"path/filepath"
	"testing"
)

func clearSyncEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"SPARK_PASS_SYNC_ISSUER",
		"SPARK_PASS_SYNC_CLIENT_ID",
		"SPARK_PASS_SYNC_SERVER",
		"SPARK_PASS_SYNC_REDIRECT_URI",
		"SPARK_PASS_SYNC_STATE_DIR",
		"SPARK_PASS_SYNC_KEYRING_SERVICE",
		"XDG_STATE_HOME",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearSyncEnv(t)
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)

	config, err := LoadEnv()
	if err != nil {
		t.Fatalf("LoadEnv() error = %v", err)
	}

	if config.Issuer != DefaultIssuer {
		t.Fatalf("issuer = %q, want %q", config.Issuer, DefaultIssuer)
	}
	if config.ClientID != DefaultClientID {
		t.Fatalf("client id = %q, want %q", config.ClientID, DefaultClientID)
	}
	if config.ServerURL != DefaultServerURL {
		t.Fatalf("server = %q, want %q", config.ServerURL, DefaultServerURL)
	}
	if config.RedirectURI != DefaultRedirectURI {
		t.Fatalf("redirect = %q, want %q", config.RedirectURI, DefaultRedirectURI)
	}
	wantState := filepath.Join(stateHome, "spark-pass-sync")
	if config.StateDir != wantState {
		t.Fatalf("state dir = %q, want %q", config.StateDir, wantState)
	}

	info, err := os.Stat(config.StateDir)
	if err != nil {
		t.Fatalf("state dir stat: %v", err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("state dir mode = %o, want 700", info.Mode().Perm())
	}
}

func TestLoadAllowsLoopbackHTTP(t *testing.T) {
	clearSyncEnv(t)
	t.Setenv("SPARK_PASS_SYNC_ISSUER", "http://localhost:3000")
	t.Setenv("SPARK_PASS_SYNC_SERVER", "http://127.0.0.1:4200")
	t.Setenv("SPARK_PASS_SYNC_STATE_DIR", t.TempDir())

	if _, err := LoadEnv(); err != nil {
		t.Fatalf("LoadEnv() error = %v", err)
	}
}

func TestLoadRejectsInsecureIssuer(t *testing.T) {
	clearSyncEnv(t)
	t.Setenv("SPARK_PASS_SYNC_ISSUER", "http://passport.example.com")
	t.Setenv("SPARK_PASS_SYNC_STATE_DIR", t.TempDir())

	if _, err := LoadEnv(); err == nil {
		t.Fatal("LoadEnv() expected error for http issuer")
	}
}

func TestLoadRejectsNonLoopbackRedirect(t *testing.T) {
	clearSyncEnv(t)
	t.Setenv("SPARK_PASS_SYNC_REDIRECT_URI", "https://example.com/callback")
	t.Setenv("SPARK_PASS_SYNC_STATE_DIR", t.TempDir())

	if _, err := LoadEnv(); err == nil {
		t.Fatal("LoadEnv() expected error for non-loopback redirect")
	}
}
