package dbus

import (
	godbus "github.com/godbus/dbus/v5"
)

type propertyObject struct {
	service *Service
}

func (p *propertyObject) Get(iface string, name string) (godbus.Variant, *godbus.Error) {
	properties, err := p.GetAll(iface)
	if err != nil {
		return godbus.Variant{}, err
	}
	value, ok := properties[name]
	if !ok {
		return godbus.Variant{}, godbus.NewError(
			"org.freedesktop.DBus.Error.UnknownProperty",
			[]any{"unknown property " + name},
		)
	}
	return value, nil
}

func (p *propertyObject) GetAll(iface string) (map[string]godbus.Variant, *godbus.Error) {
	state, lastSync := p.service.session.Snapshot()
	userInfo := p.service.session.UserInfo()

	switch iface {
	case SyncInterface:
		return map[string]godbus.Variant{
			"State":        godbus.MakeVariant(state),
			"LastSyncTime": godbus.MakeVariant(lastSync),
			"UserInfo":     godbus.MakeVariant(userInfo),
		}, nil
	case DeepinIDInterface:
		return map[string]godbus.Variant{
			"HardwareID":     godbus.MakeVariant(p.service.info.HardwareID),
			"MachineName":    godbus.MakeVariant(p.service.info.MachineName),
			"UserInfo":       godbus.MakeVariant(userInfo),
			"IsLogin":        godbus.MakeVariant(p.service.session.IsOnline()),
			"DeviceUnlocked": godbus.MakeVariant(true),
		}, nil
	default:
		return nil, godbus.NewError(
			"org.freedesktop.DBus.Error.UnknownInterface",
			[]any{"unknown interface " + iface},
		)
	}
}

func (p *propertyObject) Set(iface string, name string, _ godbus.Variant) *godbus.Error {
	return godbus.NewError(
		"org.freedesktop.DBus.Error.PropertyReadOnly",
		[]any{"property " + iface + "." + name + " is read-only"},
	)
}
