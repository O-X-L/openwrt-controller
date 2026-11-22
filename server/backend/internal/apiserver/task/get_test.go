package task

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleGetFound(t *testing.T) {
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
			if taskID != "t1" {
				t.Errorf("unexpected taskID: %s", taskID)
			}
			return types.Task{TaskID: "t1", Status: config.TASK_STATUS_FINISHED}, nil
		},
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/tasks/t1", nil)
	req.SetPathValue("task_id", "t1")
	rec := httptest.NewRecorder()
	HandleGet(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var tk types.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &tk); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if tk.TaskID != "t1" || tk.Status != config.TASK_STATUS_FINISHED {
		t.Errorf("unexpected task: %+v", tk)
	}
}

func TestHandleGetNotFound(t *testing.T) {
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) { return types.Task{}, db.ErrNotFound },
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/tasks/missing", nil)
	req.SetPathValue("task_id", "missing")
	rec := httptest.NewRecorder()
	HandleGet(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}
