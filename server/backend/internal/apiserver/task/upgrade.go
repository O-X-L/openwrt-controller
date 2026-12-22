package task

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-playground/validator/v10"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/firmwareimage"
	"controller/internal/httputil"
	"controller/internal/mqttservice"
	"controller/internal/types"
	"controller/internal/util"
)

// HandleUpgrade dispatches a handle_system_upgrade message: flashes a cached
// firmware image onto a device. The image is re-verified against its stored
// sha256 before dispatch, and the device is handed a single-use download token
// to fetch it from the controller.
func HandleUpgrade(store *db.DataStore, v *validator.Validate, publisher mqttservice.Publisher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deviceID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}

		var req types.SystemUpgradeRequest
		if err = json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err = v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		d, err := store.Device.GetDeviceByID(deviceID)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("failed to load device", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to dispatch upgrade", http.StatusInternalServerError)
			return
		}
		if d.Model == nil {
			http.Error(w, "Device has no hardware model linked - upgrades are unavailable until it reports a supported model", http.StatusBadRequest)
			return
		}
		if !publisher.IsDeviceConnected(d.ConnectID) {
			http.Error(w, "Device is offline - the upgrade would be lost", http.StatusConflict)
			return
		}

		// Refuse a second upgrade while one is already in flight (queued through
		// "upgrading") - the agent only accepts one at a time anyway.
		active, err := store.Task.HasActiveTaskOfKind(deviceID, config.TASK_KIND_SYSTEM_UPGRADE)
		if err != nil {
			slog.Error("failed to check for an active upgrade", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to dispatch upgrade", http.StatusInternalServerError)
			return
		}
		if active {
			http.Error(w, "A firmware upgrade is already in progress for this device", http.StatusConflict)
			return
		}

		img, err := store.FirmwareImage.GetFirmwareImageByID(req.ImageID)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Firmware image not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("failed to load firmware image", "image_id", req.ImageID, "error", err)
			http.Error(w, "Failed to dispatch upgrade", http.StatusInternalServerError)
			return
		}
		if img.Model != *d.Model {
			http.Error(w, "Firmware image is for a different hardware model", http.StatusBadRequest)
			return
		}

		// Re-verify the cached file against the stored checksum before pushing it.
		sum, err := firmwareimage.FileSHA256(img.FilePath)
		if err != nil || sum != img.SHA256 {
			slog.Error("firmware image failed re-verification", "image_id", img.ID, "error", err)
			http.Error(w, "Cached firmware image failed verification - re-fetch it", http.StatusConflict)
			return
		}

		// Single-use, short-lived download token for the device.
		token := util.GenerateToken(32)
		if _, err := store.FirmwareImage.CreateFirmwareDownloadToken(token, img.ID, deviceID, time.Now().Add(config.FirmwareDownloadTokenTTL)); err != nil {
			slog.Error("failed to issue firmware download token", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to dispatch upgrade", http.StatusInternalServerError)
			return
		}

		taskID := util.GenerateHexID(8)
		payload := types.AgentSystemUpgradePayload{
			ID:            taskID,
			URL:           config.GetDeviceFirmwareDownloadBaseURL() + config.FIRMWARE_DOWNLOAD_URL_PATH + token,
			SHA256:        img.SHA256,
			SizeBytes:     img.SizeBytes,
			TargetVersion: img.Version,
			KeepConfig:    true,
		}
		payloadJSON, err := json.Marshal(payload)
		if err != nil {
			http.Error(w, "Failed to build task", http.StatusInternalServerError)
			return
		}

		respondWithDispatch(w, store, publisher, deviceID, config.TASK_KIND_SYSTEM_UPGRADE, taskID, string(payloadJSON), true)
	}
}
