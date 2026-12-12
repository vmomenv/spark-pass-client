package dbus

import (
	godbus "github.com/godbus/dbus/v5"
)

const (
	SyncBusName     = "com.deepin.sync.Daemon"
	DeepinIDBusName = "com.deepin.deepinid"

	SyncPath     = "/com/deepin/sync/Daemon"
	DeepinIDPath = "/com/deepin/deepinid"

	SyncInterface     = "com.deepin.sync.Daemon"
	DeepinIDInterface = "com.deepin.deepinid"

	PropertiesInterface = "org.freedesktop.DBus.Properties"
)

type IntString struct {
	State       int32
	Description string
}

const (
	StateSyncing = int32(100)
	StateSuccess = int32(200)
	StateFailed  = int32(1001)
)

type Info struct {
	HardwareID  string
	MachineName string
}

type Session interface {
	Login()
	Logout()
	SyncNow()
	IsOnline() bool
	UserInfo() map[string]godbus.Variant
	SwitcherDump() string
	SwitcherGet(name string) bool
	SwitcherSet(name string, enabled bool) error
	Register(name, service, path string)
	SetSession(values map[string]godbus.Variant) error
	Snapshot() (IntString, uint64)
}
