// Package firmware_image serves the controller-side firmware-image cache:
// list/available/fetch/upload/delete of cached images, plus the tokenized
// device-facing download endpoint.
package firmware_image

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-playground/validator/v10"

	"controller/internal/config"
	"controller/internal/config/openwrt_models"
	"controller/internal/db"
	"controller/internal/firmware"
	"controller/internal/firmwareimage"
	"controller/internal/httputil"
	"controller/internal/types"
)

const (
	// maxUploadBytes bounds an uploaded image (multipart).
	maxUploadBytes = 128 << 20
)

// HandleList serves GET /api/firmware-images: every cached image.
func HandleList(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		imgs, err := store.FirmwareImage.ListFirmwareImages()
		if err != nil {
			slog.Error("failed to list firmware images", "error", err)
			http.Error(w, "Failed to list firmware images", http.StatusInternalServerError)
			return
		}
		writeJSON(w, imgs)
	}
}

// AvailableResponse is what the selection UI renders: the latest-stable
// release for the model plus every image already cached for it.
type AvailableResponse struct {
	Model        string                `json:"model"`
	LatestStable string                `json:"latest_stable"`
	Images       []types.FirmwareImage `json:"images"`
}

// HandleAvailable serves GET /api/firmware-images/available/{model}.
func HandleAvailable(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		model := r.PathValue("model")
		imgs, err := store.FirmwareImage.ListFirmwareImagesByModel(model)
		if err != nil {
			slog.Error("failed to list firmware images by model", "model", model, "error", err)
			http.Error(w, "Failed to list firmware images", http.StatusInternalServerError)
			return
		}
		writeJSON(w, AvailableResponse{Model: model, LatestStable: firmware.LatestStable(), Images: imgs})
	}
}

type fetchRequest struct {
	Model   string `json:"model" validate:"required"`
	Version string `json:"version" validate:"required"`
}

// HandleFetch serves POST /api/firmware-images/fetch: resolve the official
// sysupgrade image for a model+version, download it, verify its sha256 and
// cache it.
func HandleFetch(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req fetchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		model, ok := openwrt_models.Lookup(req.Model)
		if !ok {
			http.Error(w, "Unknown hardware model", http.StatusBadRequest)
			return
		}

		// Refuse a redundant re-fetch: the official image for a model+version is
		// immutable, so caching it twice would only re-download identical bytes.
		// A custom upload with the same model+version must not block a fetch, so
		// the check only considers official (firmware-selector) images.
		if _, err := store.FirmwareImage.GetFirmwareImageByModelVersionSource(req.Model, req.Version, types.FirmwareSourceFirmwareSelector); err == nil {
			http.Error(w, "This firmware version is already cached for the model", http.StatusConflict)
			return
		} else if !errors.Is(err, db.ErrNotFound) {
			slog.Error("failed to check for an existing firmware image", "model", req.Model, "version", req.Version, "error", err)
			http.Error(w, "Failed to fetch firmware image", http.StatusInternalServerError)
			return
		}

		client := httputil.NewClient()
		resolved, err := firmwareimage.Resolve(r.Context(), client, firmwareimage.DefaultBaseURL, req.Version, model)
		if err != nil {
			slog.Error("failed to resolve firmware image", "model", req.Model, "version", req.Version, "error", err)
			http.Error(w, "Failed to resolve firmware image: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}

		path, size, err := firmwareimage.Download(r.Context(), client, resolved.URL, resolved.SHA256, config.GetFirmwareDir())
		if err != nil {
			slog.Error("failed to download firmware image", "model", req.Model, "version", req.Version, "error", err)
			http.Error(w, "Failed to download firmware image: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}

		img, err := store.FirmwareImage.CreateFirmwareImage(types.FirmwareImage{
			Model:     req.Model,
			Version:   req.Version,
			Source:    types.FirmwareSourceFirmwareSelector,
			SourceURL: resolved.URL,
			SHA256:    resolved.SHA256,
			SizeBytes: size,
			FilePath:  path,
			CachedAt:  time.Now().UTC(),
		})
		if err != nil {
			slog.Error("failed to store firmware image", "model", req.Model, "version", req.Version, "error", err)
			http.Error(w, "Failed to store firmware image", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(img)
	}
}

// HandleUpload serves POST /api/firmware-images/upload: cache a custom image.
// The multipart form carries "model" and "version" fields, the file under
// "file", and an optional "comment" note. The sha256 is computed and trusted
// from the upload.
func HandleUpload(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
		if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
			http.Error(w, "Invalid upload", http.StatusBadRequest)
			return
		}
		model := r.FormValue("model")
		version := r.FormValue("version")
		comment := r.FormValue("comment")
		if model == "" || version == "" {
			http.Error(w, "model and version are required", http.StatusBadRequest)
			return
		}
		if _, ok := openwrt_models.Lookup(model); !ok {
			http.Error(w, "Unknown hardware model", http.StatusBadRequest)
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "Missing firmware file", http.StatusBadRequest)
			return
		}
		defer file.Close()

		path, size, sum, err := firmwareimage.Save(file, config.GetFirmwareDir())
		if err != nil {
			slog.Error("failed to store uploaded firmware image", "model", model, "error", err)
			http.Error(w, "Failed to store firmware image", http.StatusInternalServerError)
			return
		}

		img, err := store.FirmwareImage.CreateFirmwareImage(types.FirmwareImage{
			Model:     model,
			Version:   version,
			Source:    types.FirmwareSourceUploaded,
			Comment:   comment,
			SHA256:    sum,
			SizeBytes: size,
			FilePath:  path,
			CachedAt:  time.Now().UTC(),
		})
		if err != nil {
			slog.Error("failed to store firmware image", "model", model, "error", err)
			http.Error(w, "Failed to store firmware image", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(img)
	}
}

// HandleDelete serves DELETE /api/firmware-images/{id}: remove a cached image
// (file + row).
func HandleDelete(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid image id", http.StatusBadRequest)
			return
		}

		img, err := store.FirmwareImage.GetFirmwareImageByID(id)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Firmware image not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("failed to load firmware image", "id", id, "error", err)
			http.Error(w, "Failed to delete firmware image", http.StatusInternalServerError)
			return
		}

		if err := store.FirmwareImage.DeleteFirmwareImage(id); err != nil {
			slog.Error("failed to delete firmware image", "id", id, "error", err)
			http.Error(w, "Failed to delete firmware image", http.StatusInternalServerError)
			return
		}
		if img.FilePath != "" {
			if err := os.Remove(img.FilePath); err != nil && !os.IsNotExist(err) {
				// The row is gone; a lingering file is harmless (content-addressed).
				slog.Warn("failed to remove firmware image file", "path", img.FilePath, "error", err)
			}
		}

		writeJSON(w, types.MessageResponse{Message: "Firmware image deleted"})
	}
}

// HandleDownload serves GET /fwdl/{token}: the device-facing
// download, authenticated only by the single-use token issued at dispatch time.
// Served exclusively on the dedicated firmware listener (apiserver.ServeFirmwareDownload),
// never on the admin API/WebUI.
func HandleDownload(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := r.PathValue("token")
		tok, err := store.FirmwareImage.GetFirmwareDownloadToken(token)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("failed to load download token", "error", err)
			http.Error(w, "Failed to serve firmware image", http.StatusInternalServerError)
			return
		}
		if time.Now().After(tok.ExpiresAt) {
			http.Error(w, "Download token expired", http.StatusGone)
			return
		}

		img, err := store.FirmwareImage.GetFirmwareImageByID(tok.FirmwareImageID)
		if err != nil {
			slog.Error("failed to load firmware image for token", "token", token, "error", err)
			http.Error(w, "Firmware image not found", http.StatusNotFound)
			return
		}

		// Deleting the token is the atomic single-use claim: exactly one request
		// can delete it, so a second request finds nothing and is refused.
		if err := store.FirmwareImage.DeleteFirmwareDownloadToken(token); err != nil {
			http.Error(w, "Download token not found", http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="firmware.bin"`)
		http.ServeFile(w, r, img.FilePath)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
