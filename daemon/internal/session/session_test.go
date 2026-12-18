package session

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"log/slog"

	"spark-pass-deepin-sync-daemon/internal/config"
	"spark-pass-deepin-sync-daemon/internal/credentials"
	"spark-pass-deepin-sync-daemon/internal/dbus"
	"spark-pass-deepin-sync-daemon/internal/modules"
	"spark-pass-deepin-sync-daemon/internal/state"

	godbus "github.com/godbus/dbus/v5"
)

func testManager(t *testing.T) (*Manager, *state.State) {
	t.Helper()
	dir := t.TempDir()
	syncState, err := state.Load(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	store := credentials.NewFile(filepath.Join(dir, "credentials.json"))
	cfg := config.Config{
		Issuer:      "http://localhost:3000",
		ClientID:    "deepin-sync",
		ServerURL:   "http://localhost:4200",
		RedirectURI: "http://127.0.0.1:53683/callback",
		StateDir:    dir,
	}
	manager := New(cfg, store, modules.NewRegistry(nil), syncState, slog.Default())
	return manager, syncState
}

func TestNumericIDIsStableAndPositive(t *testing.T) {
	first := numericID("00000000-0000-4000-8000-000000000001")
	second := numericID("00000000-0000-4000-8000-000000000001")
	if first != second {
		t.Fatal("numeric id is not stable")
	}
	if first <= 0 {
		t.Fatalf("numeric id = %d, want positive", first)
	}
	if first == numericID("another-user") {
		t.Fatal("numeric ids collide")
	}
}

func TestSwitcherDumpAndPersistence(t *testing.T) {
	manager, _ := testManager(t)

	var dump map[string]bool
	if err := json.Unmarshal([]byte(manager.SwitcherDump()), &dump); err != nil {
		t.Fatalf("SwitcherDump JSON: %v", err)
	}
	for _, key := range append([]string{"enabled"}, modules.Order...) {
		if _, ok := dump[key]; !ok {
			t.Fatalf("SwitcherDump missing %s", key)
		}
	}

	if manager.SwitcherGet("enabled") {
		t.Fatal("enabled should default to false")
	}
	if err := manager.SwitcherSet("enabled", true); err != nil {
		t.Fatalf("SwitcherSet enabled: %v", err)
	}
	if !manager.SwitcherGet("enabled") {
		t.Fatal("enabled did not change")
	}

	if err := manager.SwitcherSet("network", false); err != nil {
		t.Fatalf("SwitcherSet network: %v", err)
	}
	if manager.SwitcherGet("network") {
		t.Fatal("network did not change")
	}
	if err := manager.SwitcherSet("unknown", true); err == nil {
		t.Fatal("unknown module should fail")
	}

	persisted, err := state.Load(filepath.Join(manager.cfg.StateDir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !persisted.IsEnabled() || persisted.Module("network") {
		t.Fatalf("state not persisted: %+v", persisted.Snapshot())
	}
}

func TestUserInfoMappingAndSessionValues(t *testing.T) {
	manager, _ := testManager(t)
	manager.setUserInfo(map[string]any{
		"name":    "Momen",
		"email":   "tester@example.com",
		"picture": "https://example.com/avatar.png",
		"sub":     "uuid-1",
	}, "uuid-1")

	info := manager.UserInfo()
	if got := info["Username"].Value(); got != "Momen" {
		t.Fatalf("Username = %v", got)
	}
	if got := info["Region"].Value(); got != "CN" {
		t.Fatalf("Region = %v", got)
	}
	if _, ok := info["UserID"].Value().(string); !ok {
		t.Fatalf("UserID type = %T", info["UserID"].Value())
	}
	if _, ok := info["Email"].Value().(string); !ok {
		t.Fatalf("Email missing")
	}

	if err := manager.SetSession(map[string]godbus.Variant{
		"access_token":  godbus.MakeVariant("access"),
		"refresh_token": godbus.MakeVariant("refresh"),
	}); err != nil {
		t.Fatalf("SetSession: %v", err)
	}
	if !manager.IsOnline() {
		t.Fatal("SetSession did not mark the session online")
	}
}

func TestUserInfoSurvivesRestart(t *testing.T) {
	manager, _ := testManager(t)
	manager.setUserInfo(map[string]any{
		"name":    "Momen",
		"email":   "tester@example.com",
		"picture": "https://example.com/avatar.png",
		"sub":     "uuid-1",
	}, "uuid-1")

	restarted := New(manager.cfg, manager.store, modules.NewRegistry(nil), manager.state, slog.Default())
	restarted.Restore(t.Context())

	info := restarted.UserInfo()
	if len(info) == 0 {
		t.Fatal("user info was not restored")
	}
	for key, value := range info {
		if value.Value() == nil {
			t.Fatalf("restored %s has nil value", key)
		}
	}
	if got := info["Username"].Value(); got != "Momen" {
		t.Fatalf("Username = %v", got)
	}
	if _, ok := info["UserID"].Value().(string); !ok {
		t.Fatalf("UserID type = %T", info["UserID"].Value())
	}
}

func TestSyncNowDoesNothingWhenDisabled(t *testing.T) {
	manager, _ := testManager(t)
	manager.setLoginState(dbus.IntString{State: dbus.StateSuccess, Description: "idle"})

	manager.SyncNow()

	state, _ := manager.Snapshot()
	if state.State != dbus.StateSuccess {
		t.Fatalf("disabled SyncNow changed state to %+v", state)
	}
}

func TestLogoutWithoutSessionIsSafe(t *testing.T) {
	manager, _ := testManager(t)
	manager.Browser = func(string) error { return nil }
	manager.Logout()
	if manager.IsOnline() {
		t.Fatal("logout left session online")
	}
	if len(manager.UserInfo()) != 0 {
		t.Fatal("logout left user info")
	}
}

func TestExpiredAccessTokenWithoutRefreshFails(t *testing.T) {
	manager, _ := testManager(t)
	manager.mu.Lock()
	manager.accessToken = "expired"
	manager.tokenExpiry = time.Now().Add(-time.Hour)
	manager.mu.Unlock()

	if _, err := manager.ensureAccessToken(t.Context()); err == nil {
		t.Fatal("expected not logged in error")
	}
}
