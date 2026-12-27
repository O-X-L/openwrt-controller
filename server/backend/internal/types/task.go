package types

import "time"

// Task tracks the lifecycle of one dispatched handle_generic_task or
// handle_config_update message (see Design.md "Tasks"). Doubles as the GORM
// model for "tasks" (see internal/db); explicit gorm column tags, same rationale
// as Device.
type Task struct {
	ID          int    `json:"id" gorm:"column:id;primaryKey"`
	TaskID      string `json:"task_id" gorm:"column:task_id;uniqueIndex;not null"`
	DeviceID    int    `json:"device_id" gorm:"column:device_id;not null;index"`
	Kind        string `json:"kind" gorm:"column:kind;not null"` // config.TASK_KIND_GENERIC | config.TASK_KIND_CONFIG
	PayloadJSON string `json:"payload" gorm:"column:payload_json;not null"`
	// MonitorType is set only for a generic task the backend scheduled itself
	// (see internal/scheduler, internal/monitor) - one of monitor.Tasks' Type
	// values (e.g. "cpu-load"); empty for user-dispatched tasks. Read back by
	// mqttservice.HandleTaskResponse to decide whether/how to parse output into
	// a stats row.
	MonitorType string    `json:"monitor_type,omitempty" gorm:"column:monitor_type;not null;default:''"`
	Status      string    `json:"status" gorm:"column:status;not null;default:queued;index"` // config.TASK_STATUS_*
	EventsJSON  string    `json:"events" gorm:"column:events_json;not null;default:'[]'"`    // JSON array of every response event received for this task
	CreatedAt   time.Time `json:"created_at" gorm:"column:created_at"`
	UpdatedAt   time.Time `json:"updated_at" gorm:"column:updated_at"`

	// Device is never populated/queried (nothing Preloads it); it exists only so
	// AutoMigrate emits the device_id -> devices(id) ON DELETE CASCADE
	// constraint the original hand-written schema had. SQLite can't ALTER TABLE
	// ADD CONSTRAINT like Postgres, so the FK must be present at CREATE TABLE
	// time - which needs a real association for AutoMigrate to build DDL from.
	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}

// GenericTaskRequest is the user-facing request body for dispatching a
// handle_generic_task message.
type GenericTaskRequest struct {
	Task     string   `json:"task" validate:"required"`
	Triggers []string `json:"triggers,omitempty"`
	// Persist opts this task into the agent's on-disk task-persist file
	// (/etc/controller-agent/tasks/), so its outcome survives a crash/reboot
	// mid-run. Defaults to false - most tasks (notably the high-volume ones
	// internal/scheduler dispatches) don't need this write every run.
	Persist bool `json:"persist,omitempty"`
}

// ConfigUpdateRequest is the user-facing request body for dispatching a
// handle_config_update message.
type ConfigUpdateRequest struct {
	Files  map[string]string `json:"files" validate:"required"`
	Apply  []string          `json:"apply,omitempty"`
	Verify []string          `json:"verify,omitempty"`
}

// AgentTaskPayload is what actually gets published to <connect_id>/rx/task.
// ID must stay the first field (here and in AgentConfigPayload): the agent
// reads it from the start of the raw payload for its log line.
type AgentTaskPayload struct {
	ID       string   `json:"id"`
	Task     string   `json:"task"`
	Triggers []string `json:"triggers,omitempty"`
	Persist  bool     `json:"persist,omitempty"`
}

// AgentApkPinPayload is published to <connect_id>/rx/task to re-pin the
// device's apk version constraint (/etc/apk/world) to a new compatibility line -
// see config.TASK_KIND_APK_PIN. Distinct from AgentTaskPayload (carries Compat,
// not a Task command); the agent routes it to handle_apk_pin.
type AgentApkPinPayload struct {
	ID     string `json:"id"`
	Compat string `json:"compat"`
}

// AgentSystemUpgradePayload is published to <connect_id>/rx/upgrade
// (handle_system_upgrade); the agent downloads URL from the controller, verifies
// SHA256 and runs sysupgrade.
type AgentSystemUpgradePayload struct {
	ID            string `json:"id"`
	URL           string `json:"url"`
	SHA256        string `json:"sha256"`
	SizeBytes     int64  `json:"size_bytes"`
	TargetVersion string `json:"target_version"`
	KeepConfig    bool   `json:"keep_config"`
}

// SystemUpgradeRequest is the user-facing request body for dispatching a
// handle_system_upgrade message: the cached firmware image to flash.
type SystemUpgradeRequest struct {
	ImageID int `json:"image_id" validate:"required"`
}

// PackageUpgradeRequest is the user-facing request body for dispatching a
// package_upgrade task (TASK_KIND_PACKAGE_UPGRADE): upgrade one apk package on
// the device. Upgrading the controller-agent package itself is special-cased on
// the backend (it restarts the agent, which runs the command).
type PackageUpgradeRequest struct {
	// Package is the apk package to upgrade, e.g. "controller-agent".
	Package string `json:"package" validate:"required"`
}

// AgentConfigPayload is what actually gets published to <connect_id>/rx/config.
type AgentConfigPayload struct {
	ID     string            `json:"id"`
	Files  map[string]string `json:"files"`
	Apply  []string          `json:"apply,omitempty"`
	Verify []string          `json:"verify,omitempty"`
}

// AgentHeartbeat is the payload published to <connect_id>/tx/heartbeat.
type AgentHeartbeat struct {
	Type   string         `json:"type"`
	Uptime int64          `json:"uptime"`
	Mem    map[string]any `json:"mem"`

	// The agent's own memory use (controller-agent 1.1.0+, nil from older
	// agents): RssAnon of its process and the Lua heap, in KiB.
	AgentRssAnonKB *int64 `json:"mem_rss_anon_kb"`
	AgentLuaKB     *int64 `json:"mem_lua_kb"`

	// Profile ("normal"/"low") and Intake ("active"/"paused") are the agent's
	// memory states; empty from agents that don't report them.
	Profile string `json:"profile"`
	Intake  string `json:"intake"`

	// AgentVersion is the controller-agent package version (e.g. "1.1.0"),
	// reported as the heartbeat's `v` field. Empty from older agents.
	AgentVersion string `json:"v"`

	// BootstrapVersion is the controller-agent-bootstrap package version,
	// reported as the heartbeat's `bv` field; empty from older agents.
	BootstrapVersion string `json:"bv"`

	// FirmwareVersion is the OpenWrt release the device is running
	// ("release.version"), reported as the heartbeat's `fw` field - so a firmware
	// upgrade is visible within seconds of reconnect, not the hourly
	// hardware-model task. Empty from older agents.
	FirmwareVersion string `json:"fw"`
}

// Task categories, separating the backend's own scheduled monitoring from what
// a person triggers (the WebUI's "monitoring"/"management" filter).
const (
	TaskCategoryMonitoring = "monitoring" // scheduled by the backend: has a MonitorType
	TaskCategoryManagement = "management" // everything else: config updates and ad-hoc commands
)

// Category returns TaskCategoryMonitoring when the backend scheduled the task
// (has a MonitorType), else TaskCategoryManagement.
func (t Task) Category() string {
	if t.MonitorType != "" {
		return TaskCategoryMonitoring
	}
	return TaskCategoryManagement
}

// TaskListFilter selects and pages a device's tasks (db.TaskStore.ListTasksByDevicePage).
type TaskListFilter struct {
	Category string   // "" = any, else a TaskCategory*
	Types    []string // task type = MonitorType, or Kind for a task without one; empty = any
	Statuses []string // empty = any
	Query    string   // words that must each appear in the task's type or status; "" = no search
	BeforeID int      // keyset cursor: only tasks with a smaller row id; 0 = from the newest
	Limit    int      // page size
}

// TaskPage is one page of a device's tasks, newest first.
type TaskPage struct {
	Tasks   []Task
	Total   int64    // every task matching the filter (category, types, statuses, query), whatever the page
	HasMore bool     // older matching tasks exist beyond this page
	Types   []string // the task types the device has within the filter's category, sorted
	// CategoryTotals counts the device's tasks per category regardless of filter -
	// the "monitoring"/"management" tab sizes.
	CategoryTotals map[string]int64
}
