package settings

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

// maxAuthorizedKeys / maxAuthorizedKeyLen keep the rendered authorized_keys
// file small - an RSA-8192 key is about 1.4 KB.
const (
	maxAuthorizedKeys   = 100
	maxAuthorizedKeyLen = 4096
)

// authorizedKeyPattern accepts one public key in authorized_keys format: a key
// type dropbear knows, the base64 key and an optional comment. Key options
// (`command="..."`, `no-pty`, ...) are not accepted.
var authorizedKeyPattern = regexp.MustCompile(
	`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(256|384|521)|sk-ssh-ed25519@openssh\.com|sk-ecdsa-sha2-nistp256@openssh\.com) [A-Za-z0-9+/]+={0,3}( [^\x00-\x1f\x7f]*)?$`,
)

type SSHPutRequest struct {
	Enabled          *bool `json:"enabled"`
	Port             *int  `json:"port" validate:"omitempty,min=1,max=65535"`
	PasswordAuth     *bool `json:"password_auth"`
	RootPasswordAuth *bool `json:"root_password_auth"`

	// AuthorizedKeys nil (the JSON key omitted or null) means "inherit"; a
	// present-but-empty list means "manage the file, with no keys".
	AuthorizedKeys []string `json:"authorized_keys"`
}

// HandleDeviceSSHGet returns a group's own raw SSH-settings overrides - an
// all-nil object when it has none (see HandleDeviceSystemGet).
func HandleDeviceSSHGet(store *db.DataStore) http.HandlerFunc {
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

		ss, err := store.SSHSettings.GetSSHSettingsByGroup(id)
		if errors.Is(err, db.ErrNotFound) {
			ss = types.DeviceSSHSettings{GroupID: id}
		} else if err != nil {
			slog.Error("failed to get ssh settings", "group_id", id, "error", err)
			http.Error(w, "Failed to get settings", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ss)
	}
}

// HandleDeviceSSHPut is a full-replace, not a partial patch (see
// HandleDeviceSystemPut).
func HandleDeviceSSHPut(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		var req SSHPutRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if len(req.AuthorizedKeys) > maxAuthorizedKeys {
			http.Error(w, "Invalid request: too many authorized keys", http.StatusBadRequest)
			return
		}
		for _, k := range req.AuthorizedKeys {
			if len(k) > maxAuthorizedKeyLen || !authorizedKeyPattern.MatchString(k) {
				http.Error(w, "Invalid request: not a public key in authorized_keys format: "+truncateForError(k), http.StatusBadRequest)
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

		fields := types.DeviceSSHSettings{
			Enabled:          req.Enabled,
			Port:             req.Port,
			PasswordAuth:     req.PasswordAuth,
			RootPasswordAuth: req.RootPasswordAuth,
			AuthorizedKeys:   req.AuthorizedKeys,
		}

		ss, err := store.SSHSettings.UpsertSSHSettings(id, fields)
		if err != nil {
			slog.Error("failed to upsert ssh settings", "group_id", id, "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}
		slog.Info("group ssh settings updated", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(ss)
	}
}

// HandleDeviceSSHDelete clears every SSH-settings override for a group -
// idempotent (see HandleDeviceSystemDelete).
func HandleDeviceSSHDelete(store *db.DataStore) http.HandlerFunc {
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

		if err := store.SSHSettings.DeleteSSHSettings(id); err != nil {
			slog.Error("failed to delete ssh settings", "group_id", id, "error", err)
			http.Error(w, "Failed to clear settings", http.StatusInternalServerError)
			return
		}
		slog.Info("group ssh settings cleared", "group_id", id)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Settings cleared"})
	}
}

// truncateForError shortens a rejected value for the error message - a key
// is long, its start is what identifies it.
func truncateForError(s string) string {
	const max = 40
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "..."
	}
	return string(r)
}
