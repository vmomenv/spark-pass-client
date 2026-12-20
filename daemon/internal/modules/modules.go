package modules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	godbus "github.com/godbus/dbus/v5"
)

const SyncConfigInterface = "com.deepin.sync.Config"

var ErrUnavailable = errors.New("module endpoint unavailable")

var Order = []string{
	"network",
	"audio",
	"peripherals",
	"updater",
	"dock",
	"launcher",
	"background",
	"screensaver",
	"appearance",
	"power",
	"screen_edge",
}

var fallback = map[string]Endpoint{
	"network":     {"network", "com.deepin.daemon.Network", "/com/deepin/daemon/Network"},
	"audio":       {"audio", "com.deepin.daemon.Audio", "/com/deepin/daemon/Audio"},
	"peripherals": {"peripherals", "com.deepin.daemon.InputDevices", "/com/deepin/daemon/InputDevices"},
	"updater":     {"updater", "com.deepin.LastoreSessionHelper", "/com/deepin/LastoreSessionHelper"},
	"dock":        {"dock", "com.deepin.dde.daemon.Dock", "/com/deepin/dde/daemon/Dock"},
	"launcher":    {"launcher", "com.deepin.dde.daemon.Launcher", "/com/deepin/dde/daemon/Launcher"},
	"background":  {"background", "com.deepin.daemon.Appearance", "/com/deepin/daemon/Appearance/Background"},
	"screensaver": {"screensaver", "com.deepin.daemon.ScreenSaver", "/com/deepin/daemon/ScreenSaver"},
	"appearance":  {"appearance", "com.deepin.daemon.Appearance", "/com/deepin/daemon/Appearance"},
	"power":       {"power", "com.deepin.daemon.Power", "/com/deepin/daemon/Power"},
	"screen_edge": {"screen_edge", "com.deepin.daemon.Zone", "/com/deepin/daemon/Zone"},
}

type Endpoint struct {
	Name    string
	Service string
	Path    string
}

type Registry struct {
	conn      *godbus.Conn
	mu        sync.RWMutex
	endpoints map[string]Endpoint
}

func NewRegistry(conn *godbus.Conn) *Registry {
	endpoints := make(map[string]Endpoint, len(fallback))
	for name, endpoint := range fallback {
		endpoints[name] = endpoint
	}
	return &Registry{conn: conn, endpoints: endpoints}
}

// Register is called by each DDE daemon after it sees com.deepin.sync.Daemon.
// The sender is a unique bus name owned by that daemon's connection.
func (r *Registry) Register(name, service, path string) {
	if _, ok := fallback[name]; !ok {
		return
	}
	if service == "" || path == "" {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.endpoints[name] = Endpoint{Name: name, Service: service, Path: path}
}

func IsKnown(name string) bool {
	_, ok := fallback[name]
	return ok
}

func (r *Registry) Endpoint(name string) (Endpoint, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	endpoint, ok := r.endpoints[name]
	return endpoint, ok
}

func (r *Registry) Read(ctx context.Context, name string) (json.RawMessage, error) {
	if r.preferWayland(ctx, name) {
		data, err := r.readWayland(ctx, name)
		if err != nil {
			return nil, err
		}
		return canonicalizeJSON(data)
	}

	data, err := r.readEndpointRaw(ctx, name)
	if err != nil {
		return nil, err
	}

	if name == "network" {
		return filterNetworkPayload(data)
	}
	return canonicalizeJSON(data)
}

func (r *Registry) Write(ctx context.Context, name string, data json.RawMessage) error {
	if !json.Valid(data) {
		return fmt.Errorf("write %s: invalid JSON", name)
	}

	if r.preferWayland(ctx, name) {
		return r.writeWayland(ctx, name, data)
	}

	if name == "network" {
		local, err := r.readEndpointRaw(ctx, name)
		if err != nil {
			return err
		}
		merged, err := mergeNetworkPayload(local, data)
		if err != nil {
			return fmt.Errorf("merge network: %w", err)
		}
		return r.writeEndpointRaw(ctx, name, merged)
	}

	return r.writeEndpointRaw(ctx, name, data)
}

func isUnavailable(err error) bool {
	var dbusErr godbus.Error
	if !errors.As(err, &dbusErr) {
		return false
	}
	switch dbusErr.Name {
	case "org.freedesktop.DBus.Error.ServiceUnknown",
		"org.freedesktop.DBus.Error.NameHasNoOwner",
		"org.freedesktop.DBus.Error.UnknownObject",
		"org.freedesktop.DBus.Error.UnknownMethod",
		"org.freedesktop.DBus.Error.UnknownInterface":
		return true
	}
	return strings.Contains(dbusErr.Name, "ServiceUnknown")
}

// CanonicalizeJSON normalizes a JSON object so hashes are stable across
// serde implementations.
func CanonicalizeJSON(data json.RawMessage) (json.RawMessage, error) {
	return canonicalizeJSON(data)
}
