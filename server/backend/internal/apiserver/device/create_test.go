package device

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/pki"
	"controller/internal/types"
)

func testCA(t *testing.T) *pki.CA {
	t.Helper()
	dir := t.TempDir()
	ca, err := pki.GenerateCA(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatalf("unexpected error creating CA: %v", err)
	}
	return ca
}

// defaultGroupStore returns a TestMockGroupStore whose GetDefaultGroup
// resolves to a fixed group - the stand-in for the auto-created "default"
// group in every test that doesn't care about group assignment itself.
func defaultGroupStore() *db.TestMockGroupStore {
	return &db.TestMockGroupStore{
		GetDefaultGroupFunc: func() (types.Group, error) {
			return types.Group{ID: 2, PrettyName: "Default", IsDefault: true}, nil
		},
	}
}

// defaultGlobalSystemSettingsStore returns a TestMockGlobalSystemSettingsStore
// with fixed, valid resolved settings - the stand-in for
// db.GlobalSystemSettingsStore.ResolveEffectiveGlobalSystemSettings in
// every test whose handler reaches onboarding.BuildOnboardingCommand.
func defaultGlobalSystemSettingsStore() *db.TestMockGlobalSystemSettingsStore {
	return &db.TestMockGlobalSystemSettingsStore{
		ResolveEffectiveGlobalSystemSettingsFunc: func() (types.EffectiveGlobalSystemSettings, error) {
			return types.EffectiveGlobalSystemSettings{
				DeviceOnboardingPassphrase: "test-passphrase",
				DeviceControllerEndpoint:   "test.openwrt.internal",
				DeviceControllerPort:       8883,
			}, nil
		},
	}
}

func TestHandleCreateSuccess(t *testing.T) {
	mockStore := &db.TestMockDeviceStore{
		AddDeviceFunc: func(name, connectID, connectKeyHash string, groupID int) (types.Device, error) {
			if name != "router-1" {
				t.Errorf("unexpected name passed to store: %q", name)
			}
			if groupID != 2 {
				t.Errorf("expected the default group's ID (2), got %d", groupID)
			}
			return types.Device{ID: 1, Name: name, ConnectID: connectID, GroupID: groupID}, nil
		},
	}
	store := &db.DataStore{Device: mockStore, Group: defaultGroupStore(), GlobalSystemSettings: defaultGlobalSystemSettingsStore()}
	clientCertDir := t.TempDir()
	handler := HandleCreate(store, validator.New(), testCA(t), clientCertDir, "root-ca-pem")

	body, _ := json.Marshal(CreateRequest{Name: "router-1"})
	req := httptest.NewRequest(http.MethodPost, "/api/devices", bytes.NewReader(body))
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		types.DeviceOnboarding
		OnboardingCommand string `json:"onboarding_command"`
		RepoURLSet        bool   `json:"repo_url_set"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Device.Name != "router-1" {
		t.Errorf("unexpected device name in response: %+v", resp.Device)
	}
	if resp.ConnectKey == "" {
		t.Errorf("expected connect_key to be returned on creation")
	}
	if resp.ClientCert == "" || resp.ClientKey == "" || resp.CACertPEM == "" {
		t.Errorf("expected cert material to be returned on creation")
	}
	if resp.CACertPEM != "root-ca-pem" {
		t.Errorf("expected the root CA cert (not the sub-CA's) to be embedded, got %q", resp.CACertPEM)
	}
	if !strings.Contains(resp.OnboardingCommand, "setup.sh") {
		t.Errorf("expected onboarding command to fetch and run the hosted setup script, got: %s", resp.OnboardingCommand)
	}
	if resp.RepoURLSet {
		t.Errorf("expected repo_url_set=false when OWC_REPO_URL is not set")
	}

	if _, err := os.Stat(filepath.Join(clientCertDir, "clients", resp.Device.ConnectID+".crt")); err != nil {
		t.Errorf("expected client cert to be written to %s: %v", clientCertDir, err)
	}
}

func TestHandleCreateReportsRepoURLSet(t *testing.T) {
	t.Setenv(config.ENV_REPO_URL, "https://repo.example.org:8444")
	mockStore := &db.TestMockDeviceStore{
		AddDeviceFunc: func(name, connectID, connectKeyHash string, groupID int) (types.Device, error) {
			return types.Device{ID: 1, Name: name, ConnectID: connectID, GroupID: groupID}, nil
		},
	}
	store := &db.DataStore{Device: mockStore, Group: defaultGroupStore(), GlobalSystemSettings: defaultGlobalSystemSettingsStore()}
	handler := HandleCreate(store, validator.New(), testCA(t), t.TempDir(), "root-ca-pem")

	body, _ := json.Marshal(CreateRequest{Name: "router-1"})
	req := httptest.NewRequest(http.MethodPost, "/api/devices", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rec.Code)
	}
	var resp struct {
		RepoURLSet bool `json:"repo_url_set"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !resp.RepoURLSet {
		t.Errorf("expected repo_url_set=true when OWC_REPO_URL is set")
	}
}

func TestHandleCreateRejectsMissingName(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}, Group: defaultGroupStore()}
	handler := HandleCreate(store, validator.New(), testCA(t), t.TempDir(), "root-ca-pem")

	req := httptest.NewRequest(http.MethodPost, "/api/devices", bytes.NewReader([]byte(`{}`)))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleCreateRejectsWhitespaceOnlyName(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}, Group: defaultGroupStore()}
	handler := HandleCreate(store, validator.New(), testCA(t), t.TempDir(), "root-ca-pem")

	req := httptest.NewRequest(http.MethodPost, "/api/devices", bytes.NewReader([]byte(`{"name":"   "}`)))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleCreateTrimsName(t *testing.T) {
	mockStore := &db.TestMockDeviceStore{
		AddDeviceFunc: func(name, connectID, connectKeyHash string, groupID int) (types.Device, error) {
			if name != "router-1" {
				t.Errorf("expected a trimmed name passed to store, got %q", name)
			}
			return types.Device{ID: 1, Name: name, ConnectID: connectID, GroupID: groupID}, nil
		},
	}
	store := &db.DataStore{Device: mockStore, Group: defaultGroupStore(), GlobalSystemSettings: defaultGlobalSystemSettingsStore()}
	handler := HandleCreate(store, validator.New(), testCA(t), t.TempDir(), "root-ca-pem")

	body, _ := json.Marshal(CreateRequest{Name: "  router-1  "})
	req := httptest.NewRequest(http.MethodPost, "/api/devices", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleCreateRejectsMalformedJSON(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}, Group: defaultGroupStore()}
	handler := HandleCreate(store, validator.New(), testCA(t), t.TempDir(), "root-ca-pem")

	req := httptest.NewRequest(http.MethodPost, "/api/devices", bytes.NewReader([]byte(`not-json`)))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleCreateStoreErrorReturns500(t *testing.T) {
	mockStore := &db.TestMockDeviceStore{
		AddDeviceFunc: func(name, connectID, connectKeyHash string, groupID int) (types.Device, error) {
			return types.Device{}, errStoreFailure
		},
	}
	store := &db.DataStore{Device: mockStore, Group: defaultGroupStore()}
	handler := HandleCreate(store, validator.New(), testCA(t), t.TempDir(), "root-ca-pem")

	body, _ := json.Marshal(CreateRequest{Name: "router-1"})
	req := httptest.NewRequest(http.MethodPost, "/api/devices", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

func TestHandleCreateWithExplicitGroupID(t *testing.T) {
	requestedGroupID := 7
	mockStore := &db.TestMockDeviceStore{
		AddDeviceFunc: func(name, connectID, connectKeyHash string, groupID int) (types.Device, error) {
			if groupID != requestedGroupID {
				t.Errorf("expected the requested group ID (%d), got %d", requestedGroupID, groupID)
			}
			return types.Device{ID: 1, Name: name, ConnectID: connectID, GroupID: groupID}, nil
		},
	}
	groupStore := &db.TestMockGroupStore{
		GetGroupByIDFunc: func(id int) (types.Group, error) {
			if id != requestedGroupID {
				t.Errorf("unexpected group id looked up: %d", id)
			}
			return types.Group{ID: id, PrettyName: "Some Group"}, nil
		},
	}
	store := &db.DataStore{Device: mockStore, Group: groupStore, GlobalSystemSettings: defaultGlobalSystemSettingsStore()}
	handler := HandleCreate(store, validator.New(), testCA(t), t.TempDir(), "root-ca-pem")

	body, _ := json.Marshal(CreateRequest{Name: "router-1", GroupID: &requestedGroupID})
	req := httptest.NewRequest(http.MethodPost, "/api/devices", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleCreateRejectsUnknownGroupID(t *testing.T) {
	unknownGroupID := 99
	groupStore := &db.TestMockGroupStore{
		GetGroupByIDFunc: func(id int) (types.Group, error) {
			return types.Group{}, db.ErrNotFound
		},
	}
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}, Group: groupStore}
	handler := HandleCreate(store, validator.New(), testCA(t), t.TempDir(), "root-ca-pem")

	body, _ := json.Marshal(CreateRequest{Name: "router-1", GroupID: &unknownGroupID})
	req := httptest.NewRequest(http.MethodPost, "/api/devices", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
