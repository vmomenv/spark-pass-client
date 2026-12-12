package dbus

import (
	"encoding/json"
	"testing"
	"time"

	godbus "github.com/godbus/dbus/v5"
)

type fakeSession struct {
	online   bool
	switches map[string]bool
	state    IntString
	last     uint64
	user     map[string]godbus.Variant
}

func newFakeSession() *fakeSession {
	return &fakeSession{
		online: true,
		switches: map[string]bool{
			"enabled":     true,
			"network":     true,
			"audio":       true,
			"updater":     true,
			"dock":        true,
			"launcher":    true,
			"background":  true,
			"screensaver": true,
			"appearance":  true,
			"power":       true,
			"screen_edge": true,
			"peripherals": true,
		},
		state: IntString{State: StateSyncing, Description: "syncing"},
		last:  1700000000,
		user: map[string]godbus.Variant{
			"Username": godbus.MakeVariant("tester"),
			"UserID":   godbus.MakeVariant(int64(42)),
			"Region":   godbus.MakeVariant("CN"),
			"Sub":      godbus.MakeVariant("uuid"),
		},
	}
}

func (f *fakeSession) Login()                              {}
func (f *fakeSession) Logout()                             {}
func (f *fakeSession) SyncNow()                            {}
func (f *fakeSession) IsOnline() bool                      { return f.online }
func (f *fakeSession) UserInfo() map[string]godbus.Variant { return f.user }
func (f *fakeSession) SwitcherDump() string {
	data, _ := json.Marshal(f.switches)
	return string(data)
}
func (f *fakeSession) SwitcherGet(name string) bool { return f.switches[name] }
func (f *fakeSession) SwitcherSet(name string, enabled bool) error {
	f.switches[name] = enabled
	return nil
}
func (f *fakeSession) SetSession(map[string]godbus.Variant) error { return nil }
func (f *fakeSession) Register(string, string, string)            {}
func (f *fakeSession) Snapshot() (IntString, uint64)              { return f.state, f.last }

func TestServiceContract(t *testing.T) {
	conn, err := godbus.SessionBus()
	if err != nil {
		t.Fatalf("session bus: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	session := newFakeSession()
	service := NewService(conn, session, Info{HardwareID: "hw-1", MachineName: "machine-1"})
	if err := service.Own(); err != nil {
		t.Fatalf("Own() error = %v", err)
	}
	t.Cleanup(service.Close)

	client, err := godbus.SessionBus()
	if err != nil {
		t.Fatalf("client bus: %v", err)
	}
	t.Cleanup(func() { client.Close() })

	for _, name := range []string{SyncBusName, DeepinIDBusName} {
		var owned bool
		if err := client.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, name).Store(&owned); err != nil {
			t.Fatalf("NameHasOwner(%s): %v", name, err)
		}
		if !owned {
			t.Fatalf("%s not owned", name)
		}
	}

	syncObj := client.Object(SyncBusName, SyncPath)

	var dump string
	if err := syncObj.Call(SyncInterface+".SwitcherDump", 0).Store(&dump); err != nil {
		t.Fatalf("SwitcherDump: %v", err)
	}
	var switches map[string]bool
	if err := json.Unmarshal([]byte(dump), &switches); err != nil {
		t.Fatalf("SwitcherDump JSON: %v", err)
	}
	for _, key := range []string{"enabled", "network", "audio", "updater", "dock", "launcher", "background", "screensaver", "appearance", "power", "screen_edge", "peripherals"} {
		if _, ok := switches[key]; !ok {
			t.Fatalf("SwitcherDump missing %q", key)
		}
	}

	var enabled bool
	if err := syncObj.Call(SyncInterface+".SwitcherGet", 0, "appearance").Store(&enabled); err != nil || !enabled {
		t.Fatalf("SwitcherGet = %v, %v", enabled, err)
	}
	if err := syncObj.Call(SyncInterface+".SwitcherSet", 0, "appearance", false).Err; err != nil {
		t.Fatalf("SwitcherSet: %v", err)
	}
	if session.switches["appearance"] {
		t.Fatal("SwitcherSet did not reach the session")
	}

	var stateVariant godbus.Variant
	if err := syncObj.Call(PropertiesInterface+".Get", 0, SyncInterface, "State").Store(&stateVariant); err != nil {
		t.Fatalf("Get State: %v", err)
	}
	if stateVariant.Signature().String() != "(is)" {
		t.Fatalf("State signature = %s, want (is)", stateVariant.Signature())
	}

	var last uint64
	if err := syncObj.Call(PropertiesInterface+".Get", 0, SyncInterface, "LastSyncTime").Store(&last); err != nil {
		t.Fatalf("Get LastSyncTime: %v", err)
	}
	if last != 1700000000 {
		t.Fatalf("LastSyncTime = %d", last)
	}

	var userInfo map[string]godbus.Variant
	if err := syncObj.Call(PropertiesInterface+".Get", 0, SyncInterface, "UserInfo").Store(&userInfo); err != nil {
		t.Fatalf("Get UserInfo: %v", err)
	}
	if got := userInfo["Region"].Value(); got != "CN" {
		t.Fatalf("Region = %v", got)
	}

	deepinObj := client.Object(SyncBusName, DeepinIDPath)
	var isLogin bool
	if err := deepinObj.Call(PropertiesInterface+".Get", 0, DeepinIDInterface, "IsLogin").Store(&isLogin); err != nil || !isLogin {
		t.Fatalf("IsLogin = %v, %v", isLogin, err)
	}
	var hardwareID string
	if err := deepinObj.Call(PropertiesInterface+".Get", 0, DeepinIDInterface, "HardwareID").Store(&hardwareID); err != nil || hardwareID != "hw-1" {
		t.Fatalf("HardwareID = %q, %v", hardwareID, err)
	}

	var payload []byte
	if err := deepinObj.Call(DeepinIDInterface+".Get", 0).Store(&payload); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if string(payload) != "{}" {
		t.Fatalf("Get payload = %q", payload)
	}

	started := time.Now()
	if err := deepinObj.Call(DeepinIDInterface+".Login", 0).Err; err != nil {
		t.Fatalf("Login: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 100*time.Millisecond {
		t.Fatalf("Login blocked for %s", elapsed)
	}
	if err := deepinObj.Call(SyncInterface+".Login", 0).Err; err != nil {
		t.Fatalf("compat Login: %v", err)
	}

	var introspected string
	if err := syncObj.Call("org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&introspected); err != nil {
		t.Fatalf("Introspect: %v", err)
	}
	if !contains(introspected, SyncInterface) {
		t.Fatalf("introspection missing interface")
	}
}

func contains(value, needle string) bool {
	return len(value) >= len(needle) && (value == needle || len(needle) == 0 ||
		indexOf(value, needle) >= 0)
}

func indexOf(value, needle string) int {
	for i := 0; i+len(needle) <= len(value); i++ {
		if value[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
