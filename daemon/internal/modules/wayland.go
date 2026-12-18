package modules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	godbus "github.com/godbus/dbus/v5"
)

const (
	wlcomInputService   = "com.kylin.Wlcom"
	wlcomInputPath      = "/com/kylin/Wlcom/Input"
	wlcomInputInterface = "com.kylin.Wlcom.Input"

	gxdeDockService   = "top.gxde.daemon.dock"
	gxdeDockPath      = "/top/gxde/daemon/dock"
	gxdeDockInterface = "top.gxde.daemon.dock"

	screensaverService   = "com.deepin.ScreenSaver"
	screensaverPath      = "/com/deepin/ScreenSaver"
	screensaverInterface = "com.deepin.ScreenSaver"
)

func (r *Registry) serviceOwned(ctx context.Context, name string) bool {
	if r.conn == nil || name == "" {
		return false
	}
	probeCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var owned bool
	call := r.conn.BusObject().CallWithContext(probeCtx, "org.freedesktop.DBus.NameHasOwner", 0, name)
	if call.Err != nil {
		return false
	}
	if err := call.Store(&owned); err != nil {
		return false
	}
	return owned
}

// preferWayland decides whether to use the GXDE Wayland/GLib backend instead
// of the legacy X11 com.deepin.sync.Config endpoint.
func (r *Registry) preferWayland(ctx context.Context, name string) bool {
	if endpoint, ok := r.Endpoint(name); ok && r.serviceOwned(ctx, endpoint.Service) {
		return false
	}

	switch name {
	case "peripherals":
		return r.serviceOwned(ctx, wlcomInputService)
	case "dock":
		return r.serviceOwned(ctx, gxdeDockService)
	case "screensaver":
		return r.serviceOwned(ctx, screensaverService)
	case "screen_edge":
		_, err := exec.LookPath("gxde-requ-setter")
		return err == nil
	default:
		return false
	}
}

func (r *Registry) readWayland(ctx context.Context, name string) (json.RawMessage, error) {
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	switch name {
	case "peripherals":
		return r.readWaylandPeripherals(callCtx)
	case "dock":
		return r.readWaylandDock(callCtx)
	case "screensaver":
		return r.readWaylandScreensaver(callCtx)
	case "screen_edge":
		return readWaylandScreenEdge()
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnavailable, name)
	}
}

func (r *Registry) writeWayland(ctx context.Context, name string, data json.RawMessage) error {
	callCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	switch name {
	case "peripherals":
		return r.writeWaylandPeripherals(callCtx, data)
	case "dock":
		return r.writeWaylandDock(callCtx, data)
	case "screensaver":
		return r.writeWaylandScreensaver(callCtx, data)
	case "screen_edge":
		return writeWaylandScreenEdge(callCtx, data)
	default:
		return fmt.Errorf("%w: %s", ErrUnavailable, name)
	}
}

func (r *Registry) getProperty(ctx context.Context, service, path, iface, property string, out any) error {
	var variant godbus.Variant
	err := r.conn.Object(service, godbus.ObjectPath(path)).
		CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, iface, property).
		Store(&variant)
	if err != nil {
		return err
	}
	return variant.Store(out)
}

func (r *Registry) setProperty(ctx context.Context, service, path, iface, property string, value any) error {
	return r.conn.Object(service, godbus.ObjectPath(path)).
		CallWithContext(ctx, "org.freedesktop.DBus.Properties.Set", 0, iface, property, godbus.MakeVariant(value)).
		Err
}

// --- peripherals (Wayland / gxde-wlcom) ---

type wlcomInput struct {
	Name string
	Prop uint32
}

func classifyInput(input wlcomInput) string {
	deviceType := uint32(1)
	if index := strings.IndexByte(input.Name, ':'); index > 0 {
		if parsed, err := strconv.ParseUint(input.Name[:index], 10, 32); err == nil {
			deviceType = uint32(parsed)
		}
	}
	if deviceType != 1 {
		return ""
	}
	if input.Prop&0x7 > 0 {
		return "touchpad"
	}
	return "mouse"
}

func (r *Registry) readWaylandPeripherals(ctx context.Context) (json.RawMessage, error) {
	obj := r.conn.Object(wlcomInputService, godbus.ObjectPath(wlcomInputPath))
	var inputs []wlcomInput
	if err := obj.CallWithContext(ctx, wlcomInputInterface+".ListAllInputs", 0).Store(&inputs); err != nil {
		return nil, fmt.Errorf("list wlcom inputs: %w", err)
	}

	mice := make([]string, 0)
	touchpads := make([]string, 0)
	for _, input := range inputs {
		switch classifyInput(input) {
		case "mouse":
			mice = append(mice, input.Name)
		case "touchpad":
			touchpads = append(touchpads, input.Name)
		}
	}

	readScroll := func(names []string) (bool, error) {
		var firstErr error
		for _, name := range names {
			var current, defaultValue bool
			err := obj.CallWithContext(ctx, wlcomInputInterface+".GetNaturalScroll", 0, name).
				Store(&current, &defaultValue)
			if err == nil {
				return current, nil
			}
			if firstErr == nil {
				firstErr = err
			}
		}
		return false, firstErr
	}

	mouseScroll, err := readScroll(mice)
	if err != nil && len(mice) > 0 {
		return nil, fmt.Errorf("read mouse natural scroll: %w", err)
	}
	touchpadScroll, err := readScroll(touchpads)
	if err != nil && len(touchpads) > 0 {
		return nil, fmt.Errorf("read touchpad natural scroll: %w", err)
	}

	return json.Marshal(map[string]any{
		"version":  "1.0",
		"mouse":    map[string]any{"natural_scroll": mouseScroll},
		"touchpad": map[string]any{"natural_scroll": touchpadScroll},
	})
}

func (r *Registry) writeWaylandPeripherals(ctx context.Context, data json.RawMessage) error {
	object, err := decodeJSONObject(data)
	if err != nil {
		return err
	}
	obj := r.conn.Object(wlcomInputService, godbus.ObjectPath(wlcomInputPath))
	var inputs []wlcomInput
	if err := obj.CallWithContext(ctx, wlcomInputInterface+".ListAllInputs", 0).Store(&inputs); err != nil {
		return fmt.Errorf("list wlcom inputs: %w", err)
	}

	mice := make([]string, 0)
	touchpads := make([]string, 0)
	for _, input := range inputs {
		switch classifyInput(input) {
		case "mouse":
			mice = append(mice, input.Name)
		case "touchpad":
			touchpads = append(touchpads, input.Name)
		}
	}

	apply := func(names []string, value any) error {
		enabled, ok := value.(bool)
		if !ok {
			return nil
		}
		var lastErr error
		for _, name := range names {
			if err := obj.CallWithContext(ctx, wlcomInputInterface+".EnableNaturalScroll", 0, name, enabled).Err; err != nil {
				lastErr = err
			}
		}
		if len(names) > 0 && lastErr != nil {
			return lastErr
		}
		return nil
	}

	if mouse, ok := object["mouse"].(map[string]any); ok {
		if err := apply(mice, mouse["natural_scroll"]); err != nil {
			return fmt.Errorf("write mouse natural scroll: %w", err)
		}
	}
	if touchpad, ok := object["touchpad"].(map[string]any); ok {
		if err := apply(touchpads, touchpad["natural_scroll"]); err != nil {
			return fmt.Errorf("write touchpad natural scroll: %w", err)
		}
	}
	return nil
}

// --- dock (GXDE Wayland dock daemon) ---

func displayModeToString(value int32) string {
	switch value {
	case 1:
		return "efficient"
	case 2:
		return "classic"
	case 3:
		return "v23"
	default:
		return "fashion"
	}
}

func displayModeFromString(value string) (int32, bool) {
	switch value {
	case "fashion":
		return 0, true
	case "efficient":
		return 1, true
	case "classic":
		return 2, true
	case "v23":
		return 3, true
	default:
		return 0, false
	}
}

func hideModeToString(value int32) string {
	switch value {
	case 1:
		return "keep-hidden"
	case 2:
		return "auto-hide"
	case 3:
		return "smart-hide"
	default:
		return "keep-showing"
	}
}

func hideModeFromString(value string) (int32, bool) {
	switch value {
	case "keep-showing":
		return 0, true
	case "keep-hidden":
		return 1, true
	case "auto-hide":
		return 2, true
	case "smart-hide":
		return 3, true
	default:
		return 0, false
	}
}

func positionToString(value int32) string {
	switch value {
	case 0:
		return "top"
	case 1:
		return "right"
	case 3:
		return "left"
	default:
		return "bottom"
	}
}

func positionFromString(value string) (int32, bool) {
	switch value {
	case "top":
		return 0, true
	case "right":
		return 1, true
	case "bottom":
		return 2, true
	case "left":
		return 3, true
	default:
		return 0, false
	}
}

func (r *Registry) readWaylandDock(ctx context.Context) (json.RawMessage, error) {
	var hideMode, displayMode, position int32
	var iconSize uint32
	var dockedApps []string

	if err := r.getProperty(ctx, gxdeDockService, gxdeDockPath, gxdeDockInterface, "HideMode", &hideMode); err != nil {
		return nil, fmt.Errorf("read dock HideMode: %w", err)
	}
	if err := r.getProperty(ctx, gxdeDockService, gxdeDockPath, gxdeDockInterface, "DisplayMode", &displayMode); err != nil {
		return nil, fmt.Errorf("read dock DisplayMode: %w", err)
	}
	if err := r.getProperty(ctx, gxdeDockService, gxdeDockPath, gxdeDockInterface, "Position", &position); err != nil {
		return nil, fmt.Errorf("read dock Position: %w", err)
	}
	if err := r.getProperty(ctx, gxdeDockService, gxdeDockPath, gxdeDockInterface, "IconSize", &iconSize); err != nil {
		return nil, fmt.Errorf("read dock IconSize: %w", err)
	}
	if err := r.getProperty(ctx, gxdeDockService, gxdeDockPath, gxdeDockInterface, "DockedApps", &dockedApps); err != nil {
		return nil, fmt.Errorf("read dock DockedApps: %w", err)
	}

	var pluginSettings string
	if err := r.conn.Object(gxdeDockService, godbus.ObjectPath(gxdeDockPath)).
		CallWithContext(ctx, gxdeDockInterface+".GetPluginSettings", 0).
		Store(&pluginSettings); err != nil {
		return nil, fmt.Errorf("read dock plugin settings: %w", err)
	}
	plugins := json.RawMessage(`{}`)
	if strings.TrimSpace(pluginSettings) != "" && json.Valid([]byte(pluginSettings)) {
		plugins = json.RawMessage(pluginSettings)
	}

	return json.Marshal(map[string]any{
		"version":      "1.0",
		"icon_size":    iconSize,
		"display_mode": displayModeToString(displayMode),
		"hide_mode":    hideModeToString(hideMode),
		"position":     positionToString(position),
		"docked_apps":  dockedApps,
		"plugins":      plugins,
	})
}

func (r *Registry) writeWaylandDock(ctx context.Context, data json.RawMessage) error {
	object, err := decodeJSONObject(data)
	if err != nil {
		return err
	}

	if value, ok := object["hide_mode"].(string); ok {
		if mapped, valid := hideModeFromString(value); valid {
			if err := r.setProperty(ctx, gxdeDockService, gxdeDockPath, gxdeDockInterface, "HideMode", mapped); err != nil {
				return fmt.Errorf("write dock HideMode: %w", err)
			}
		}
	}
	if value, ok := object["display_mode"].(string); ok {
		if mapped, valid := displayModeFromString(value); valid {
			if err := r.setProperty(ctx, gxdeDockService, gxdeDockPath, gxdeDockInterface, "DisplayMode", mapped); err != nil {
				return fmt.Errorf("write dock DisplayMode: %w", err)
			}
		}
	}
	if value, ok := object["position"].(string); ok {
		if mapped, valid := positionFromString(value); valid {
			if err := r.setProperty(ctx, gxdeDockService, gxdeDockPath, gxdeDockInterface, "Position", mapped); err != nil {
				return fmt.Errorf("write dock Position: %w", err)
			}
		}
	}
	if value, ok := object["icon_size"]; ok {
		if numeric, ok := numberToUint32(value); ok {
			if err := r.setProperty(ctx, gxdeDockService, gxdeDockPath, gxdeDockInterface, "IconSize", numeric); err != nil {
				return fmt.Errorf("write dock IconSize: %w", err)
			}
		}
	}
	if value, ok := object["plugins"]; ok && value != nil {
		raw, err := json.Marshal(value)
		if err == nil {
			if err := r.conn.Object(gxdeDockService, godbus.ObjectPath(gxdeDockPath)).
				CallWithContext(ctx, gxdeDockInterface+".SetPluginSettings", 0, string(raw)).Err; err != nil {
				return fmt.Errorf("write dock plugin settings: %w", err)
			}
		}
	}
	return nil
}

func numberToUint32(value any) (uint32, bool) {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := strconv.ParseUint(string(typed), 10, 32)
		return uint32(parsed), err == nil
	case float64:
		if typed < 0 {
			return 0, false
		}
		return uint32(typed), true
	case uint32:
		return typed, true
	case int:
		if typed < 0 {
			return 0, false
		}
		return uint32(typed), true
	}
	return 0, false
}

// --- screensaver (com.deepin.ScreenSaver) ---

func (r *Registry) readWaylandScreensaver(ctx context.Context) (json.RawMessage, error) {
	var current string
	var batteryDelay, linePowerDelay int32
	var lockScreenAtAwake bool

	if err := r.getProperty(ctx, screensaverService, screensaverPath, screensaverInterface, "currentScreenSaver", &current); err != nil {
		return nil, fmt.Errorf("read screensaver current: %w", err)
	}
	if err := r.getProperty(ctx, screensaverService, screensaverPath, screensaverInterface, "batteryScreenSaverTimeout", &batteryDelay); err != nil {
		return nil, fmt.Errorf("read screensaver battery timeout: %w", err)
	}
	if err := r.getProperty(ctx, screensaverService, screensaverPath, screensaverInterface, "linePowerScreenSaverTimeout", &linePowerDelay); err != nil {
		return nil, fmt.Errorf("read screensaver line power timeout: %w", err)
	}
	if err := r.getProperty(ctx, screensaverService, screensaverPath, screensaverInterface, "lockScreenAtAwake", &lockScreenAtAwake); err != nil {
		return nil, fmt.Errorf("read screensaver lock screen at awake: %w", err)
	}

	return json.Marshal(map[string]any{
		"version":              "1.0",
		"battery_delay":        batteryDelay,
		"line_power_delay":     linePowerDelay,
		"lock_screen_at_awake": lockScreenAtAwake,
		"current":              current,
	})
}

func (r *Registry) writeWaylandScreensaver(ctx context.Context, data json.RawMessage) error {
	object, err := decodeJSONObject(data)
	if err != nil {
		return err
	}
	if value, ok := object["current"].(string); ok {
		if err := r.setProperty(ctx, screensaverService, screensaverPath, screensaverInterface, "currentScreenSaver", value); err != nil {
			return fmt.Errorf("write screensaver current: %w", err)
		}
	}
	if value, ok := valueToInt32(object["battery_delay"]); ok {
		if err := r.setProperty(ctx, screensaverService, screensaverPath, screensaverInterface, "batteryScreenSaverTimeout", value); err != nil {
			return fmt.Errorf("write screensaver battery timeout: %w", err)
		}
	}
	if value, ok := valueToInt32(object["line_power_delay"]); ok {
		if err := r.setProperty(ctx, screensaverService, screensaverPath, screensaverInterface, "linePowerScreenSaverTimeout", value); err != nil {
			return fmt.Errorf("write screensaver line power timeout: %w", err)
		}
	}
	if value, ok := object["lock_screen_at_awake"].(bool); ok {
		if err := r.setProperty(ctx, screensaverService, screensaverPath, screensaverInterface, "lockScreenAtAwake", value); err != nil {
			return fmt.Errorf("write screensaver lock screen at awake: %w", err)
		}
	}
	return nil
}

func valueToInt32(value any) (int32, bool) {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := strconv.ParseInt(string(typed), 10, 32)
		return int32(parsed), err == nil
	case float64:
		return int32(typed), true
	case int32:
		return typed, true
	case int:
		return int32(typed), true
	}
	return 0, false
}

// --- screen edge (gxde-requ configuration) ---

var qtIniEscapes = map[byte]byte{
	'\\': '\\',
	'"':  '"',
	'n':  '\n',
	't':  '\t',
	'r':  '\r',
}

func decodeQtIniValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && strings.HasPrefix(value, "\"") && strings.HasSuffix(value, "\"") {
		value = value[1 : len(value)-1]
	}
	var builder strings.Builder
	for index := 0; index < len(value); index++ {
		if value[index] == '\\' && index+1 < len(value) {
			next := value[index+1]
			if mapped, ok := qtIniEscapes[next]; ok {
				builder.WriteByte(mapped)
			} else {
				builder.WriteByte(next)
			}
			index++
			continue
		}
		builder.WriteByte(value[index])
	}
	return builder.String()
}

func screenEdgeConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "GXDE", "gxde-requ", "gxde-requ-setting.qaq"), nil
}

func readWaylandScreenEdge() (json.RawMessage, error) {
	path, err := screenEdgeConfigPath()
	if err != nil {
		return nil, err
	}
	values := map[string]string{
		"TopLeftShell":    "",
		"TopRightShell":   "",
		"LowerLeftShell":  "",
		"LowerRightShell": "",
	}
	data, err := os.ReadFile(path)
	if err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimRight(line, "\r")
			for key := range values {
				prefix := key + "="
				if strings.HasPrefix(line, prefix) {
					values[key] = decodeQtIniValue(strings.TrimPrefix(line, prefix))
				}
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	return json.Marshal(map[string]any{
		"version":      "1.0",
		"left_bottom":  values["LowerLeftShell"],
		"left_top":     values["TopLeftShell"],
		"right_bottom": values["LowerRightShell"],
		"right_top":    values["TopRightShell"],
	})
}

func writeWaylandScreenEdge(ctx context.Context, data json.RawMessage) error {
	object, err := decodeJSONObject(data)
	if err != nil {
		return err
	}
	setter, lookErr := exec.LookPath("gxde-requ-setter")
	if lookErr != nil {
		return fmt.Errorf("gxde-requ-setter not found: %w", lookErr)
	}

	fields := []struct {
		jsonKey string
		place   string
	}{
		{"left_top", "TopLeft"},
		{"right_top", "TopRight"},
		{"left_bottom", "LowerLeft"},
		{"right_bottom", "LowerRight"},
	}
	for _, field := range fields {
		value, ok := object[field.jsonKey].(string)
		if !ok {
			continue
		}
		var command *exec.Cmd
		if value == "" {
			command = exec.CommandContext(ctx, setter, "--clear", field.place)
		} else {
			command = exec.CommandContext(ctx, setter, "--set", field.place, value)
		}
		if err := command.Run(); err != nil {
			return fmt.Errorf("write screen edge %s: %w", field.place, err)
		}
	}
	return nil
}

// --- legacy X11 backend ---

func (r *Registry) readEndpointRaw(ctx context.Context, name string) (json.RawMessage, error) {
	endpoint, ok := r.Endpoint(name)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnavailable, name)
	}

	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var data []byte
	err := r.conn.Object(endpoint.Service, godbus.ObjectPath(endpoint.Path)).
		CallWithContext(callCtx, SyncConfigInterface+".Get", 0).
		Store(&data)
	if err != nil {
		if isUnavailable(err) {
			return nil, fmt.Errorf("%w: %s", ErrUnavailable, name)
		}
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("read %s: endpoint returned invalid JSON", name)
	}
	return json.RawMessage(data), nil
}

func (r *Registry) writeEndpointRaw(ctx context.Context, name string, data json.RawMessage) error {
	if !json.Valid(data) {
		return fmt.Errorf("write %s: invalid JSON", name)
	}
	endpoint, ok := r.Endpoint(name)
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnavailable, name)
	}

	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := r.conn.Object(endpoint.Service, godbus.ObjectPath(endpoint.Path)).
		CallWithContext(callCtx, SyncConfigInterface+".Set", 0, []byte(data)).Err; err != nil {
		if isUnavailable(err) {
			return fmt.Errorf("%w: %s", ErrUnavailable, name)
		}
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}
