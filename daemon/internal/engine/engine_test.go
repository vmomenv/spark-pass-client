package engine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"spark-pass-deepin-sync-daemon/internal/api"
	"spark-pass-deepin-sync-daemon/internal/dbus"
	"spark-pass-deepin-sync-daemon/internal/modules"
	"spark-pass-deepin-sync-daemon/internal/state"
)

type fakeModules struct {
	local      map[string]json.RawMessage
	written    map[string]json.RawMessage
	writeError error
}

func (f *fakeModules) Read(_ context.Context, module string) (json.RawMessage, error) {
	data, ok := f.local[module]
	if !ok {
		return nil, modules.ErrUnavailable
	}
	return data, nil
}

func (f *fakeModules) Write(_ context.Context, module string, data json.RawMessage) error {
	if f.writeError != nil {
		return f.writeError
	}
	f.written[module] = data
	f.local[module] = data
	return nil
}

type putCall struct {
	module       string
	baseRevision int64
}

type fakeAPI struct {
	remote   map[string]*api.Record
	puts     []putCall
	conflict bool
	nextRev  int64
}

func (f *fakeAPI) Get(_ context.Context, module string) (*api.Record, error) {
	return f.remote[module], nil
}

func (f *fakeAPI) Put(_ context.Context, module string, baseRevision int64, data json.RawMessage) (*api.Record, error) {
	f.puts = append(f.puts, putCall{module: module, baseRevision: baseRevision})
	if f.conflict {
		f.conflict = false
		return nil, &api.APIError{Status: 409, Current: &api.Record{Module: module, Revision: 2}}
	}
	f.nextRev++
	record := &api.Record{Module: module, Revision: f.nextRev, Data: data}
	if f.remote == nil {
		f.remote = map[string]*api.Record{}
	}
	f.remote[module] = record
	return record, nil
}

func newState(module string) *state.State {
	syncState := state.New()
	syncState.Enabled = true
	syncState.Modules = map[string]bool{module: true}
	return syncState
}

func TestUploadsLocalConfigurationWhenRemoteMissing(t *testing.T) {
	local := json.RawMessage(`{"version":"1.0","value":1}`)
	engine := &Engine{
		API:     &fakeAPI{},
		Modules: &fakeModules{local: map[string]json.RawMessage{"appearance": local}, written: map[string]json.RawMessage{}},
		State:   newState("appearance"),
	}

	outcome := engine.SyncOnce(context.Background())
	if outcome.State.State != dbus.StateSuccess {
		t.Fatalf("state = %+v", outcome.State)
	}
	if engine.State.RevisionFor("appearance") != 1 {
		t.Fatalf("revision = %d", engine.State.RevisionFor("appearance"))
	}
}

func TestNewDeviceAdoptsRemoteConfiguration(t *testing.T) {
	local := json.RawMessage(`{"version":"1.0","value":1}`)
	remote := json.RawMessage(`{"version":"1.0","value":9}`)
	apiClient := &fakeAPI{remote: map[string]*api.Record{
		"appearance": {Module: "appearance", Revision: 4, Data: remote},
	}}
	moduleClient := &fakeModules{local: map[string]json.RawMessage{"appearance": local}, written: map[string]json.RawMessage{}}
	engine := &Engine{API: apiClient, Modules: moduleClient, State: newState("appearance")}

	outcome := engine.SyncOnce(context.Background())
	if len(outcome.Failed) != 0 {
		t.Fatalf("failed = %v", outcome.Failed)
	}
	expected, err := modules.CanonicalizeJSON(remote)
	if err != nil {
		t.Fatal(err)
	}
	if string(moduleClient.written["appearance"]) != string(expected) {
		t.Fatalf("new device did not adopt remote config: %s", moduleClient.written["appearance"])
	}
	if len(apiClient.puts) != 0 {
		t.Fatalf("new device uploaded local config: %+v", apiClient.puts)
	}
	if engine.State.RevisionFor("appearance") != 4 {
		t.Fatalf("revision = %d", engine.State.RevisionFor("appearance"))
	}
}

func TestLocalChangeRetriesAfterConflict(t *testing.T) {
	local := json.RawMessage(`{"version":"1.0","value":2}`)
	apiClient := &fakeAPI{conflict: true}
	engine := &Engine{
		API:     apiClient,
		Modules: &fakeModules{local: map[string]json.RawMessage{"appearance": local}, written: map[string]json.RawMessage{}},
		State:   newState("appearance"),
	}
	engine.State.SetRevision("appearance", 1, hash(json.RawMessage(`{"version":"1.0","value":1}`)))

	outcome := engine.SyncOnce(context.Background())
	if len(outcome.Failed) != 0 {
		t.Fatalf("failed = %v", outcome.Failed)
	}
	if len(apiClient.puts) != 2 || apiClient.puts[1].baseRevision != 2 {
		t.Fatalf("puts = %+v", apiClient.puts)
	}
	if engine.State.RevisionFor("appearance") != 1 {
		t.Fatalf("revision = %d", engine.State.RevisionFor("appearance"))
	}
}

func TestAppliesRemoteRevisionWhenLocalUnchanged(t *testing.T) {
	local := json.RawMessage(`{"version":"1.0","value":1}`)
	remote := json.RawMessage(`{"version":"1.0","value":2}`)
	apiClient := &fakeAPI{remote: map[string]*api.Record{
		"appearance": {Module: "appearance", Revision: 2, Data: remote},
	}}
	moduleClient := &fakeModules{local: map[string]json.RawMessage{"appearance": local}, written: map[string]json.RawMessage{}}
	engine := &Engine{API: apiClient, Modules: moduleClient, State: newState("appearance")}
	engine.State.SetRevision("appearance", 1, hash(local))

	outcome := engine.SyncOnce(context.Background())
	if len(outcome.Failed) != 0 {
		t.Fatalf("failed = %v", outcome.Failed)
	}
	expected, err := modules.CanonicalizeJSON(remote)
	if err != nil {
		t.Fatal(err)
	}
	if string(moduleClient.written["appearance"]) != string(expected) {
		t.Fatalf("written = %s", moduleClient.written["appearance"])
	}
	if engine.State.RevisionFor("appearance") != 2 {
		t.Fatalf("revision = %d", engine.State.RevisionFor("appearance"))
	}
}

func TestWriteFailureMarksOutcomeFailed(t *testing.T) {
	local := json.RawMessage(`{"version":"1.0","value":1}`)
	apiClient := &fakeAPI{remote: map[string]*api.Record{
		"appearance": {Module: "appearance", Revision: 2, Data: json.RawMessage(`{"version":"1.0","value":2}`)},
	}}
	engine := &Engine{
		API:     apiClient,
		Modules: &fakeModules{local: map[string]json.RawMessage{"appearance": local}, written: map[string]json.RawMessage{}, writeError: errors.New("apply failed")},
		State:   newState("appearance"),
	}
	engine.State.SetRevision("appearance", 1, hash(local))

	outcome := engine.SyncOnce(context.Background())
	if outcome.State.State != dbus.StateFailed {
		t.Fatalf("state = %+v", outcome.State)
	}
	if len(outcome.Failed) != 1 || outcome.Failed[0] != "appearance" {
		t.Fatalf("failed = %v", outcome.Failed)
	}
}

func TestUnavailableModuleIsSkipped(t *testing.T) {
	engine := &Engine{
		API:     &fakeAPI{},
		Modules: &fakeModules{local: map[string]json.RawMessage{}, written: map[string]json.RawMessage{}},
		State:   newState("appearance"),
	}
	outcome := engine.SyncOnce(context.Background())
	if outcome.State.State != dbus.StateSuccess {
		t.Fatalf("state = %+v", outcome.State)
	}
}
