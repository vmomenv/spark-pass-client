package main

import (
	"fmt"
	"os"

	godbus "github.com/godbus/dbus/v5"

	"spark-pass-deepin-sync-daemon/internal/config"
	"spark-pass-deepin-sync-daemon/internal/credentials"
	dbusservice "spark-pass-deepin-sync-daemon/internal/dbus"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "status":
		status()
	case "login":
		call("Login")
		fmt.Println("已请求登录，请在浏览器中完成 Spark Pass 授权。")
	case "logout":
		call("Logout")
		fmt.Println("已退出同步账户。")
	case "sync":
		if err := switcherSet("enabled", true); err != nil {
			fail(err)
		}
		fmt.Println("已请求同步。")
	case "recovery-code":
		recoveryCode()
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Println("用法: spark-pass-sync <status|login|logout|sync|recovery-code>")
}

func conn() *godbus.Conn {
	connection, err := godbus.SessionBus()
	if err != nil {
		fail(err)
	}
	return connection
}

func call(method string) {
	object := conn().Object(dbusservice.SyncBusName, dbusservice.DeepinIDPath)
	if err := object.Call(dbusservice.DeepinIDInterface+"."+method, 0).Err; err != nil {
		fail(err)
	}
}

func status() {
	object := conn().Object(dbusservice.SyncBusName, dbusservice.SyncPath)

	var online bool
	if err := object.Call(dbusservice.SyncInterface+".IsOnline", 0).Store(&online); err != nil {
		fail(err)
	}
	var stateVariant godbus.Variant
	if err := object.Call(dbusservice.PropertiesInterface+".Get", 0, dbusservice.SyncInterface, "State").Store(&stateVariant); err != nil {
		fail(err)
	}
	var last uint64
	if err := object.Call(dbusservice.PropertiesInterface+".Get", 0, dbusservice.SyncInterface, "LastSyncTime").Store(&last); err != nil {
		fail(err)
	}

	fmt.Printf("online=%t state=%v last_sync=%d\n", online, stateVariant.Value(), last)
}

func switcherSet(name string, enabled bool) error {
	object := conn().Object(dbusservice.SyncBusName, dbusservice.SyncPath)
	return object.Call(dbusservice.SyncInterface+".SwitcherSet", 0, name, enabled).Err
}

func recoveryCode() {
	cfg, err := config.LoadEnv()
	if err != nil {
		fail(err)
	}
	store, _ := credentials.New(cfg.KeyringService, cfg.StateDir+"/credentials.json")
	code, err := store.Get("recovery_code")
	if err != nil {
		fail(fmt.Errorf("no recovery code: %w", err))
	}
	fmt.Println(code)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
