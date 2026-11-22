package settings

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"controller/internal/db"
	"controller/internal/httputil"
)

// HandleGetResolved returns the fully-merged/effective settings of one
// kind for one target (a group or a device) - e.g.
// GET /api/settings/general/group/22. Useful for testing and the WebUI:
// unlike the raw per-group overrides (HandleGeneralGet), this is never null -
// every field is guaranteed a real value (an override somewhere in the
// target's ancestor chain, or the hardcoded fallback - see
// db.GeneralSettingsStore.ResolveEffectiveSettings).
//
// Four kinds exist today (general/network/system/wireless) - a plain
// switch, trivially extended when a further settings-kind is added later
// (Roadmap.md's B6).
func HandleGetResolved(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		kind := r.PathValue("kind")
		target := r.PathValue("target")
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid id", http.StatusBadRequest)
			return
		}

		var resolve func() (any, error)
		switch kind {
		case "general":
			resolve = func() (any, error) {
				if target == "group" {
					return store.GeneralSettings.ResolveEffectiveSettings(id)
				}
				return store.GeneralSettings.ResolveEffectiveSettingsForDevice(id)
			}
		case "network":
			resolve = func() (any, error) {
				if target == "group" {
					return store.NetworkSettings.ResolveEffectiveNetworkSettings(id)
				}
				return store.NetworkSettings.ResolveEffectiveNetworkSettingsForDevice(id)
			}
		case "system":
			resolve = func() (any, error) {
				if target == "group" {
					return store.SystemSettings.ResolveEffectiveSystemSettings(id)
				}
				return store.SystemSettings.ResolveEffectiveSystemSettingsForDevice(id)
			}
		case "ssh":
			resolve = func() (any, error) {
				if target == "group" {
					return store.SSHSettings.ResolveEffectiveSSHSettings(id)
				}
				return store.SSHSettings.ResolveEffectiveSSHSettingsForDevice(id)
			}
		case "wireless":
			resolve = func() (any, error) {
				if target == "group" {
					return store.WirelessSettings.ResolveEffectiveWirelessSettings(id)
				}
				return store.WirelessSettings.ResolveEffectiveWirelessSettingsForDevice(id)
			}
		default:
			http.Error(w, "Unknown settings kind", http.StatusBadRequest)
			return
		}

		var notFoundMsg string
		switch target {
		case "group":
			notFoundMsg = "Group not found"
		case "device":
			notFoundMsg = "Device not found"
		default:
			http.Error(w, "Unknown target type", http.StatusBadRequest)
			return
		}

		effective, err := resolve()
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, notFoundMsg, http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("failed to resolve settings", "kind", kind, "target", target, "id", id, "error", err)
			http.Error(w, "Failed to resolve settings", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(effective)
	}
}
