package db

import (
	"time"

	"controller/internal/types"
)

type DataStore struct {
	Device               DeviceStore
	Task                 TaskStore
	Stat                 StatStore
	StatRollup           StatRollupStore
	Group                GroupStore
	GeneralSettings      GeneralSettingsStore
	GlobalSystemSettings GlobalSystemSettingsStore
	NetworkSettings      DeviceNetworkSettingsStore
	StaticIPs            DeviceStaticIPStore
	NetworkMACs          DeviceNetworkMACStore
	SystemSettings       DeviceSystemSettingsStore
	SSHSettings          DeviceSSHSettingsStore
	WirelessSettings     DeviceWirelessSettingsStore
	Auth                 AuthStore
	OnlineTransition     OnlineTransitionStore
	Sawtooth             SawtoothStore
	WifiClient           WifiClientStore
	WifiSSIDStat         WifiSSIDStatStore
	FirmwareImage        FirmwareImageStore
	AgentRelease         AgentReleaseStore
	Packages             DevicePackageStore
}

// AuthStore backs the DB-backed user + API-token + session auth system
// (internal/apiserver/auth, apiserver.AuthMiddleware) - see Roadmap.md's
// D12/F2-F3. HasAnyUser/CreateUser exist for the startup seeding path
// (seedInitialAdminPassword): a fresh DB has no admin User row until that
// runs, and startup fails fast rather than proceeding without one.
type AuthStore interface {
	CreateUser(username, passwordHash, role string) (types.User, error)
	GetUser(id int) (types.User, error)
	GetUserByUsername(username string) (types.User, error)
	ListUsers() ([]types.User, error)
	UpdateUserRole(id int, role string) error
	SetUserPassword(id int, passwordHash string) error
	DeleteUser(id int) error
	HasAnyUser() (bool, error)
	ValidatePassword(username, password string) (types.User, error)

	CreateAPIToken(userID int, label string) (rawToken string, tok types.APIToken, err error)
	ListAPITokens(userID int) ([]types.APIToken, error)
	GetAPIToken(id int) (types.APIToken, error)
	RevokeAPIToken(id int) error
	ValidateAPIToken(rawToken string) (types.User, types.APIToken, error)

	CreateSession(userID int) (types.Session, error)
	GetSession(id string) (types.Session, error)
	DeleteSession(id string) error
}

type DeviceStore interface {
	AddDevice(name, connectID, connectKeyHash string, groupID int) (types.Device, error)
	GetDeviceByID(id int) (types.Device, error)
	GetDeviceByConnectID(connectID string) (types.Device, error)
	GetDeviceConnectKeyHash(connectID string) (string, error)
	ListDevices() ([]types.Device, error)
	ListDevicesByGroups(groupIDs []int) ([]types.Device, error)
	ListDeviceModels() ([]string, error)
	DeleteDevice(id int) error
	IsCertRevoked(connectID string) (bool, error)
	UpdateDeviceHeartbeat(connectID string, uptime int64, memRaw string, at time.Time) error
	UpdateDeviceMACAddress(connectID, mac string) error
	UpdateDeviceCPUCores(connectID string, cores int) error
	UpdateDeviceLastConfigUpdate(connectID string, at time.Time, configHash string) error
	UpdateDeviceModel(deviceID int, model string) error
	UpdateDeviceFirmwareVersion(deviceID int, version string) error
	UpdateDeviceAgentVersion(connectID, version string) error
	UpdateDeviceBootstrapVersion(connectID, version string) error
	UpdateDeviceApkPinVersion(deviceID int, compat string) error
	ListDevicesWithStaleApkPin(expected string) ([]types.Device, error)
	// ListAgentVersions returns every non-empty agent version a device has
	// reported; internal/agent's discovery job seeds its probing from the highest.
	ListAgentVersions() ([]string, error)
	UpdateDeviceIPAddresses(deviceID int, ips []types.DeviceIP) error
	UpdateDeviceComment(deviceID int, comment string) error
	UpdateDeviceName(deviceID int, name string) error
	UpdateDeviceGroup(deviceID, groupID int) error

	// SetDeviceOnline/SetDeviceOffline back Roadmap.md's B11. Both are
	// idempotent: a no-op (nil error, no OnlineTransition row touched) if
	// the device is already in the target state. at/wentOfflineAt is
	// caller-supplied (not time.Now()) so the heartbeat-fallback sweep can
	// backdate an offline transition to the device's LastHeartbeatAt.
	SetDeviceOnline(connectID string, at time.Time) error
	SetDeviceOffline(connectID string, wentOfflineAt time.Time) error

	// ListStaleOnlineDevices returns every device still marked Online whose
	// LastHeartbeatAt (or, if never sent, LastOnlineChangeAt) is older than
	// cutoff - internal/cleanup's online-heartbeat-fallback job's only query.
	// Comparing persisted absolute timestamps (not live broker state) is what
	// makes the fallback correct across a restart with no special-cased
	// startup logic.
	ListStaleOnlineDevices(cutoff time.Time) ([]types.Device, error)
}

type TaskStore interface {
	AddTask(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error)
	GetTaskByTaskID(taskID string) (types.Task, error)
	ListTasksByDevicePage(deviceID int, f types.TaskListFilter) (types.TaskPage, error)
	SetTaskStatus(taskID, status string) error
	AppendTaskEvent(taskID string, eventJSON string, status string) error
	DeleteTasksOlderThan(category string, cutoff time.Time) (int64, error)
	// MarkStuckTasksTimedOut marks non-upgrade tasks stuck in an in-progress
	// status (see internal/cleanup.NewTaskTimeoutSweepJob). system_upgrade
	// tasks are excluded - they have their own, longer timeout via
	// MarkStuckUpgradeTasksTimedOut.
	MarkStuckTasksTimedOut(statuses []string, cutoff time.Time) (int64, error)
	// MarkStuckUpgradeTasksTimedOut is the system_upgrade-only counterpart of
	// MarkStuckTasksTimedOut - a firmware flash + reboot + firstboot reinstall
	// needs a longer window than a config update.
	MarkStuckUpgradeTasksTimedOut(statuses []string, cutoff time.Time) (int64, error)
	// ListActiveTasks returns every task for the given devices still in an
	// in-progress status - a small set (a device runs at most a few tasks at
	// once). Used to lock a device's action buttons while a reboot/upgrade is
	// running.
	ListActiveTasks(deviceIDs []int) ([]types.Task, error)
	// GetOpenUpgradeTask returns the device's most recent system_upgrade task
	// still in flight (status "upgrading"), or ErrNotFound - used by
	// mqttservice to close an upgrade once the device reconnects with the
	// target firmware version.
	GetOpenUpgradeTask(deviceID int) (types.Task, error)
	// HasActiveTaskOfKind reports whether the device has a task of the given
	// kind still in an in-progress status - used to refuse dispatching a second
	// one (e.g. two firmware upgrades) while the first is running.
	HasActiveTaskOfKind(deviceID int, kind string) (bool, error)
}

type StatStore interface {
	AddStat(deviceID int, monitorType, valueJSON string, recordedAt time.Time) error
	GetLastStats(deviceID int, monitorType string, limit int) ([]types.Stat, error)
	GetLastStatsForDevices(deviceIDs []int, monitorType string) ([]types.Stat, error)
	// GetLastStatsForDevicesForTypes is GetLastStatsForDevices for several
	// monitor types in one query.
	GetLastStatsForDevicesForTypes(deviceIDs []int, monitorTypes []string) ([]types.Stat, error)
	GetStatsInRange(monitorType string, from, to time.Time) ([]types.Stat, error)
	GetStatsInRangeForDevices(deviceIDs []int, monitorType string, from, to time.Time) ([]types.Stat, error)
	// GetStatsInRangeForDevicesForTypes is GetStatsInRangeForDevices for
	// several monitor types in one query (monitor_type IN ...).
	GetStatsInRangeForDevicesForTypes(deviceIDs []int, monitorTypes []string, from, to time.Time) ([]types.Stat, error)
	GetEarliestStatTime(monitorType string) (*time.Time, error)
	DeleteStatsOlderThanForGroup(groupID int, cutoff time.Time) (int64, error)
}

type StatRollupStore interface {
	AddRollups(rows []types.StatRollup) error
	GetLatestRollupBucketStart(monitorType, granularity string) (*time.Time, error)
	GetEarliestRollupBucketStart(monitorType, granularity string) (*time.Time, error)
	GetRollupsInRange(monitorType, granularity string, from, to time.Time) ([]types.StatRollup, error)
	GetRollupsForDevicesInRange(deviceIDs []int, monitorType, granularity string, from, to time.Time) ([]types.StatRollup, error)
	// GetRollupsForDevicesInRangeForTypes is GetRollupsForDevicesInRange for
	// several monitor types in one query (monitor_type IN ...).
	GetRollupsForDevicesInRangeForTypes(deviceIDs []int, monitorTypes []string, granularity string, from, to time.Time) ([]types.StatRollup, error)
	DeleteRollupsOlderThan(granularity string, cutoff time.Time) (int64, error)
}

// WifiClientStore backs types.WifiClient - the raw, short-lived per-client
// Wi-Fi rows written by mqttservice.recordWifiClients, rolled up by
// internal/wifistats and read back for the per-client detail view.
type WifiClientStore interface {
	AddWifiClients(rows []types.WifiClient) error
	GetWifiClientsInRange(from, to time.Time) ([]types.WifiClient, error)
	GetWifiClientsInRangeForDevices(deviceIDs []int, from, to time.Time) ([]types.WifiClient, error)
	GetEarliestWifiClientTime() (*time.Time, error)
	GetWifiClientCountsForDevices(deviceIDs []int) (map[int]int, error)
	DeleteWifiClientsOlderThan(cutoff time.Time) (int64, error)
}

// WifiSSIDStatStore backs types.WifiSSIDStat - the 3-tier per-SSID×band
// rollup (internal/wifistats), read back by the per-SSID timeseries API.
type WifiSSIDStatStore interface {
	AddWifiSSIDStats(rows []types.WifiSSIDStat) error
	GetLatestWifiSSIDStatBucketStart(granularity string) (*time.Time, error)
	GetEarliestWifiSSIDStatBucketStart(granularity string) (*time.Time, error)
	GetWifiSSIDStatsInRange(granularity string, from, to time.Time) ([]types.WifiSSIDStat, error)
	GetWifiSSIDStatsForDevicesInRange(deviceIDs []int, granularity string, from, to time.Time) ([]types.WifiSSIDStat, error)
	DeleteWifiSSIDStatsOlderThan(cutoff time.Time) (int64, error)
}

type GroupStore interface {
	AddGroup(parentID int, prettyName string) (types.Group, error)
	GetGroupByID(id int) (types.Group, error)
	GetDefaultGroup() (types.Group, error)
	ListGroups() ([]types.Group, error)
	ListDescendantGroupIDs(groupID int) ([]int, error)
	RenameGroup(id int, prettyName string) error
	DeleteGroup(id int) error
}

type GeneralSettingsStore interface {
	GetGeneralSettingsByGroup(groupID int) (types.GeneralSettings, error)
	UpsertGeneralSettings(groupID int, monitorIntervalSeconds, statsRetentionHours *int) (types.GeneralSettings, error)
	DeleteGeneralSettings(groupID int) error
	ResolveEffectiveSettings(groupID int) (types.EffectiveGeneralSettings, error)
	ResolveEffectiveSettingsForDevice(deviceID int) (types.EffectiveGeneralSettings, error)
}

// GlobalSystemSettingsStore backs types.GlobalSystemSettings - a singleton
// (globalSystemSettingsID), unlike every other settings store here which is
// keyed by group ID. No row need exist until an operator overrides
// something; GetGlobalSystemSettings then returns ErrNotFound.
type GlobalSystemSettingsStore interface {
	GetGlobalSystemSettings() (types.GlobalSystemSettings, error)
	UpsertGlobalSystemSettings(fields types.GlobalSystemSettings) (types.GlobalSystemSettings, error)
	DeleteGlobalSystemSettings() error
	// ResolveEffectiveGlobalSystemSettings resolves every field: the DB
	// override if set, else the corresponding env var's own fallback - see
	// types.EffectiveGlobalSystemSettings.
	ResolveEffectiveGlobalSystemSettings() (types.EffectiveGlobalSystemSettings, error)
}

// AgentReleaseStore backs types.AgentRelease - a singleton caching the latest
// confirmed agent + bootstrap versions, persisted so the discovery job resumes
// across restarts.
type AgentReleaseStore interface {
	GetAgentRelease() (types.AgentRelease, error)
	UpsertAgentVersion(version string) error
	UpsertBootstrapVersion(version string) error
}

// DevicePackageStore backs types.DevicePackage - a device's current installed
// apk-package inventory, replaced wholesale on each report (not an append-only
// history).
type DevicePackageStore interface {
	ReplaceDevicePackages(deviceID int, pkgs []types.DevicePackage) error
	ListDevicePackages(deviceID int) ([]types.DevicePackage, error)
}

type DeviceNetworkSettingsStore interface {
	GetNetworkSettingsByGroup(groupID int) (types.DeviceNetworkSettings, error)
	UpsertNetworkSettings(groupID int, vlans []types.DeviceVLANSettings, untaggedDHCP *bool) (types.DeviceNetworkSettings, error)
	DeleteNetworkSettings(groupID int) error
	ResolveEffectiveNetworkSettings(groupID int) (types.EffectiveDeviceNetworkSettings, error)
	ResolveEffectiveNetworkSettingsForDevice(deviceID int) (types.EffectiveDeviceNetworkSettings, error)
}

// DeviceStaticIPStore holds the device-specific static addresses
// (types.DeviceStaticIP).
type DeviceStaticIPStore interface {
	ListStaticIPs(deviceID int) ([]types.DeviceStaticIP, error)
	ListAllStaticIPs() ([]types.DeviceStaticIP, error)
	ReplaceStaticIPs(deviceID int, ips []types.DeviceStaticIP) ([]types.DeviceStaticIP, error)
}

// DeviceNetworkMACStore holds the device-specific per-network MAC overrides
// (types.DeviceNetworkMAC).
type DeviceNetworkMACStore interface {
	ListNetworkMACs(deviceID int) ([]types.DeviceNetworkMAC, error)
	ReplaceNetworkMACs(deviceID int, macs []types.DeviceNetworkMAC) ([]types.DeviceNetworkMAC, error)
}

type DeviceSystemSettingsStore interface {
	GetSystemSettingsByGroup(groupID int) (types.DeviceSystemSettings, error)
	UpsertSystemSettings(groupID int, fields types.DeviceSystemSettings) (types.DeviceSystemSettings, error)
	DeleteSystemSettings(groupID int) error
	ResolveEffectiveSystemSettings(groupID int) (types.EffectiveDeviceSystemSettings, error)
	ResolveEffectiveSystemSettingsForDevice(deviceID int) (types.EffectiveDeviceSystemSettings, error)
}

type DeviceSSHSettingsStore interface {
	GetSSHSettingsByGroup(groupID int) (types.DeviceSSHSettings, error)
	UpsertSSHSettings(groupID int, fields types.DeviceSSHSettings) (types.DeviceSSHSettings, error)
	DeleteSSHSettings(groupID int) error
	ResolveEffectiveSSHSettings(groupID int) (types.EffectiveDeviceSSHSettings, error)
	ResolveEffectiveSSHSettingsForDevice(deviceID int) (types.EffectiveDeviceSSHSettings, error)
}

type DeviceWirelessSettingsStore interface {
	GetWirelessSettingsByGroup(groupID int) (types.DeviceWirelessSettings, error)
	UpsertWirelessSettings(groupID int, fields types.DeviceWirelessSettings) (types.DeviceWirelessSettings, error)
	DeleteWirelessSettings(groupID int) error
	ResolveEffectiveWirelessSettings(groupID int) (types.EffectiveDeviceWirelessSettings, error)
	ResolveEffectiveWirelessSettingsForDevice(deviceID int) (types.EffectiveDeviceWirelessSettings, error)
}

// OnlineTransitionStore backs Roadmap.md's B11 history side - one row per
// offline period (types.OnlineTransition), written by
// SetDeviceOnline/SetDeviceOffline, read back by the online-history API,
// purged by internal/cleanup's online-transition-retention job.
type OnlineTransitionStore interface {
	// ListOnlineTransitions returns every transition for deviceID overlapping
	// [from, to) - including a still-open one (CameBackOnlineAt nil, i.e.
	// currently offline), which has no upper bound yet and always overlaps any to.
	ListOnlineTransitions(deviceID int, from, to time.Time) ([]types.OnlineTransition, error)
	// DeleteOnlineTransitionsOlderThan purges only already-closed transitions
	// (CameBackOnlineAt set) whose CameBackOnlineAt predates cutoff - an open
	// transition is never purged, so a long-dead device keeps its "still
	// offline since X" record.
	DeleteOnlineTransitionsOlderThan(cutoff time.Time) (int64, error)
}

// SawtoothStore backs types.StatSawtooth - the compressed turning-point
// history of a resetting counter (uptime in seconds since boot), written by
// mqttservice.recordUptimeSawtooth, read back by the device sawtooth API
// (GET /api/stats_device/{id}/sawtooth/{metric}).
type SawtoothStore interface {
	// GetLatest returns the most recent turning point for a device+metric,
	// or ErrNotFound if the device has never reported it.
	GetLatest(deviceID int, metricType string) (types.StatSawtooth, error)
	// List returns the whole turning-point history, oldest first.
	List(deviceID int, metricType string) ([]types.StatSawtooth, error)
	// Insert appends a new turning point.
	Insert(deviceID int, metricType string, value float64, at time.Time) error
	// Update advances an existing turning point (the trailing "current" row)
	// in place.
	Update(id int, value float64, at time.Time) error
}
