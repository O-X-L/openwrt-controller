package apkpin

import (
	"strings"
	"testing"

	"controller/internal/agent"
	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
)

// fakePublisher implements mqttservice.Publisher without a broker.
type fakePublisher struct {
	connected map[string]bool
	published []publishedCall
}

type publishedCall struct {
	connectID string
	kind      string
	payload   string
}

func (f *fakePublisher) Publish(connectID, kind, payloadJSON string) error {
	f.published = append(f.published, publishedCall{connectID, kind, payloadJSON})
	return nil
}

func (f *fakePublisher) IsDeviceConnected(connectID string) bool { return f.connected[connectID] }

func TestReconcileDispatchesToStaleConnectedDevices(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			ListDevicesWithStaleApkPinFunc: func(expected string) ([]types.Device, error) {
				if expected != agent.ExpectedVersion {
					t.Errorf("expected the query for %q, got %q", agent.ExpectedVersion, expected)
				}
				return []types.Device{
					{ID: 1, ConnectID: "stale-online", AgentVersion: "1.3.0"},
					{ID: 2, ConnectID: "stale-offline", AgentVersion: "1.3.0"},
				}, nil
			},
		},
		Task: &db.TestMockTaskStore{},
	}

	p := &fakePublisher{connected: map[string]bool{"stale-online": true, "stale-offline": false}}

	if err := reconcile(store, p); err != nil {
		t.Fatal(err)
	}

	if len(p.published) != 1 {
		t.Fatalf("expected one dispatch (only the connected stale device), got %d", len(p.published))
	}
	call := p.published[0]
	if call.connectID != "stale-online" {
		t.Errorf("expected dispatch to stale-online, got %q", call.connectID)
	}
	if call.kind != config.TASK_KIND_APK_PIN {
		t.Errorf("expected kind %q, got %q", config.TASK_KIND_APK_PIN, call.kind)
	}
	if !strings.Contains(call.payload, `"compat"`) {
		t.Errorf("payload must carry the compat line: %s", call.payload)
	}
}

func TestReconcileNoopWhenNoStaleDevices(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			ListDevicesWithStaleApkPinFunc: func(string) ([]types.Device, error) { return nil, nil },
		},
		Task: &db.TestMockTaskStore{},
	}
	p := &fakePublisher{connected: map[string]bool{}}

	if err := reconcile(store, p); err != nil {
		t.Fatal(err)
	}
	if len(p.published) != 0 {
		t.Errorf("expected no dispatch when no device is stale, got %d", len(p.published))
	}
}

func TestReconcileSkipsDevicesWithOutdatedAgent(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			ListDevicesWithStaleApkPinFunc: func(string) ([]types.Device, error) {
				return []types.Device{
					{ID: 1, ConnectID: "modern", AgentVersion: "1.3.2"},
					{ID: 2, ConnectID: "legacy", AgentVersion: "1.1.1"},
					{ID: 3, ConnectID: "unknown", AgentVersion: ""},
				}, nil
			},
		},
		Task: &db.TestMockTaskStore{},
	}
	p := &fakePublisher{connected: map[string]bool{"modern": true, "legacy": true, "unknown": true}}

	if err := reconcile(store, p); err != nil {
		t.Fatal(err)
	}
	if len(p.published) != 1 {
		t.Fatalf("expected one dispatch (only the agent that supports apk-pin), got %d", len(p.published))
	}
	if p.published[0].connectID != "modern" {
		t.Errorf("expected dispatch to modern, got %q", p.published[0].connectID)
	}
}
