package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-playground/validator/v10"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/mqttservice"
	tasks_mgmt "controller/internal/tasks/mgmt"
	"controller/internal/types"
)

const upgradeModel = "Ubiquiti UniFi AP Pro"

// writeImage writes a tiny fake image to disk and returns its path + sha256.
func writeImage(t *testing.T, content string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "img.bin")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write image: %v", err)
	}
	h := sha256.Sum256([]byte(content))
	return path, hex.EncodeToString(h[:])
}

func upgradeStore(t *testing.T, model *string, img types.FirmwareImage) (*db.DataStore, *string) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				return types.Device{ID: id, ConnectID: "abc123", Model: model}, nil
			},
		},
		FirmwareImage: &db.TestMockFirmwareImageStore{
			GetFirmwareImageByIDFunc: func(id int) (types.FirmwareImage, error) { return img, nil },
		},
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

func doUpgrade(store *db.DataStore, pub mqttservice.Publisher, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/upgrade", strings.NewReader(body))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleUpgrade(store, validator.New(), pub)(rec, req)
	return rec
}

func TestHandleUpgradeDispatchesWithDownloadToken(t *testing.T) {
	m := upgradeModel
	path, sum := writeImage(t, "fake-firmware")
	img := types.FirmwareImage{ID: 7, Model: m, Version: "25.12.6", SHA256: sum, SizeBytes: 13, FilePath: path}

	var createdToken string
	store, payload := upgradeStore(t, &m, img)
	store.FirmwareImage = &db.TestMockFirmwareImageStore{
		GetFirmwareImageByIDFunc: func(int) (types.FirmwareImage, error) { return img, nil },
		CreateFirmwareDownloadTokenFunc: func(token string, imageID, deviceID int, expiresAt time.Time) (types.FirmwareDownloadToken, error) {
			createdToken = token
			return types.FirmwareDownloadToken{Token: token}, nil
		},
	}
	pub := &mockPublisher{}
	rec := doUpgrade(store, pub, `{"image_id":7}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var p types.AgentSystemUpgradePayload
	if err := json.Unmarshal([]byte(*payload), &p); err != nil {
		t.Fatal(err)
	}
	if p.SHA256 != sum || p.TargetVersion != "25.12.6" || p.SizeBytes != 13 || !p.KeepConfig {
		t.Errorf("unexpected payload: %+v", p)
	}
	if createdToken == "" || !strings.Contains(p.URL, config.FIRMWARE_DOWNLOAD_URL_PATH+createdToken) {
		t.Errorf("expected the payload URL to embed the issued token, got %q (token %q)", p.URL, createdToken)
	}
	if len(pub.calls) != 1 || pub.calls[0] != "abc123|"+config.TASK_KIND_SYSTEM_UPGRADE {
		t.Errorf("unexpected publish calls %v", pub.calls)
	}
}

func TestHandleUpgradeRejectsUnmanagedDevice(t *testing.T) {
	path, sum := writeImage(t, "x")
	store, _ := upgradeStore(t, nil, types.FirmwareImage{ID: 7, Model: upgradeModel, SHA256: sum, FilePath: path})
	pub := &mockPublisher{}
	if rec := doUpgrade(store, pub, `{"image_id":7}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing should be published")
	}
}

func TestHandleUpgradeRejectsOfflineDevice(t *testing.T) {
	m := upgradeModel
	path, sum := writeImage(t, "x")
	store, _ := upgradeStore(t, &m, types.FirmwareImage{ID: 7, Model: m, SHA256: sum, FilePath: path})
	offline := &offlinePublisher{}
	if rec := doUpgrade(store, offline, `{"image_id":7}`); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 offline, got %d", rec.Code)
	}
}

func TestHandleUpgradeRejectsModelMismatch(t *testing.T) {
	m := upgradeModel
	path, sum := writeImage(t, "x")
	// Image registered for a different model.
	store, _ := upgradeStore(t, &m, types.FirmwareImage{ID: 7, Model: "some other model", SHA256: sum, FilePath: path})
	if rec := doUpgrade(store, &mockPublisher{}, `{"image_id":7}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleUpgradeRejectsActiveUpgrade(t *testing.T) {
	m := upgradeModel
	path, sum := writeImage(t, "x")
	store, _ := upgradeStore(t, &m, types.FirmwareImage{ID: 7, Model: m, SHA256: sum, FilePath: path})
	store.Task = &db.TestMockTaskStore{
		HasActiveTaskOfKindFunc: func(deviceID int, kind string) (bool, error) {
			return kind == config.TASK_KIND_SYSTEM_UPGRADE, nil
		},
	}
	if rec := doUpgrade(store, &mockPublisher{}, `{"image_id":7}`); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight upgrade, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleUpgradeRejectsActivePackageUpgrade(t *testing.T) {
	m := upgradeModel
	path, sum := writeImage(t, "x")
	store, _ := upgradeStore(t, &m, types.FirmwareImage{ID: 7, Model: m, SHA256: sum, FilePath: path})
	store.Task = &db.TestMockTaskStore{
		HasActiveTaskOfKindFunc: func(deviceID int, kind string) (bool, error) {
			return kind == config.TASK_KIND_PACKAGE_UPGRADE, nil
		},
	}
	if rec := doUpgrade(store, &mockPublisher{}, `{"image_id":7}`); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight package upgrade, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleUpgradeRejectsActiveReboot(t *testing.T) {
	m := upgradeModel
	path, sum := writeImage(t, "x")
	store, _ := upgradeStore(t, &m, types.FirmwareImage{ID: 7, Model: m, SHA256: sum, FilePath: path})
	rebootPayload, _ := json.Marshal(types.AgentTaskPayload{ID: "r", Task: tasks_mgmt.TASK_COMMAND_REBOOT})
	store.Task = &db.TestMockTaskStore{
		ListActiveTasksFunc: func(ids []int) ([]types.Task, error) {
			return []types.Task{{DeviceID: 1, Kind: config.TASK_KIND_GENERIC, PayloadJSON: string(rebootPayload)}}, nil
		},
	}
	if rec := doUpgrade(store, &mockPublisher{}, `{"image_id":7}`); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight reboot, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleUpgradeRejectsChecksumMismatch(t *testing.T) {
	m := upgradeModel
	path, _ := writeImage(t, "actual-content")
	// Stored sha256 does not match the file on disk -> refuse.
	store, _ := upgradeStore(t, &m, types.FirmwareImage{ID: 7, Model: m, SHA256: strings.Repeat("0", 64), FilePath: path})
	if rec := doUpgrade(store, &mockPublisher{}, `{"image_id":7}`); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
}
