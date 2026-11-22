package settings

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleDeviceWirelessGetSynthesizesAllNilWhenNoOverridesExist(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id, ParentID: &testParentID}, nil },
		},
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{
			GetWirelessSettingsByGroupFunc: func(groupID int) (types.DeviceWirelessSettings, error) {
				return types.DeviceWirelessSettings{}, db.ErrNotFound
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/groups/3/settings/device_wireless", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessGet(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var ws types.DeviceWirelessSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &ws); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if ws.GroupID != 3 || ws.CountryCode != nil {
		t.Errorf("expected an all-nil synthesized object, got %+v", ws)
	}
}

// testParentID makes a mocked group a child: a group without a parent is the global one.
var testParentID = 1

func uidPtr(v string) *string { return &v }
func boolPtr(v bool) *bool    { return &v }

func TestHandleDeviceWirelessPutSuccessUntagged(t *testing.T) {
	var gotFields types.DeviceWirelessSettings
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id, ParentID: &testParentID}, nil },
		},
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{
			UpsertWirelessSettingsFunc: func(groupID int, fields types.DeviceWirelessSettings) (types.DeviceWirelessSettings, error) {
				gotFields = fields
				fields.GroupID = groupID
				return fields, nil
			},
		},
	}

	body, _ := json.Marshal(WirelessPutRequest{
		WIFIs: []WifiRequest{{UID: "a", SSID: "office", Key: "12345678", NetworkUntagged: boolPtr(true)}},
	})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_wireless", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(gotFields.WIFIs) != 1 || gotFields.WIFIs[0].SSID != "office" {
		t.Errorf("expected UpsertWirelessSettings called with 1 WIFI (office), got %+v", gotFields)
	}
}

func TestHandleDeviceWirelessPutRejectsMissingVLANReference(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id, ParentID: &testParentID}, nil },
		},
	}

	// NetworkUntagged not set (defaults to false) and no NetworkVLANUID -
	// must be rejected before ever consulting NetworkSettings.
	body, _ := json.Marshal(WirelessPutRequest{
		WIFIs: []WifiRequest{{UID: "a", SSID: "office"}},
	})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_wireless", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleDeviceWirelessPutRejectsVLANThatDoesNotExist(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id, ParentID: &testParentID}, nil },
		},
		NetworkSettings: &db.TestMockDeviceNetworkSettingsStore{
			ResolveEffectiveNetworkSettingsFunc: func(groupID int) (types.EffectiveDeviceNetworkSettings, error) {
				return types.EffectiveDeviceNetworkSettings{VLANs: []types.DeviceVLANSettings{{UID: "ab", VID: 10}}}, nil
			},
		},
	}

	body, _ := json.Marshal(WirelessPutRequest{
		WIFIs: []WifiRequest{{UID: "a", SSID: "office", Key: "12345678", NetworkVLANUID: uidPtr("b2")}},
	})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_wireless", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleDeviceWirelessPutAcceptsExistingVLANReference(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id, ParentID: &testParentID}, nil },
		},
		NetworkSettings: &db.TestMockDeviceNetworkSettingsStore{
			ResolveEffectiveNetworkSettingsFunc: func(groupID int) (types.EffectiveDeviceNetworkSettings, error) {
				return types.EffectiveDeviceNetworkSettings{VLANs: []types.DeviceVLANSettings{{UID: "ab", VID: 10}}}, nil
			},
		},
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{
			UpsertWirelessSettingsFunc: func(groupID int, fields types.DeviceWirelessSettings) (types.DeviceWirelessSettings, error) {
				return fields, nil
			},
		},
	}

	body, _ := json.Marshal(WirelessPutRequest{
		WIFIs: []WifiRequest{{UID: "a", SSID: "office", Key: "12345678", NetworkVLANUID: uidPtr("ab")}},
	})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_wireless", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleDeviceWirelessPutRejectsNonHexUID(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id, ParentID: &testParentID}, nil },
		},
	}

	// UID gets spliced directly into a UCI section name - see
	// WifiRequest.UID's doc comment.
	body, _ := json.Marshal(WirelessPutRequest{
		WIFIs: []WifiRequest{{UID: "guest-wifi", SSID: "office", Key: "12345678", NetworkUntagged: boolPtr(true)}},
	})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_wireless", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleDeviceWirelessPutUnknownGroupReturns404(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
		},
	}

	body, _ := json.Marshal(WirelessPutRequest{})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/99/settings/device_wireless", bytes.NewReader(body))
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleDeviceWirelessDeleteSuccess(t *testing.T) {
	deleted := -1
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id, ParentID: &testParentID}, nil },
		},
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{
			DeleteWirelessSettingsFunc: func(groupID int) error { deleted = groupID; return nil },
		},
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/3/settings/device_wireless", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessDelete(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if deleted != 3 {
		t.Errorf("expected DeleteWirelessSettings called with 3, got %d", deleted)
	}
}

func TestHandleDeviceWirelessPutInvalidID(t *testing.T) {
	store := &db.DataStore{}

	body, _ := json.Marshal(WirelessPutRequest{})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/abc/settings/device_wireless", bytes.NewReader(body))
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleDeviceWirelessPutRejectsNonHexVLANUID(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id, ParentID: &testParentID}, nil },
		},
	}
	body, _ := json.Marshal(WirelessPutRequest{
		WIFIs: []WifiRequest{{UID: "a", SSID: "office", Key: "12345678", NetworkVLANUID: uidPtr("guest-vlan")}},
	})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_wireless", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessPut(store, validator.New())(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func wirelessPut(t *testing.T, wifis []WifiRequest, mutate func(*WirelessPutRequest)) *httptest.ResponseRecorder {
	t.Helper()
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id, ParentID: &testParentID}, nil }},
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{
			UpsertWirelessSettingsFunc: func(groupID int, f types.DeviceWirelessSettings) (types.DeviceWirelessSettings, error) {
				return f, nil
			},
		},
	}
	reqBody := WirelessPutRequest{WIFIs: wifis}
	if mutate != nil {
		mutate(&reqBody)
	}
	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_wireless", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessPut(store, validator.New())(rec, req)
	return rec
}

func TestHandleDeviceWirelessPutKeyRules(t *testing.T) {
	yes := boolPtr(true)
	enc := func(s string) *string { return &s }
	for name, tc := range map[string]struct {
		wifi WifiRequest
		want int
	}{
		"default encryption needs a key":      {WifiRequest{UID: "a", SSID: "x", NetworkUntagged: yes}, http.StatusBadRequest},
		"short key":                           {WifiRequest{UID: "a", SSID: "x", Key: "1234567", NetworkUntagged: yes}, http.StatusBadRequest},
		"long key":                            {WifiRequest{UID: "a", SSID: "x", Key: strings.Repeat("k", 64), NetworkUntagged: yes}, http.StatusBadRequest},
		"8 characters are enough":             {WifiRequest{UID: "a", SSID: "x", Key: "12345678", NetworkUntagged: yes}, http.StatusOK},
		"an open network needs no key":        {WifiRequest{UID: "a", SSID: "x", Encryption: enc("none"), NetworkUntagged: yes}, http.StatusOK},
		"psk2 needs one":                      {WifiRequest{UID: "a", SSID: "x", Encryption: enc("psk2"), NetworkUntagged: yes}, http.StatusBadRequest},
		"psk3 is not an encryption":           {WifiRequest{UID: "a", SSID: "x", Key: "12345678", Encryption: enc("psk3"), NetworkUntagged: yes}, http.StatusBadRequest},
		"empty ssid":                          {WifiRequest{UID: "a", SSID: "", Key: "12345678", NetworkUntagged: yes}, http.StatusBadRequest},
		"ssid over 32 bytes":                  {WifiRequest{UID: "a", SSID: strings.Repeat("s", 33), Key: "12345678", NetworkUntagged: yes}, http.StatusBadRequest},
		"ssid with a line break":              {WifiRequest{UID: "a", SSID: "x\ny", Key: "12345678", NetworkUntagged: yes}, http.StatusBadRequest},
		"an apostrophe is a normal character": {WifiRequest{UID: "a", SSID: "Bob's WiFi", Key: "it's-12345678", NetworkUntagged: yes}, http.StatusOK},
	} {
		if rec := wirelessPut(t, []WifiRequest{tc.wifi}, nil); rec.Code != tc.want {
			t.Errorf("%s: expected %d, got %d: %s", name, tc.want, rec.Code, rec.Body.String())
		}
	}
}

func TestHandleDeviceWirelessPutRejectsDuplicateUIDs(t *testing.T) {
	yes := boolPtr(true)
	w := WifiRequest{UID: "a", SSID: "x", Key: "12345678", NetworkUntagged: yes}
	if rec := wirelessPut(t, []WifiRequest{w, w}, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for a repeated uid, got %d", rec.Code)
	}
}

func TestHandleDeviceWirelessPutRadioValidation(t *testing.T) {
	str := func(s string) *string { return &s }
	for name, tc := range map[string]struct {
		mutate func(*WirelessPutRequest)
		want   int
	}{
		"valid country":     {func(r *WirelessPutRequest) { r.CountryCode = str("DE") }, http.StatusOK},
		"lowercase country": {func(r *WirelessPutRequest) { r.CountryCode = str("de") }, http.StatusBadRequest},
		"three letters":     {func(r *WirelessPutRequest) { r.CountryCode = str("DEU") }, http.StatusBadRequest},
		"valid htmode":      {func(r *WirelessPutRequest) { r.Wifi5GHTMode = str("VHT80") }, http.StatusOK},
		"unknown htmode":    {func(r *WirelessPutRequest) { r.Wifi5GHTMode = str("VHT81") }, http.StatusBadRequest},
		"injected htmode":   {func(r *WirelessPutRequest) { r.Wifi2GHTMode = str("HT20'") }, http.StatusBadRequest},
	} {
		if rec := wirelessPut(t, nil, tc.mutate); rec.Code != tc.want {
			t.Errorf("%s: expected %d, got %d", name, tc.want, rec.Code)
		}
	}
}

func TestHandleDeviceWirelessGlobalGroupNeedsACountryCode(t *testing.T) {
	var stored *types.DeviceWirelessSettings
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil }}, // no parent = global
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{
			UpsertWirelessSettingsFunc: func(groupID int, f types.DeviceWirelessSettings) (types.DeviceWirelessSettings, error) {
				stored = &f
				return f, nil
			},
			DeleteWirelessSettingsFunc: func(int) error { t.Error("the global group's country code must not be cleared"); return nil },
		},
	}
	put := func(body string) int {
		req := httptest.NewRequest(http.MethodPut, "/api/groups/1/settings/device_wireless", strings.NewReader(body))
		req.SetPathValue("id", "1")
		rec := httptest.NewRecorder()
		HandleDeviceWirelessPut(store, validator.New())(rec, req)
		return rec.Code
	}
	for name, body := range map[string]string{
		"inherited (null)": `{"country_code":null}`,
		"missing":          `{}`,
		"empty":            `{"country_code":""}`,
	} {
		if code := put(body); code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d", name, code)
		}
	}
	if stored != nil {
		t.Errorf("nothing may be stored without a country code: %+v", stored)
	}
	if code := put(`{"country_code":"DE"}`); code != http.StatusOK || stored == nil {
		t.Errorf("a country code must be accepted, got %d", code)
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/1/settings/device_wireless", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessDelete(store)(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("clearing the global group's wireless settings: expected 400, got %d", rec.Code)
	}
}

func TestHandleDeviceWirelessPutUsteerValidationAndPassThrough(t *testing.T) {
	n := func(v int) *int { return &v }
	for name, tc := range map[string]struct {
		mutate func(*WirelessPutRequest)
		want   int
	}{
		"typical values":        {func(r *WirelessPutRequest) { r.UsteerRoamScanSNR = n(-65); r.UsteerSignalDiffThreshold = n(8) }, http.StatusOK},
		"zero switches one off": {func(r *WirelessPutRequest) { r.UsteerLoadBalancingThreshold = n(0) }, http.StatusOK},
		"threshold over 100":    {func(r *WirelessPutRequest) { r.UsteerBandSteeringThreshold = n(101) }, http.StatusBadRequest},
		"negative threshold":    {func(r *WirelessPutRequest) { r.UsteerLoadBalancingThreshold = n(-1) }, http.StatusBadRequest},
		"signal below -120":     {func(r *WirelessPutRequest) { r.UsteerRoamTriggerSNR = n(-121) }, http.StatusBadRequest},
		"signal above 100":      {func(r *WirelessPutRequest) { r.UsteerRoamScanSNR = n(101) }, http.StatusBadRequest},
		"negative signal diff":  {func(r *WirelessPutRequest) { r.UsteerSignalDiffThreshold = n(-5) }, http.StatusBadRequest},
	} {
		if rec := wirelessPut(t, nil, tc.mutate); rec.Code != tc.want {
			t.Errorf("%s: expected %d, got %d", name, tc.want, rec.Code)
		}
	}

	// every field reaches the store
	var got types.DeviceWirelessSettings
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id, ParentID: &testParentID}, nil }},
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{
			UpsertWirelessSettingsFunc: func(_ int, f types.DeviceWirelessSettings) (types.DeviceWirelessSettings, error) {
				got = f
				return f, nil
			},
		},
	}
	body := `{"usteer_enabled":true,"usteer_load_balancing_threshold":11,"usteer_band_steering_threshold":16,"usteer_roam_scan_snr":-66,"usteer_roam_trigger_snr":-76,"usteer_signal_diff_threshold":9,` +
		`"wifis":[{"uid":"a","ssid":"x","key":"12345678","network_untagged":true,"usteer":false}]}`
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_wireless", strings.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceWirelessPut(store, validator.New())(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if got.UsteerEnabled == nil || !*got.UsteerEnabled || *got.UsteerLoadBalancingThreshold != 11 || *got.UsteerBandSteeringThreshold != 16 ||
		*got.UsteerRoamScanSNR != -66 || *got.UsteerRoamTriggerSNR != -76 || *got.UsteerSignalDiffThreshold != 9 {
		t.Errorf("usteer settings not passed on: %+v", got.UsteerSettings)
	}
	if len(got.WIFIs) != 1 || got.WIFIs[0].Usteer == nil || *got.WIFIs[0].Usteer {
		t.Errorf("the per-network usteer flag not passed on: %+v", got.WIFIs)
	}
}
