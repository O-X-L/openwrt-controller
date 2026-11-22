package scheduler

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"controller/internal/config"
	"controller/internal/config/openwrt_models"
	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/types"
)

type mockPublisher struct {
	mu    sync.Mutex
	calls []string
	// notConnected lists connect_ids IsDeviceConnected should report as
	// offline - absent from it (including a nil map, the zero value) means
	// online, matching every device being connected by default.
	notConnected map[string]bool
}

func (p *mockPublisher) Publish(connectID, kind, payloadJSON string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, connectID+"|"+kind)
	return nil
}

func (p *mockPublisher) IsDeviceConnected(connectID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.notConnected[connectID]
}

func (p *mockPublisher) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

func TestDispatchToAllDevicesPublishesAndTagsMonitorType(t *testing.T) {
	var addedMonitorTypes []string
	var addedPayloads []string
	var mu sync.Mutex

	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) {
				return []types.Group{{ID: 1}}, nil
			},
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func(groupIDs []int) ([]types.Device, error) {
				if len(groupIDs) != 1 || groupIDs[0] != 1 {
					t.Errorf("expected to be queried for group [1], got %v", groupIDs)
				}
				return []types.Device{{ID: 1, ConnectID: "conn-1"}, {ID: 2, ConnectID: "conn-2"}}, nil
			},
		},
		Task: &db.TestMockTaskStore{
			AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
				mu.Lock()
				addedMonitorTypes = append(addedMonitorTypes, monitorType)
				addedPayloads = append(addedPayloads, payloadJSON)
				mu.Unlock()
				if kind != config.TASK_KIND_GENERIC {
					t.Errorf("expected kind %q, got %q", config.TASK_KIND_GENERIC, kind)
				}
				return types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, MonitorType: monitorType}, nil
			},
		},
	}

	pub := &mockPublisher{}
	s := New(store, pub)

	task := monitor.MonitoringTask{Type: "cpu-load", Command: "cat /proc/loadavg", Interval: time.Hour}
	s.dispatchToAllDevices(task)

	if pub.callCount() != 2 {
		t.Fatalf("expected 2 publishes (one per device), got %d: %v", pub.callCount(), pub.calls)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(addedMonitorTypes) != 2 || addedMonitorTypes[0] != "cpu-load" || addedMonitorTypes[1] != "cpu-load" {
		t.Errorf("expected both tasks tagged with monitor_type 'cpu-load', got %v", addedMonitorTypes)
	}
	for _, payload := range addedPayloads {
		if strings.Contains(payload, `"persist"`) {
			t.Errorf("expected scheduler-dispatched monitoring tasks to omit persist from the payload, got %s", payload)
		}
	}
}

func TestDispatchToAllDevicesSkipsPublishOnStoreFailure(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) {
				return []types.Group{{ID: 1}}, nil
			},
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func(groupIDs []int) ([]types.Device, error) {
				return []types.Device{{ID: 1, ConnectID: "conn-1"}}, nil
			},
		},
		Task: &db.TestMockTaskStore{
			AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
				return types.Task{}, db.ErrNotFound
			},
		},
	}

	pub := &mockPublisher{}
	s := New(store, pub)
	s.dispatchToAllDevices(monitor.MonitoringTask{Type: "cpu-load", Command: "cat /proc/loadavg"})

	if pub.callCount() != 0 {
		t.Errorf("expected no publish when storing the task fails, got %d", pub.callCount())
	}
}

// TestDispatchToAllDevicesSkipsOfflineDevices guards the actual bug report
// this exists for: a device with no live broker connection must get
// neither a stored task row nor a publish attempt - not just a publish
// that silently goes nowhere, which would still leave a "queued" row
// cluttering the WebUI forever.
func TestDispatchToAllDevicesSkipsOfflineDevices(t *testing.T) {
	var addedDeviceIDs []int
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) {
				return []types.Group{{ID: 1}}, nil
			},
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func(groupIDs []int) ([]types.Device, error) {
				return []types.Device{
					{ID: 1, ConnectID: "conn-online"},
					{ID: 2, ConnectID: "conn-offline"},
				}, nil
			},
		},
		Task: &db.TestMockTaskStore{
			AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
				addedDeviceIDs = append(addedDeviceIDs, deviceID)
				return types.Task{TaskID: taskID, DeviceID: deviceID}, nil
			},
		},
	}

	pub := &mockPublisher{notConnected: map[string]bool{"conn-offline": true}}
	s := New(store, pub)
	s.dispatchToAllDevices(monitor.MonitoringTask{Type: "cpu-load", Command: "cat /proc/loadavg"})

	if pub.callCount() != 1 || pub.calls[0] != "conn-online|"+config.TASK_KIND_GENERIC {
		t.Errorf("expected exactly one publish, to the online device only, got %v", pub.calls)
	}
	if len(addedDeviceIDs) != 1 || addedDeviceIDs[0] != 1 {
		t.Errorf("expected a task row to be stored only for the online device, got %v", addedDeviceIDs)
	}
}

// TestDispatchToAllDevicesCoversNestedGroupsExactlyOnce guards against the
// double-dispatch bug the direct-only-per-group design exists to avoid: a
// parent and a child group, each with their own distinct devices, must each
// be dispatched to exactly once - never once via their own group and again
// via an ancestor/descendant's.
func TestDispatchToAllDevicesCoversNestedGroupsExactlyOnce(t *testing.T) {
	parentID, childID := 1, 2
	devicesByGroup := map[int][]types.Device{
		parentID: {{ID: 1, ConnectID: "conn-parent-1"}, {ID: 2, ConnectID: "conn-parent-2"}},
		childID:  {{ID: 3, ConnectID: "conn-child-1"}},
	}

	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) {
				pID := parentID
				return []types.Group{{ID: parentID}, {ID: childID, ParentID: &pID}}, nil
			},
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func(groupIDs []int) ([]types.Device, error) {
				if len(groupIDs) != 1 {
					t.Fatalf("expected the scheduler to query one group at a time (direct membership only), got %v", groupIDs)
				}
				return devicesByGroup[groupIDs[0]], nil
			},
		},
		Task: &db.TestMockTaskStore{
			AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
				return types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, MonitorType: monitorType}, nil
			},
		},
	}

	pub := &mockPublisher{}
	s := New(store, pub)
	s.dispatchToAllDevices(monitor.MonitoringTask{Type: "cpu-load", Command: "cat /proc/loadavg"})

	wantTotal := len(devicesByGroup[parentID]) + len(devicesByGroup[childID])
	if pub.callCount() != wantTotal {
		t.Fatalf("expected exactly %d publishes (one per device, no double-dispatch across nested groups), got %d: %v", wantTotal, pub.callCount(), pub.calls)
	}
}

func TestStartDispatchesImmediatelyPerTask(t *testing.T) {
	var mu sync.Mutex
	callsByType := map[string]int{}

	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) {
				return []types.Group{{ID: 1}}, nil
			},
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func(groupIDs []int) ([]types.Device, error) {
				return []types.Device{{ID: 1, ConnectID: "conn-1"}}, nil
			},
		},
		Task: &db.TestMockTaskStore{
			AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
				mu.Lock()
				callsByType[monitorType]++
				mu.Unlock()
				return types.Task{}, nil
			},
		},
	}

	s := New(store, &mockPublisher{})
	s.Tasks = []monitor.MonitoringTask{
		{Type: "cpu-load", Command: "cat /proc/loadavg", Interval: time.Hour},
		{Type: "ram-usage", Command: "cat /proc/meminfo", Interval: time.Hour},
	}
	s.Start()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := callsByType["cpu-load"] >= 1 && callsByType["ram-usage"] >= 1
		mu.Unlock()
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected an immediate dispatch for every configured task, got %v", callsByType)
}

// TestStartStaggersTasksByIndex guards the dispatch stagger: without it every
// task goroutine fires its first dispatch at the same instant, so a fleet's
// worth of commands hit each device at once. With a stagger, task N's first
// dispatch lands ~N*stagger after task 0's.
func TestStartStaggersTasksByIndex(t *testing.T) {
	t.Setenv(config.ENV_MONITOR_STAGGER_MS, "100")

	var mu sync.Mutex
	firstDispatch := map[string]time.Time{}

	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) { return []types.Group{{ID: 1}}, nil },
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func([]int) ([]types.Device, error) {
				return []types.Device{{ID: 1, ConnectID: "conn-1"}}, nil
			},
		},
		Task: &db.TestMockTaskStore{
			AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
				mu.Lock()
				if _, seen := firstDispatch[monitorType]; !seen {
					firstDispatch[monitorType] = time.Now()
				}
				mu.Unlock()
				return types.Task{}, nil
			},
		},
	}

	s := New(store, &mockPublisher{})
	s.Tasks = []monitor.MonitoringTask{
		{Type: "a", Command: "true", Interval: time.Hour},
		{Type: "b", Command: "true", Interval: time.Hour},
		{Type: "c", Command: "true", Interval: time.Hour},
	}
	s.Start()
	defer s.Stop()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		_, a := firstDispatch["a"]
		_, b := firstDispatch["b"]
		_, c := firstDispatch["c"]
		mu.Unlock()
		if a && b && c {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if firstDispatch["a"].After(firstDispatch["b"]) || firstDispatch["b"].After(firstDispatch["c"]) {
		t.Fatalf("tasks must dispatch in index order, got %v", firstDispatch)
	}
	if d := firstDispatch["b"].Sub(firstDispatch["a"]); d < 50*time.Millisecond {
		t.Errorf("task b should dispatch ~100ms after a, got %v", d)
	}
	if d := firstDispatch["c"].Sub(firstDispatch["a"]); d < 150*time.Millisecond {
		t.Errorf("task c should dispatch ~200ms after a, got %v", d)
	}
}

// identityStore: device 1 has its model and MAC already, 2 has a model but
// no MAC yet, 3 has no model linked at all. The recorded dispatches are
// "<device id>|<command>".
func identityStore(dispatched *[]string, mu *sync.Mutex) *db.DataStore {
	model := "OWRT-Controller Test AP (DSA, 1 NIC)"
	return &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) { return []types.Group{{ID: 1}}, nil },
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func([]int) ([]types.Device, error) {
				return []types.Device{
					{ID: 1, ConnectID: "c1", Model: &model, MACAddress: "aa:bb:cc:dd:ee:ff"},
					{ID: 2, ConnectID: "c2", Model: &model},
					{ID: 3, ConnectID: "c3"},
				}, nil
			},
		},
		Task: &db.TestMockTaskStore{
			AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
				var p types.AgentTaskPayload
				_ = json.Unmarshal([]byte(payloadJSON), &p)
				mu.Lock()
				*dispatched = append(*dispatched, fmt.Sprintf("%d|%s", deviceID, p.Task))
				mu.Unlock()
				return types.Task{}, nil
			},
		},
	}
}

func macTask(t *testing.T) monitor.MonitoringTask {
	t.Helper()
	for _, task := range monitor.Tasks {
		if task.Type == monitor.TypeMACAddress {
			return task
		}
	}
	t.Fatalf("no mac-address task configured")
	return monitor.MonitoringTask{}
}

func TestDispatchOnlyMissingAsksJustTheDevicesWithoutAValue(t *testing.T) {
	var dispatched []string
	var mu sync.Mutex
	s := New(identityStore(&dispatched, &mu), &mockPublisher{})

	s.dispatch(macTask(t), true)

	want := "2|cat " + openwrt_models.DummyMACAddressFile
	if len(dispatched) != 1 || dispatched[0] != want {
		t.Errorf("expected only device 2 to be asked, with its model's command, got %v", dispatched)
	}
}

func TestDispatchToEveryDeviceStillSkipsUnlinkedOnes(t *testing.T) {
	var dispatched []string
	var mu sync.Mutex
	s := New(identityStore(&dispatched, &mu), &mockPublisher{})

	s.dispatch(macTask(t), false)

	if len(dispatched) != 2 {
		t.Fatalf("the daily refresh asks every device that has a model (1 and 2), not 3: got %v", dispatched)
	}
	for _, d := range dispatched {
		if strings.HasPrefix(d, "3|") {
			t.Errorf("a device without a linked model has no known MAC file and must be skipped: %v", dispatched)
		}
	}
}

func TestIdentityTaskAsksEveryoneOnceThenOnlyMissingDevices(t *testing.T) {
	var dispatched []string
	var mu sync.Mutex
	s := New(identityStore(&dispatched, &mu), &mockPublisher{})
	s.Tasks = []monitor.MonitoringTask{{
		Type: monitor.TypeMACAddress, CommandFor: macTask(t).CommandFor,
		Interval: 20 * time.Millisecond, Refresh: time.Hour,
		Missing: macTask(t).Missing,
	}}
	s.Start()
	time.Sleep(300 * time.Millisecond)
	s.Stop()

	mu.Lock()
	defer mu.Unlock()
	counts := map[string]int{}
	for _, d := range dispatched {
		counts[strings.SplitN(d, "|", 2)[0]]++
	}
	if counts["1"] != 1 {
		t.Errorf("device 1 already has its MAC: asked once at startup and not again until the refresh, got %d", counts["1"])
	}
	if counts["2"] < 3 {
		t.Errorf("device 2 has no MAC yet: asked at startup and every interval, got %d", counts["2"])
	}
	if counts["3"] != 0 {
		t.Errorf("device 3 has no model: never asked, got %d", counts["3"])
	}
}

func TestIdentityTaskRefreshAsksEveryoneAgain(t *testing.T) {
	var dispatched []string
	var mu sync.Mutex
	s := New(identityStore(&dispatched, &mu), &mockPublisher{})
	s.Tasks = []monitor.MonitoringTask{{
		Type: monitor.TypeMACAddress, CommandFor: macTask(t).CommandFor,
		Interval: time.Hour, Refresh: 30 * time.Millisecond,
		Missing: macTask(t).Missing,
	}}
	s.Start()
	time.Sleep(200 * time.Millisecond)
	s.Stop()

	mu.Lock()
	defer mu.Unlock()
	ones := 0
	for _, d := range dispatched {
		if strings.HasPrefix(d, "1|") {
			ones++
		}
	}
	if ones < 3 {
		t.Errorf("the refresh must re-ask a device that already has a value, device 1 was asked %d times", ones)
	}
}
