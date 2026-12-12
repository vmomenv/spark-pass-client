package dbus

import (
	"fmt"
	"strings"

	godbus "github.com/godbus/dbus/v5"
)

type Service struct {
	conn         *godbus.Conn
	session      Session
	info         Info
	syncObject   *syncObject
	deepinObject *deepinObject
	compatObject *compatObject
	properties   *propertyObject
	owned        []string
}

func NewService(conn *godbus.Conn, session Session, info Info) *Service {
	service := &Service{conn: conn, session: session, info: info}
	service.syncObject = &syncObject{service: service}
	service.deepinObject = &deepinObject{service: service}
	service.compatObject = &compatObject{service: service}
	service.properties = &propertyObject{service: service}
	return service
}

func (s *Service) Own() error {
	for _, name := range []string{SyncBusName, DeepinIDBusName} {
		reply, err := s.conn.RequestName(name, godbus.NameFlagDoNotQueue)
		if err != nil {
			return fmt.Errorf("request bus name %s: %w", name, err)
		}
		if reply != godbus.RequestNameReplyPrimaryOwner {
			return fmt.Errorf("bus name %s is already owned", name)
		}
		s.owned = append(s.owned, name)
	}

	if err := s.conn.Export(s.syncObject, SyncPath, SyncInterface); err != nil {
		return err
	}
	if err := s.conn.Export(s.deepinObject, DeepinIDPath, DeepinIDInterface); err != nil {
		return err
	}
	if err := s.conn.Export(s.compatObject, DeepinIDPath, SyncInterface); err != nil {
		return err
	}
	if err := s.conn.Export(s.properties, SyncPath, PropertiesInterface); err != nil {
		return err
	}
	if err := s.conn.Export(s.properties, DeepinIDPath, PropertiesInterface); err != nil {
		return err
	}
	if err := s.conn.Export(&introspectable{xml: syncIntrospection}, SyncPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		return err
	}
	if err := s.conn.Export(&introspectable{xml: deepinIntrospection}, DeepinIDPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		return err
	}

	return nil
}

func (s *Service) Close() {
	for _, name := range s.owned {
		_, _ = s.conn.ReleaseName(name)
	}
	s.owned = nil
}

func (s *Service) PublishState(state IntString) {
	_ = s.conn.Emit(SyncPath, SyncInterface+".StateChanged", state)
	s.emitPropertiesChanged(SyncPath, SyncInterface, map[string]godbus.Variant{
		"State": godbus.MakeVariant(state),
	})
}

func (s *Service) PublishLastSync(seconds uint64) {
	_ = s.conn.Emit(SyncPath, SyncInterface+".LastSyncTimeChanged", seconds)
	s.emitPropertiesChanged(SyncPath, SyncInterface, map[string]godbus.Variant{
		"LastSyncTime": godbus.MakeVariant(seconds),
	})
}

func (s *Service) PublishUserInfo(info map[string]godbus.Variant) {
	_ = s.conn.Emit(SyncPath, SyncInterface+".UserInfoChanged", info)
	_ = s.conn.Emit(DeepinIDPath, DeepinIDInterface+".UserInfoChanged", info)
	_ = s.conn.Emit(DeepinIDPath, DeepinIDInterface+".IsLoginChanged", s.session.IsOnline())
	s.emitPropertiesChanged(SyncPath, SyncInterface, map[string]godbus.Variant{
		"UserInfo": godbus.MakeVariant(info),
	})
	s.emitPropertiesChanged(DeepinIDPath, DeepinIDInterface, map[string]godbus.Variant{
		"UserInfo": godbus.MakeVariant(info),
		"IsLogin":  godbus.MakeVariant(s.session.IsOnline()),
	})
}

func (s *Service) PublishSwitcher(name string, enabled bool) {
	_ = s.conn.Emit(SyncPath, SyncInterface+".SwitcherChange", name, enabled)
}

func (s *Service) emitPropertiesChanged(path string, iface string, changed map[string]godbus.Variant) {
	_ = s.conn.Emit(godbus.ObjectPath(path), PropertiesInterface+".PropertiesChanged",
		iface, changed, []string{})
}

type syncObject struct {
	service *Service
}

func (o *syncObject) SwitcherDump() (string, *godbus.Error) {
	return o.service.session.SwitcherDump(), nil
}

func (o *syncObject) SwitcherGet(name string) (bool, *godbus.Error) {
	return o.service.session.SwitcherGet(name), nil
}

func (o *syncObject) SwitcherSet(name string, enabled bool) *godbus.Error {
	if err := o.service.session.SwitcherSet(name, enabled); err != nil {
		return godbus.NewError("com.deepin.sync.Error.Failed", []any{err.Error()})
	}
	return nil
}

func (o *syncObject) IsOnline() (bool, *godbus.Error) {
	return o.service.session.IsOnline(), nil
}

func (o *syncObject) Register(sender godbus.Sender, name string, path string) *godbus.Error {
	o.service.session.Register(name, string(sender), path)
	return nil
}

func (o *syncObject) OnMessage(_ map[string]godbus.Variant) *godbus.Error {
	return nil
}

type deepinObject struct {
	service *Service
}

func (o *deepinObject) Login() *godbus.Error {
	go o.service.session.Login()
	return nil
}

func (o *deepinObject) Logout() *godbus.Error {
	go o.service.session.Logout()
	return nil
}

func (o *deepinObject) Get() ([]byte, *godbus.Error) {
	return []byte("{}"), nil
}

func (o *deepinObject) Set(values map[string]godbus.Variant) *godbus.Error {
	if err := o.service.session.SetSession(values); err != nil {
		return godbus.NewError("com.deepin.deepinid.Error.Failed", []any{err.Error()})
	}
	return nil
}

func (o *deepinObject) GetToken() (string, *godbus.Error) {
	return "", nil
}

func (o *deepinObject) HasConfirmPrivacy(_ string) (bool, *godbus.Error) {
	return true, nil
}

func (o *deepinObject) ConfirmPrivacy(_ string) *godbus.Error {
	return nil
}

func (o *deepinObject) RevokeAccess(_ string) *godbus.Error {
	return nil
}

func (o *deepinObject) UnlockDevice() *godbus.Error {
	return nil
}

type compatObject struct {
	service *Service
}

func (o *compatObject) Login() *godbus.Error {
	go o.service.session.Login()
	return nil
}

func (o *compatObject) Logout() *godbus.Error {
	go o.service.session.Logout()
	return nil
}

type introspectable struct {
	xml string
}

func (i *introspectable) Introspect() (string, *godbus.Error) {
	return i.xml, nil
}

func interfaceXML(indent string, name string, properties map[string]string) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "%s<interface name=%q>\n", indent, name)
	for property, signature := range properties {
		fmt.Fprintf(&builder, "%s  <property name=%q type=%q access=\"read\"/>\n", indent, property, signature)
	}
	builder.WriteString(indent + "</interface>\n")
	return builder.String()
}

var syncIntrospection = fmt.Sprintf(`<node>
  <interface name=%q>
    <method name="SwitcherDump"><arg type="s" direction="out"/></method>
    <method name="SwitcherGet"><arg type="s" direction="in"/><arg type="b" direction="out"/></method>
    <method name="SwitcherSet"><arg type="s" direction="in"/><arg type="b" direction="in"/></method>
    <method name="IsOnline"><arg type="b" direction="out"/></method>
    <method name="Register"><arg type="s" direction="in"/><arg type="s" direction="in"/></method>
    <method name="OnMessage"><arg type="a{sv}" direction="in"/></method>
    <property name="State" type="(is)" access="read"/>
    <property name="LastSyncTime" type="t" access="read"/>
    <property name="UserInfo" type="a{sv}" access="read"/>
    <signal name="SwitcherChange"><arg type="s"/><arg type="b"/></signal>
    <signal name="StateChanged"><arg type="(is)"/></signal>
    <signal name="LastSyncTimeChanged"><arg type="t"/></signal>
    <signal name="UserInfoChanged"><arg type="a{sv}"/></signal>
  </interface>
</node>`, SyncInterface)

var deepinIntrospection = fmt.Sprintf(`<node>
  <interface name=%q>
    <method name="Login"/>
    <method name="Logout"/>
    <method name="Get"><arg type="ay" direction="out"/></method>
    <method name="Set"><arg type="a{sv}" direction="in"/></method>
    <method name="GetToken"><arg type="s" direction="out"/></method>
    <method name="HasConfirmPrivacy"><arg type="s" direction="in"/><arg type="b" direction="out"/></method>
    <method name="ConfirmPrivacy"><arg type="s" direction="in"/></method>
    <method name="RevokeAccess"><arg type="s" direction="in"/></method>
    <method name="UnlockDevice"/>
    <property name="HardwareID" type="s" access="read"/>
    <property name="MachineName" type="s" access="read"/>
    <property name="UserInfo" type="a{sv}" access="read"/>
    <property name="IsLogin" type="b" access="read"/>
    <property name="DeviceUnlocked" type="b" access="read"/>
    <signal name="UserInfoChanged"><arg type="a{sv}"/></signal>
    <signal name="IsLoginChanged"><arg type="b"/></signal>
  </interface>
</node>`, DeepinIDInterface)
