package modules

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	godbus "github.com/godbus/dbus/v5"
)

func TestReadsRealDDEConfig(t *testing.T) {
	conn, err := godbus.SessionBus()
	if err != nil {
		t.Fatalf("session bus: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	registry := NewRegistry(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	found := 0
	for _, name := range Order {
		data, err := registry.Read(ctx, name)
		if err != nil {
			if isUnavailable(err) {
				continue
			}
			t.Fatalf("Read(%s) error = %v", name, err)
		}
		found++
		var object map[string]any
		if err := json.Unmarshal(data, &object); err != nil {
			t.Fatalf("%s is not a JSON object: %v", name, err)
		}
		if _, ok := object["version"]; !ok {
			t.Fatalf("%s payload missing version: %s", name, data)
		}
		if name == "network" {
			connections, ok := object["connections"].([]any)
			if !ok {
				t.Fatalf("network connections missing: %s", data)
			}
			for _, item := range connections {
				connection := item.(map[string]any)
				contents, _ := connection["contents"].(string)
				if _, err := base64.StdEncoding.DecodeString(contents); err != nil {
					t.Fatalf("network contents not base64: %v", err)
				}
			}
		}
	}
	if found == 0 {
		t.Fatal("no DDE module endpoints reachable")
	}
}

func TestWriteBackAppearance(t *testing.T) {
	conn, err := godbus.SessionBus()
	if err != nil {
		t.Fatalf("session bus: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	registry := NewRegistry(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	data, err := registry.Read(ctx, "appearance")
	if err != nil {
		t.Skipf("appearance unavailable: %v", err)
	}
	if err := registry.Write(ctx, "appearance", data); err != nil {
		t.Fatalf("Write(appearance) error = %v", err)
	}
	again, err := registry.Read(ctx, "appearance")
	if err != nil {
		t.Fatalf("Read after Write error = %v", err)
	}
	if string(again) != string(data) {
		t.Fatalf("appearance changed after write-back:\n%s\n%s", data, again)
	}
}

func TestRegisteredEndpointOverridesFallback(t *testing.T) {
	conn, err := godbus.SessionBus()
	if err != nil {
		t.Fatalf("session bus: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	registry := NewRegistry(conn)
	unique := conn.Names()[0]
	registry.Register("appearance", string(unique), "/com/deepin/daemon/Appearance")

	endpoint, ok := registry.Endpoint("appearance")
	if !ok || endpoint.Service != string(unique) {
		t.Fatalf("endpoint = %+v, %v", endpoint, ok)
	}
}
