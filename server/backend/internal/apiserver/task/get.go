package task

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"controller/internal/db"
)

// HandleGet returns a single task by its task_id (the same ID used in the
// MQTT payload, not the DB row's numeric ID).
func HandleGet(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		taskID := r.PathValue("task_id")
		if taskID == "" {
			http.Error(w, "Invalid task id", http.StatusBadRequest)
			return
		}

		t, err := store.Task.GetTaskByTaskID(taskID)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Task not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("failed to get task", "task_id", taskID, "error", err)
			http.Error(w, "Failed to get task", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(t)
	}
}
