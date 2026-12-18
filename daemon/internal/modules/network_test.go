package modules

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func nmconnection(t *testing.T, extra string) string {
	t.Helper()
	contents := "[connection]\nid=Test\ntype=wifi\n\n[wifi]\nssid=TestNet\n\n" + extra
	return base64.StdEncoding.EncodeToString([]byte(contents))
}

func TestFilterNetworkPayloadDropsEnterpriseAndKeepsPersonal(t *testing.T) {
	payload := map[string]any{
		"version": "1.0",
		"connections": []any{
			map[string]any{
				"type":     "wifi",
				"filename": "Home.nmconnection",
				"contents": nmconnection(t, "[wifi-security]\nkey-mgmt=wpa-psk\npsk=secret\n"),
			},
			map[string]any{
				"type":     "wifi",
				"filename": "Corp.nmconnection",
				"contents": nmconnection(t, "[wifi-security]\nkey-mgmt=wpa-eap\n\n[802-1x]\nidentity=me\n"),
			},
			map[string]any{
				"type":     "vpn",
				"filename": "Vpn.nmconnection",
				"contents": nmconnection(t, ""),
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	filtered, err := filterNetworkPayload(raw)
	if err != nil {
		t.Fatalf("filterNetworkPayload: %v", err)
	}
	var object struct {
		Connections []struct {
			Filename string `json:"filename"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(filtered, &object); err != nil {
		t.Fatal(err)
	}
	if len(object.Connections) != 1 || object.Connections[0].Filename != "Home.nmconnection" {
		t.Fatalf("unexpected filtered connections: %+v", object.Connections)
	}
}

func TestMergeNetworkPayloadKeepsLocalEnterprise(t *testing.T) {
	local := map[string]any{
		"version": "1.0",
		"connections": []any{
			map[string]any{
				"type":     "wifi",
				"filename": "Corp.nmconnection",
				"contents": nmconnection(t, "[wifi-security]\nkey-mgmt=wpa-eap\n\n[802-1x]\nidentity=me\n"),
			},
			map[string]any{
				"type":     "wifi",
				"filename": "OldPersonal.nmconnection",
				"contents": nmconnection(t, "[wifi-security]\nkey-mgmt=wpa-psk\npsk=old\n"),
			},
		},
	}
	remote := map[string]any{
		"version": "1.0",
		"connections": []any{
			map[string]any{
				"type":     "wifi",
				"filename": "Remote.nmconnection",
				"contents": nmconnection(t, "[wifi-security]\nkey-mgmt=wpa-psk\npsk=new\n"),
			},
		},
	}
	localRaw, _ := json.Marshal(local)
	remoteRaw, _ := json.Marshal(remote)

	merged, err := mergeNetworkPayload(localRaw, remoteRaw)
	if err != nil {
		t.Fatalf("mergeNetworkPayload: %v", err)
	}
	var object struct {
		Connections []struct {
			Filename string `json:"filename"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(merged, &object); err != nil {
		t.Fatal(err)
	}
	if len(object.Connections) != 2 {
		t.Fatalf("unexpected merged connections: %+v", object.Connections)
	}
	if object.Connections[0].Filename != "Corp.nmconnection" || object.Connections[1].Filename != "Remote.nmconnection" {
		t.Fatalf("unexpected merged connections: %+v", object.Connections)
	}
}
