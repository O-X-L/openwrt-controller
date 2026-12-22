package task

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"controller/internal/config"
	"controller/internal/config/openwrt_models"
	"controller/internal/configtemplate"
	"controller/internal/db"
	"controller/internal/deviceconfig"
	"controller/internal/mqttservice"
	"controller/internal/types"
)

func supportedModel(t *testing.T) string {
	t.Helper()
	for _, m := range []string{"Ubiquiti UniFi AP Pro"} {
		if openwrt_models.IsSupported(m) {
			return m
		}
	}
	t.Skip("no known supported model string")
	return ""
}

func applyStore(t *testing.T, model *string) (*db.DataStore, *string) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				return types.Device{ID: id, ConnectID: "abc123", Name: "ap1", Model: model, MACAddress: "aa:bb:cc:dd:ee:ff"}, nil
			},
		},
		NetworkSettings:  &db.TestMockDeviceNetworkSettingsStore{},
		StaticIPs:        &db.TestMockDeviceStaticIPStore{},
		NetworkMACs:      &db.TestMockDeviceNetworkMACStore{},
		SystemSettings:   &db.TestMockDeviceSystemSettingsStore{},
		SSHSettings:      &db.TestMockDeviceSSHSettingsStore{},
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{},
	}
	var payload string
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(taskID string, deviceID int, kind, p, mt string) (types.Task, error) {
			payload = p
			return types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, Status: "queued"}, nil
		},
		SetTaskStatusFunc: func(taskID, status string) error { return nil },
	}
	return store, &payload
}

func doApply(store *db.DataStore, pub mqttservice.Publisher) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/apply_config", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleApplyConfig(store, pub)(rec, req)
	return rec
}

func TestHandleApplyConfigDispatchesRenderedFiles(t *testing.T) {
	m := supportedModel(t)
	store, payload := applyStore(t, &m)
	pub := &mockPublisher{}
	rec := doApply(store, pub)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var p types.AgentConfigPayload
	if err := json.Unmarshal([]byte(*payload), &p); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{deviceconfig.PathNetwork, deviceconfig.PathSystem, deviceconfig.PathWireless, deviceconfig.PathUsteer, deviceconfig.PathSSH} {
		if strings.TrimSpace(p.Files[path]) == "" {
			t.Errorf("expected rendered content for %s", path)
		}
	}
	if len(p.Apply) != 5 {
		t.Fatalf("expected 5 apply commands (system, network, wireless, dropbear, usteer), got %d: %v", len(p.Apply), p.Apply)
	}
	if !strings.Contains(p.Apply[0], types.APPLY_COMMANDS_SYSTEM[0]) || !strings.Contains(p.Apply[0], "/etc/config/system") || !strings.Contains(p.Apply[0], "-mmin -3") {
		t.Errorf("the system apply command must be guarded by /etc/config/system's mtime, got %q", p.Apply[0])
	}
	verify := strings.Join(p.Verify, "\n")
	if !strings.Contains(verify, "uci -q get controller-agent.main.server") || !strings.Contains(verify, "ping -c1 -W2") {
		t.Errorf("expected a ping of the agent's configured server, got %v", p.Verify)
	}
	if !strings.Contains(verify, "echo ok") {
		t.Errorf("the verify commands should print 'ok' on success, got %v", p.Verify)
	}
	if len(pub.calls) != 1 || pub.calls[0] != "abc123|config" {
		t.Errorf("unexpected publish calls %v", pub.calls)
	}
}

func TestHandleApplyConfigBakesExpectedWifiCountIntoVerify(t *testing.T) {
	m := "OWRT-Controller Test AP (DSA, 1 NIC)" // 2g + 5g radios, no 6g
	yes, no := true, false
	cases := []struct {
		name     string
		settings types.EffectiveDeviceWirelessSettings
		want     string
	}{
		{
			name: "per-wifi band flags and missing radios are excluded",
			settings: types.EffectiveDeviceWirelessSettings{
				CountryCode: "DE",
				WIFIs: []types.DeviceWirelessWIFISettings{
					{UID: "a", SSID: "office", NetworkUntagged: &yes},                        // 2g + 5g -> 2
					{UID: "b", SSID: "guest", NetworkUntagged: &yes, Wifi5G: &no},            // 2g only -> 1
					{UID: "c", SSID: "six", NetworkUntagged: &yes, Wifi2G: &no, Wifi5G: &no}, // 6g only, model has none -> 0
				},
			},
			want: "expected 3",
		},
		{
			name: "a globally-disabled radio is excluded",
			settings: types.EffectiveDeviceWirelessSettings{
				CountryCode:    "DE",
				Wifi2GDisabled: true,
				WIFIs: []types.DeviceWirelessWIFISettings{
					{UID: "a", SSID: "office", NetworkUntagged: &yes}, // 5g only -> 1
				},
			},
			want: "expected 1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, payload := applyStore(t, &m)
			store.WirelessSettings = &db.TestMockDeviceWirelessSettingsStore{
				ResolveEffectiveWirelessSettingsFunc: func(int) (types.EffectiveDeviceWirelessSettings, error) {
					return tc.settings, nil
				},
			}
			rec := doApply(store, &mockPublisher{})
			if rec.Code != http.StatusCreated {
				t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
			}
			var p types.AgentConfigPayload
			if err := json.Unmarshal([]byte(*payload), &p); err != nil {
				t.Fatal(err)
			}
			wifi := p.Verify[len(p.Verify)-1]
			if !strings.Contains(wifi, "find /etc/config/wireless -mmin -3") {
				t.Errorf("the wifi verify must be guarded by the wireless file's mtime, got %q", wifi)
			}
			if !strings.Contains(wifi, tc.want) {
				t.Errorf("expected %q, got %q", tc.want, wifi)
			}
		})
	}
}

func TestHandleApplyConfigRejectsUnmanagedDevice(t *testing.T) {
	store, _ := applyStore(t, nil)
	pub := &mockPublisher{}
	if rec := doApply(store, pub); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing should be published")
	}
}

func TestHandleApplyConfigRejectsMaclessDevice(t *testing.T) {
	m := supportedModel(t)
	store, _ := applyStore(t, &m)
	// a linked model but no MAC reported yet - the config would be rendered
	// without a pinned management MAC and could lose the DHCP lease
	store.Device = &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(id int) (types.Device, error) {
			return types.Device{ID: id, ConnectID: "abc123", Name: "ap1", Model: &m}, nil
		},
	}
	pub := &mockPublisher{}
	if rec := doApply(store, pub); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing should be published")
	}
}

func TestHandleApplyConfigRejectsUnsupportedModel(t *testing.T) {
	m := "no such model"
	store, _ := applyStore(t, &m)
	if rec := doApply(store, &mockPublisher{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleApplyConfigDeviceNotFound(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(int) (types.Device, error) { return types.Device{}, db.ErrNotFound },
	}}
	if rec := doApply(store, &mockPublisher{}); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleApplyConfigSettingsError(t *testing.T) {
	m := supportedModel(t)
	store, _ := applyStore(t, &m)
	store.NetworkSettings = &db.TestMockDeviceNetworkSettingsStore{
		ResolveEffectiveNetworkSettingsFunc: func(int) (types.EffectiveDeviceNetworkSettings, error) {
			return types.EffectiveDeviceNetworkSettings{}, errStoreFailure
		},
	}
	pub := &mockPublisher{}
	if rec := doApply(store, pub); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", rec.Code)
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing should be published")
	}
}

type offlinePublisher struct{ mockPublisher }

func (o *offlinePublisher) IsDeviceConnected(string) bool { return false }

func TestHandleApplyConfigRejectsOfflineDevice(t *testing.T) {
	m := supportedModel(t)
	store, _ := applyStore(t, &m)
	pub := &offlinePublisher{}
	if rec := doApply(store, pub); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", rec.Code)
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing should be published")
	}
}

func TestHandleApplyConfigRejectsActiveUpgrade(t *testing.T) {
	m := supportedModel(t)
	store, _ := applyStore(t, &m)
	store.Task = &db.TestMockTaskStore{
		HasActiveTaskOfKindFunc: func(deviceID int, kind string) (bool, error) {
			return kind == config.TASK_KIND_SYSTEM_UPGRADE, nil
		},
	}
	pub := &mockPublisher{}
	if rec := doApply(store, pub); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight upgrade, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while an upgrade is active, got %v", pub.calls)
	}
}

func TestHandleApplyConfigRejectsWifiOnAVLANThatWasDeleted(t *testing.T) {
	m := supportedModel(t)
	store, _ := applyStore(t, &m)
	gone := "ff"
	store.WirelessSettings = &db.TestMockDeviceWirelessSettingsStore{
		ResolveEffectiveWirelessSettingsFunc: func(int) (types.EffectiveDeviceWirelessSettings, error) {
			return types.EffectiveDeviceWirelessSettings{WIFIs: []types.DeviceWirelessWIFISettings{
				{UID: "w1", SSID: "guest", NetworkVLANUID: &gone},
			}}, nil
		},
	}
	pub := &mockPublisher{}
	rec := doApply(store, pub)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "guest") {
		t.Errorf("the message must name the offending wifi, got %q", rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published for a config that can't be rendered")
	}
}

func TestHandleApplyConfigSendsTheUsteerCommandLastAndTheRenderedUsteerFile(t *testing.T) {
	m := supportedModel(t)
	yes := true
	store, payload := applyStore(t, &m)
	store.WirelessSettings = &db.TestMockDeviceWirelessSettingsStore{
		ResolveEffectiveWirelessSettingsFunc: func(int) (types.EffectiveDeviceWirelessSettings, error) {
			return types.EffectiveDeviceWirelessSettings{
				CountryCode:             "DE",
				EffectiveUsteerSettings: types.EffectiveUsteerSettings{UsteerEnabled: true},
				WIFIs:                   []types.DeviceWirelessWIFISettings{{UID: "a", SSID: "x", NetworkUntagged: &yes}},
			}, nil
		},
	}
	if rec := doApply(store, &mockPublisher{}); rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var p types.AgentConfigPayload
	if err := json.Unmarshal([]byte(*payload), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Apply) != 5 ||
		!strings.Contains(p.Apply[4], "find /etc/config/usteer -mmin -3") ||
		!strings.Contains(p.Apply[4], "/etc/init.d/usteer enable && /etc/init.d/usteer restart") {
		t.Errorf("expected the usteer command last, got %v", p.Apply)
	}
	if !strings.Contains(p.Files[deviceconfig.PathUsteer], "config usteer") {
		t.Errorf("the usteer config must be rendered, got %q", p.Files[deviceconfig.PathUsteer])
	}
}

func TestUsteerApplyCommand(t *testing.T) {
	cmd := types.APPLY_COMMANDS_USTEER[0]
	for _, want := range []string{
		"grep -q '^config usteer' /etc/config/usteer",       // follows the file on the device, also during a rollback
		"sleep 30; apk update >/dev/null && apk add usteer", // wait for the restarted network, fresh indexes so the package can be found
		"/etc/init.d/usteer enable && /etc/init.d/usteer restart",
		"echo ok", // a successful apply prints ok for the WebUI
		"exit 1",  // an active usteer that cannot be installed fails the update
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("the usteer command lacks %q:\n%s", want, cmd)
		}
	}
	if strings.Contains(cmd, "limited") {
		t.Errorf("the usteer command no longer needs the limited() timeout wrapper:\n%s", cmd)
	}
	if strings.Contains(cmd, "stop") || strings.Contains(cmd, "disable") {
		t.Errorf("the usteer command must never stop or disable a service:\n%s", cmd)
	}
}

func TestRenderedUsteerStubNeverLooksActiveToTheApplyCommand(t *testing.T) {
	// the command tells active from inactive by a line starting with "config usteer"
	m, ok := openwrt_models.Lookup("OWRT-Controller Test AP (DSA, 1 NIC)")
	if !ok {
		t.Skip("dummy model missing")
	}
	stub, err := configtemplate.RenderUsteer(m, types.EffectiveDeviceWirelessSettings{}, "untagged")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(stub, "\n") {
		if strings.HasPrefix(line, "config usteer") {
			t.Errorf("the inactive stub must not contain a config usteer section: %q", line)
		}
	}
}
