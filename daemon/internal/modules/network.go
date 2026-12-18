package modules

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var (
	connectionTypePattern = regexp.MustCompile(`(?m)^\s*type\s*=\s*wifi\s*$`)
	ssidLinePattern       = regexp.MustCompile(`(?m)^\s*ssid\s*=\s*(.+?)\s*$`)
	keyMgmtLinePattern    = regexp.MustCompile(`(?mi)^\s*key-mgmt\s*=\s*(\S+)\s*$`)

	forbiddenNetworkPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?m)^\s*\[vpn\]`),
		regexp.MustCompile(`(?m)^\s*\[pppoe\]`),
		regexp.MustCompile(`(?m)^\s*\[802-1x\]`),
		regexp.MustCompile(`(?mi)^\s*key-mgmt\s*=\s*wpa-eap\s*$`),
		regexp.MustCompile(`(?mi)^\s*proxy-password(?:-flags)?\s*=`),
	}
)

// personalWifiConnection returns a stable identity key for supported personal
// Wi-Fi connections, and false for enterprise/VPN/other profiles.
func personalWifiConnection(connection map[string]any) (string, bool) {
	kind, _ := connection["type"].(string)
	if kind != "wifi" {
		return "", false
	}

	filename, _ := connection["filename"].(string)
	if !strings.HasSuffix(filename, ".nmconnection") {
		return "", false
	}

	contents, _ := connection["contents"].(string)
	if contents == "" {
		return "", false
	}

	compact := strings.Join(strings.Fields(contents), "")
	if compact == "" {
		return "", false
	}
	raw, err := base64.StdEncoding.DecodeString(compact)
	if err != nil || len(raw) == 0 {
		return "", false
	}

	text := string(raw)
	if strings.ContainsRune(text, '\x00') {
		return "", false
	}
	for _, pattern := range forbiddenNetworkPatterns {
		if pattern.MatchString(text) {
			return "", false
		}
	}
	if !connectionTypePattern.MatchString(text) {
		return "", false
	}

	ssidMatch := ssidLinePattern.FindStringSubmatch(text)
	if len(ssidMatch) < 2 {
		return "", false
	}
	ssid := strings.TrimSpace(ssidMatch[1])

	keyMgmt := ""
	if match := keyMgmtLinePattern.FindStringSubmatch(text); len(match) > 1 {
		keyMgmt = strings.ToLower(strings.TrimSpace(match[1]))
	}
	switch keyMgmt {
	case "", "none", "wpa-psk", "sae":
	default:
		return "", false
	}

	return "wifi\x00" + ssid + "\x00" + keyMgmt, true
}

func decodeJSONObject(data []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil {
		return nil, err
	}
	if object == nil {
		return nil, fmt.Errorf("not a JSON object")
	}
	return object, nil
}

func filterNetworkPayload(data []byte) (json.RawMessage, error) {
	object, err := decodeJSONObject(data)
	if err != nil {
		return nil, fmt.Errorf("network payload: %w", err)
	}

	rawConnections, ok := object["connections"].([]any)
	if !ok {
		return nil, fmt.Errorf("network payload missing connections")
	}

	filtered := make([]any, 0, len(rawConnections))
	for _, item := range rawConnections {
		connection, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if _, ok := personalWifiConnection(connection); ok {
			filtered = append(filtered, connection)
		}
	}
	object["connections"] = filtered

	result, err := json.Marshal(object)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// mergeNetworkPayload keeps locally configured non-personal connections (for
// example enterprise Wi-Fi) while applying the remote personal Wi-Fi profiles.
func mergeNetworkPayload(localData, remoteData []byte) (json.RawMessage, error) {
	localObject, err := decodeJSONObject(localData)
	if err != nil {
		return nil, err
	}
	remoteObject, err := decodeJSONObject(remoteData)
	if err != nil {
		return nil, err
	}

	rawLocal, _ := localObject["connections"].([]any)
	rawRemote, _ := remoteObject["connections"].([]any)

	merged := make([]any, 0, len(rawLocal)+len(rawRemote))
	for _, item := range rawLocal {
		connection, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if _, personal := personalWifiConnection(connection); !personal {
			merged = append(merged, connection)
		}
	}
	for _, item := range rawRemote {
		connection, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if _, personal := personalWifiConnection(connection); personal {
			merged = append(merged, connection)
		}
	}

	if _, ok := localObject["version"]; !ok {
		if version, ok := remoteObject["version"]; ok {
			localObject["version"] = version
		}
	}
	localObject["connections"] = merged

	return json.Marshal(localObject)
}

func canonicalizeJSON(data json.RawMessage) (json.RawMessage, error) {
	object, err := decodeJSONObject(data)
	if err != nil {
		return nil, err
	}
	return json.Marshal(object)
}
