package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

func testClient(t *testing.T) *Client {
	t.Helper()
	token := os.Getenv("SPARK_PASS_SYNC_TEST_TOKEN")
	server := os.Getenv("SPARK_PASS_SYNC_TEST_SERVER")
	if token == "" || server == "" {
		t.Skip("SPARK_PASS_SYNC_TEST_TOKEN and SPARK_PASS_SYNC_TEST_SERVER are required")
	}
	return New(server, token, "")
}

func TestDeviceRegistrationAndSync(t *testing.T) {
	client := testClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := client.DeleteAccount(ctx); err != nil {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Status != 401 {
			t.Logf("cleanup delete: %v", err)
		}
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_ = client.DeleteAccount(cleanupCtx)
	})

	first, err := client.RegisterDevice(ctx, "Test Device A", "linux", "", "")
	if err != nil {
		t.Fatalf("RegisterDevice() error = %v", err)
	}
	if first.DeviceToken == "" || first.RecoveryCode == "" {
		t.Fatalf("missing credentials: %+v", first)
	}

	second, err := client.RegisterDevice(ctx, "Stolen Device", "linux", "", "")
	if !errors.Is(err, ErrDeviceApprovalRequired) {
		t.Fatalf("second registration error = %v, want approval required", err)
	}
	if second != nil {
		t.Fatal("second registration unexpectedly succeeded")
	}

	recovered, err := client.RegisterDevice(ctx, "Test Device B", "linux", first.RecoveryCode, "")
	if err != nil {
		t.Fatalf("recovery registration error = %v", err)
	}
	if recovered.RecoveryCode == "" || recovered.RecoveryCode == first.RecoveryCode {
		t.Fatal("recovery code was not rotated")
	}

	approved, err := client.RegisterDevice(ctx, "Test Device C", "linux", "", first.DeviceToken)
	if err != nil || approved == nil {
		t.Fatalf("approved registration error = %v", err)
	}

	client.DeviceToken = first.DeviceToken
	payload := json.RawMessage(`{"version":"1.0","font_size":9,"gtk":"deepin-dark"}`)
	record, err := client.Put(ctx, "appearance", 0, payload)
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if record.Revision != 1 {
		t.Fatalf("revision = %d, want 1", record.Revision)
	}

	if _, err := client.Put(ctx, "appearance", 0, payload); err == nil {
		t.Fatal("stale Put() expected conflict")
	} else {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Status != 409 || apiErr.Current == nil {
			t.Fatalf("conflict error = %v", err)
		}
	}

	read, err := client.Get(ctx, "appearance")
	if err != nil || read == nil {
		t.Fatalf("Get() = %v, %v", read, err)
	}
	if string(read.Data) != string(payload) {
		t.Fatalf("data = %s, want %s", read.Data, payload)
	}

	statuses, err := client.Status(ctx)
	if err != nil {
		t.Fatalf("Status() error = %v", err)
	}
	found := false
	for _, status := range statuses {
		if status.Module == "appearance" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Status() missing appearance: %v", statuses)
	}

	devices, err := client.ListDevices(ctx)
	if err != nil || len(devices) < 3 {
		t.Fatalf("ListDevices() len = %d, %v", len(devices), err)
	}

	if err := client.DeleteAccount(ctx); err != nil {
		t.Fatalf("DeleteAccount() error = %v", err)
	}
}
