package settings

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

type SystemPutRequest struct {
	Timezone            *string `json:"timezone"`
	TimezoneName        *string `json:"timezone_name"`
	URandomSeedFile     *string `json:"urandom_seed_file"`
	RequireConsoleLogin *bool   `json:"require_console_login"`

	SyslogForwarding     *bool   `json:"syslog_forwarding"`
	SyslogProtocol       *string `json:"syslog_protocol" validate:"omitempty,oneof=udp tcp"`
	SyslogServerIP       *string `json:"syslog_server_ip" validate:"omitempty,ip|hostname_rfc1123"`
	SyslogServerPort     *int    `json:"syslog_server_port" validate:"omitempty,min=1,max=65535"`
	SyslogPrefix         *string `json:"syslog_prefix"`
	SyslogTCPTrailerNull *bool   `json:"syslog_tcp_trailer_null"`

	LogLevelKernel *int `json:"log_level_kernel" validate:"omitempty,min=1,max=8"`
	LogLevelCron   *int `json:"log_level_cron" validate:"omitempty,min=4,max=9"`

	// Timeservers nil (the JSON key omitted) means "inherit"; a
	// present-but-empty "timeservers": [] means "none here, don't inherit
	// any either." See db.DeviceSystemSettingsStore.UpsertSystemSettings.
	Timeservers []string `json:"timeservers" validate:"omitempty,dive,hostname_rfc1123"`
}

// HandleDeviceSystemGet returns a group's own raw system-settings overrides -
// see settings.HandleGeneralGet's doc comment for why a group with none yet gets
// a synthesized all-nil object instead of a 404.
func HandleDeviceSystemGet(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		if _, err := store.Group.GetGroupByID(id); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to get group", "group_id", id, "error", err)
			http.Error(w, "Failed to get settings", http.StatusInternalServerError)
			return
		}

		ss, err := store.SystemSettings.GetSystemSettingsByGroup(id)
		if errors.Is(err, db.ErrNotFound) {
			ss = types.DeviceSystemSettings{GroupID: id}
		} else if err != nil {
			slog.Error("failed to get system settings", "group_id", id, "error", err)
			http.Error(w, "Failed to get settings", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ss)
	}
}

// HandleDeviceSystemPut is a full-replace, not a partial patch - see
// settings.HandleGeneralPut's doc comment for the convention this follows.
func HandleDeviceSystemPut(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		var req SystemPutRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		for _, text := range []*string{req.Timezone, req.TimezoneName, req.URandomSeedFile, req.SyslogPrefix} {
			if text != nil && hasControlChars(*text) {
				http.Error(w, "Invalid request: text values must not contain control characters", http.StatusBadRequest)
				return
			}
		}

		if _, err := store.Group.GetGroupByID(id); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to get group", "group_id", id, "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}

		fields := types.DeviceSystemSettings{
			Timezone:             req.Timezone,
			TimezoneName:         req.TimezoneName,
			URandomSeedFile:      req.URandomSeedFile,
			RequireConsoleLogin:  req.RequireConsoleLogin,
			SyslogForwarding:     req.SyslogForwarding,
			SyslogProtocol:       req.SyslogProtocol,
			SyslogServerIP:       req.SyslogServerIP,
			SyslogServerPort:     req.SyslogServerPort,
			SyslogPrefix:         req.SyslogPrefix,
			SyslogTCPTrailerNull: req.SyslogTCPTrailerNull,
			LogLevelKernel:       req.LogLevelKernel,
			LogLevelCron:         req.LogLevelCron,
			Timeservers:          req.Timeservers,
		}

		ss, err := store.SystemSettings.UpsertSystemSettings(id, fields)
		if err != nil {
			slog.Error("failed to upsert system settings", "group_id", id, "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}
		slog.Info("group system settings updated", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ss)
	}
}

// HandleDeviceSystemDelete clears every system-settings override for a group -
// idempotent, see settings.HandleGeneralDelete's doc comment for why.
func HandleDeviceSystemDelete(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		if _, err := store.Group.GetGroupByID(id); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to get group", "group_id", id, "error", err)
			http.Error(w, "Failed to clear settings", http.StatusInternalServerError)
			return
		}

		if err := store.SystemSettings.DeleteSystemSettings(id); err != nil {
			slog.Error("failed to delete system settings", "group_id", id, "error", err)
			http.Error(w, "Failed to clear settings", http.StatusInternalServerError)
			return
		}
		slog.Info("group system settings cleared", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Settings cleared"})
	}
}
