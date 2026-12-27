package db

import (
	"time"

	"controller/internal/types"
)

// TestMockDeviceStore implements db.DeviceStore for testing.
type TestMockDeviceStore struct {
	AddDeviceFunc                    func(name, connectID, connectKeyHash string, groupID int) (types.Device, error)
	GetDeviceByIDFunc                func(id int) (types.Device, error)
	GetDeviceByConnectIDFunc         func(connectID string) (types.Device, error)
	GetDeviceConnectKeyHashFunc      func(connectID string) (string, error)
	ListDevicesFunc                  func() ([]types.Device, error)
	ListDevicesByGroupsFunc          func(groupIDs []int) ([]types.Device, error)
	ListDeviceModelsFunc             func() ([]string, error)
	DeleteDeviceFunc                 func(id int) error
	IsCertRevokedFunc                func(connectID string) (bool, error)
	UpdateDeviceHeartbeatFunc        func(connectID string, uptime int64, memRaw string, at time.Time) error
	UpdateDeviceMACAddressFunc       func(connectID, mac string) error
	UpdateDeviceIPAddressesFunc      func(deviceID int, ips []types.DeviceIP) error
	UpdateDeviceCommentFunc          func(deviceID int, comment string) error
	UpdateDeviceNameFunc             func(deviceID int, name string) error
	UpdateDeviceGroupFunc            func(deviceID, groupID int) error
	UpdateDeviceCPUCoresFunc         func(connectID string, cores int) error
	UpdateDeviceLastConfigUpdateFunc func(connectID string, at time.Time, configHash string) error
	UpdateDeviceModelFunc            func(deviceID int, model string) error
	UpdateDeviceFirmwareVersionFunc  func(deviceID int, version string) error
	UpdateDeviceAgentVersionFunc     func(connectID, version string) error
	UpdateDeviceBootstrapVersionFunc func(connectID, version string) error
	UpdateDeviceApkPinVersionFunc    func(deviceID int, compat string) error
	ListDevicesWithStaleApkPinFunc   func(expected string) ([]types.Device, error)
	ListAgentVersionsFunc            func() ([]string, error)
	SetDeviceOnlineFunc              func(connectID string, at time.Time) error
	SetDeviceOfflineFunc             func(connectID string, wentOfflineAt time.Time) error
	ListStaleOnlineDevicesFunc       func(cutoff time.Time) ([]types.Device, error)
}

func (m *TestMockDeviceStore) AddDevice(name, connectID, connectKeyHash string, groupID int) (types.Device, error) {
	if m.AddDeviceFunc != nil {
		return m.AddDeviceFunc(name, connectID, connectKeyHash, groupID)
	}
	return types.Device{}, nil
}

func (m *TestMockDeviceStore) GetDeviceByID(id int) (types.Device, error) {
	if m.GetDeviceByIDFunc != nil {
		return m.GetDeviceByIDFunc(id)
	}
	return types.Device{}, nil
}

func (m *TestMockDeviceStore) GetDeviceByConnectID(connectID string) (types.Device, error) {
	if m.GetDeviceByConnectIDFunc != nil {
		return m.GetDeviceByConnectIDFunc(connectID)
	}
	return types.Device{}, nil
}

func (m *TestMockDeviceStore) GetDeviceConnectKeyHash(connectID string) (string, error) {
	if m.GetDeviceConnectKeyHashFunc != nil {
		return m.GetDeviceConnectKeyHashFunc(connectID)
	}
	return "", nil
}

func (m *TestMockDeviceStore) ListDevices() ([]types.Device, error) {
	if m.ListDevicesFunc != nil {
		return m.ListDevicesFunc()
	}
	return nil, nil
}

func (m *TestMockDeviceStore) ListDevicesByGroups(groupIDs []int) ([]types.Device, error) {
	if m.ListDevicesByGroupsFunc != nil {
		return m.ListDevicesByGroupsFunc(groupIDs)
	}
	return nil, nil
}

func (m *TestMockDeviceStore) ListDeviceModels() ([]string, error) {
	if m.ListDeviceModelsFunc != nil {
		return m.ListDeviceModelsFunc()
	}
	return nil, nil
}

func (m *TestMockDeviceStore) DeleteDevice(id int) error {
	if m.DeleteDeviceFunc != nil {
		return m.DeleteDeviceFunc(id)
	}
	return nil
}

func (m *TestMockDeviceStore) IsCertRevoked(connectID string) (bool, error) {
	if m.IsCertRevokedFunc != nil {
		return m.IsCertRevokedFunc(connectID)
	}
	return false, nil
}

func (m *TestMockDeviceStore) UpdateDeviceHeartbeat(connectID string, uptime int64, memRaw string, at time.Time) error {
	if m.UpdateDeviceHeartbeatFunc != nil {
		return m.UpdateDeviceHeartbeatFunc(connectID, uptime, memRaw, at)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceLastConfigUpdate(connectID string, at time.Time, configHash string) error {
	if m.UpdateDeviceLastConfigUpdateFunc != nil {
		return m.UpdateDeviceLastConfigUpdateFunc(connectID, at, configHash)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceIPAddresses(deviceID int, ips []types.DeviceIP) error {
	if m.UpdateDeviceIPAddressesFunc != nil {
		return m.UpdateDeviceIPAddressesFunc(deviceID, ips)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceComment(deviceID int, comment string) error {
	if m.UpdateDeviceCommentFunc != nil {
		return m.UpdateDeviceCommentFunc(deviceID, comment)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceName(deviceID int, name string) error {
	if m.UpdateDeviceNameFunc != nil {
		return m.UpdateDeviceNameFunc(deviceID, name)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceGroup(deviceID, groupID int) error {
	if m.UpdateDeviceGroupFunc != nil {
		return m.UpdateDeviceGroupFunc(deviceID, groupID)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceCPUCores(connectID string, cores int) error {
	if m.UpdateDeviceCPUCoresFunc != nil {
		return m.UpdateDeviceCPUCoresFunc(connectID, cores)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceMACAddress(connectID, mac string) error {
	if m.UpdateDeviceMACAddressFunc != nil {
		return m.UpdateDeviceMACAddressFunc(connectID, mac)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceModel(deviceID int, model string) error {
	if m.UpdateDeviceModelFunc != nil {
		return m.UpdateDeviceModelFunc(deviceID, model)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceFirmwareVersion(deviceID int, version string) error {
	if m.UpdateDeviceFirmwareVersionFunc != nil {
		return m.UpdateDeviceFirmwareVersionFunc(deviceID, version)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceAgentVersion(connectID, version string) error {
	if m.UpdateDeviceAgentVersionFunc != nil {
		return m.UpdateDeviceAgentVersionFunc(connectID, version)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceBootstrapVersion(connectID, version string) error {
	if m.UpdateDeviceBootstrapVersionFunc != nil {
		return m.UpdateDeviceBootstrapVersionFunc(connectID, version)
	}
	return nil
}

func (m *TestMockDeviceStore) UpdateDeviceApkPinVersion(deviceID int, compat string) error {
	if m.UpdateDeviceApkPinVersionFunc != nil {
		return m.UpdateDeviceApkPinVersionFunc(deviceID, compat)
	}
	return nil
}

func (m *TestMockDeviceStore) ListDevicesWithStaleApkPin(expected string) ([]types.Device, error) {
	if m.ListDevicesWithStaleApkPinFunc != nil {
		return m.ListDevicesWithStaleApkPinFunc(expected)
	}
	return nil, nil
}

func (m *TestMockDeviceStore) ListAgentVersions() ([]string, error) {
	if m.ListAgentVersionsFunc != nil {
		return m.ListAgentVersionsFunc()
	}
	return nil, nil
}

func (m *TestMockDeviceStore) SetDeviceOnline(connectID string, at time.Time) error {
	if m.SetDeviceOnlineFunc != nil {
		return m.SetDeviceOnlineFunc(connectID, at)
	}
	return nil
}

func (m *TestMockDeviceStore) SetDeviceOffline(connectID string, wentOfflineAt time.Time) error {
	if m.SetDeviceOfflineFunc != nil {
		return m.SetDeviceOfflineFunc(connectID, wentOfflineAt)
	}
	return nil
}

func (m *TestMockDeviceStore) ListStaleOnlineDevices(cutoff time.Time) ([]types.Device, error) {
	if m.ListStaleOnlineDevicesFunc != nil {
		return m.ListStaleOnlineDevicesFunc(cutoff)
	}
	return nil, nil
}

// TestMockOnlineTransitionStore implements db.OnlineTransitionStore for testing.
type TestMockOnlineTransitionStore struct {
	ListOnlineTransitionsFunc            func(deviceID int, from, to time.Time) ([]types.OnlineTransition, error)
	DeleteOnlineTransitionsOlderThanFunc func(cutoff time.Time) (int64, error)
}

func (m *TestMockOnlineTransitionStore) ListOnlineTransitions(deviceID int, from, to time.Time) ([]types.OnlineTransition, error) {
	if m.ListOnlineTransitionsFunc != nil {
		return m.ListOnlineTransitionsFunc(deviceID, from, to)
	}
	return nil, nil
}

func (m *TestMockOnlineTransitionStore) DeleteOnlineTransitionsOlderThan(cutoff time.Time) (int64, error) {
	if m.DeleteOnlineTransitionsOlderThanFunc != nil {
		return m.DeleteOnlineTransitionsOlderThanFunc(cutoff)
	}
	return 0, nil
}

// TestMockSawtoothStore implements db.SawtoothStore for testing.
type TestMockSawtoothStore struct {
	GetLatestFunc func(deviceID int, metricType string) (types.StatSawtooth, error)
	ListFunc      func(deviceID int, metricType string) ([]types.StatSawtooth, error)
	InsertFunc    func(deviceID int, metricType string, value float64, at time.Time) error
	UpdateFunc    func(id int, value float64, at time.Time) error
}

func (m *TestMockSawtoothStore) GetLatest(deviceID int, metricType string) (types.StatSawtooth, error) {
	if m.GetLatestFunc != nil {
		return m.GetLatestFunc(deviceID, metricType)
	}
	return types.StatSawtooth{}, ErrNotFound
}

func (m *TestMockSawtoothStore) List(deviceID int, metricType string) ([]types.StatSawtooth, error) {
	if m.ListFunc != nil {
		return m.ListFunc(deviceID, metricType)
	}
	return nil, nil
}

func (m *TestMockSawtoothStore) Insert(deviceID int, metricType string, value float64, at time.Time) error {
	if m.InsertFunc != nil {
		return m.InsertFunc(deviceID, metricType, value, at)
	}
	return nil
}

func (m *TestMockSawtoothStore) Update(id int, value float64, at time.Time) error {
	if m.UpdateFunc != nil {
		return m.UpdateFunc(id, value, at)
	}
	return nil
}

// TestMockTaskStore implements db.TaskStore for testing.
type TestMockTaskStore struct {
	AddTaskFunc                       func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error)
	GetTaskByTaskIDFunc               func(taskID string) (types.Task, error)
	ListTasksByDevicePageFunc         func(deviceID int, f types.TaskListFilter) (types.TaskPage, error)
	SetTaskStatusFunc                 func(taskID, status string) error
	AppendTaskEventFunc               func(taskID string, eventJSON string, status string) error
	DeleteTasksOlderThanFunc          func(category string, cutoff time.Time) (int64, error)
	MarkStuckTasksTimedOutFunc        func(statuses []string, cutoff time.Time) (int64, error)
	MarkStuckUpgradeTasksTimedOutFunc func(statuses []string, cutoff time.Time) (int64, error)
	ListActiveTasksFunc               func(deviceIDs []int) ([]types.Task, error)
	GetOpenUpgradeTaskFunc            func(deviceID int) (types.Task, error)
	HasActiveTaskOfKindFunc           func(deviceID int, kind string) (bool, error)
}

func (m *TestMockTaskStore) AddTask(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
	if m.AddTaskFunc != nil {
		return m.AddTaskFunc(taskID, deviceID, kind, payloadJSON, monitorType)
	}
	return types.Task{}, nil
}

func (m *TestMockTaskStore) GetTaskByTaskID(taskID string) (types.Task, error) {
	if m.GetTaskByTaskIDFunc != nil {
		return m.GetTaskByTaskIDFunc(taskID)
	}
	return types.Task{}, nil
}

func (m *TestMockTaskStore) ListTasksByDevicePage(deviceID int, f types.TaskListFilter) (types.TaskPage, error) {
	if m.ListTasksByDevicePageFunc != nil {
		return m.ListTasksByDevicePageFunc(deviceID, f)
	}
	return types.TaskPage{}, nil
}

func (m *TestMockTaskStore) SetTaskStatus(taskID, status string) error {
	if m.SetTaskStatusFunc != nil {
		return m.SetTaskStatusFunc(taskID, status)
	}
	return nil
}

func (m *TestMockTaskStore) AppendTaskEvent(taskID string, eventJSON string, status string) error {
	if m.AppendTaskEventFunc != nil {
		return m.AppendTaskEventFunc(taskID, eventJSON, status)
	}
	return nil
}

func (m *TestMockTaskStore) DeleteTasksOlderThan(category string, cutoff time.Time) (int64, error) {
	if m.DeleteTasksOlderThanFunc != nil {
		return m.DeleteTasksOlderThanFunc(category, cutoff)
	}
	return 0, nil
}

func (m *TestMockTaskStore) MarkStuckTasksTimedOut(statuses []string, cutoff time.Time) (int64, error) {
	if m.MarkStuckTasksTimedOutFunc != nil {
		return m.MarkStuckTasksTimedOutFunc(statuses, cutoff)
	}
	return 0, nil
}

func (m *TestMockTaskStore) MarkStuckUpgradeTasksTimedOut(statuses []string, cutoff time.Time) (int64, error) {
	if m.MarkStuckUpgradeTasksTimedOutFunc != nil {
		return m.MarkStuckUpgradeTasksTimedOutFunc(statuses, cutoff)
	}
	return 0, nil
}

func (m *TestMockTaskStore) GetOpenUpgradeTask(deviceID int) (types.Task, error) {
	if m.GetOpenUpgradeTaskFunc != nil {
		return m.GetOpenUpgradeTaskFunc(deviceID)
	}
	return types.Task{}, ErrNotFound
}

func (m *TestMockTaskStore) ListActiveTasks(deviceIDs []int) ([]types.Task, error) {
	if m.ListActiveTasksFunc != nil {
		return m.ListActiveTasksFunc(deviceIDs)
	}
	return []types.Task{}, nil
}

func (m *TestMockTaskStore) HasActiveTaskOfKind(deviceID int, kind string) (bool, error) {
	if m.HasActiveTaskOfKindFunc != nil {
		return m.HasActiveTaskOfKindFunc(deviceID, kind)
	}
	return false, nil
}

// TestMockStatStore implements db.StatStore for testing.
type TestMockStatStore struct {
	AddStatFunc                           func(deviceID int, monitorType, valueJSON string, recordedAt time.Time) error
	GetLastStatsFunc                      func(deviceID int, monitorType string, limit int) ([]types.Stat, error)
	GetLastStatsForDevicesFunc            func(deviceIDs []int, monitorType string) ([]types.Stat, error)
	GetLastStatsForDevicesForTypesFunc    func(deviceIDs []int, monitorTypes []string) ([]types.Stat, error)
	GetStatsInRangeFunc                   func(monitorType string, from, to time.Time) ([]types.Stat, error)
	GetStatsInRangeForDevicesFunc         func(deviceIDs []int, monitorType string, from, to time.Time) ([]types.Stat, error)
	GetStatsInRangeForDevicesForTypesFunc func(deviceIDs []int, monitorTypes []string, from, to time.Time) ([]types.Stat, error)
	GetEarliestStatTimeFunc               func(monitorType string) (*time.Time, error)
	DeleteStatsOlderThanForGroupFunc      func(groupID int, cutoff time.Time) (int64, error)
}

func (m *TestMockStatStore) AddStat(deviceID int, monitorType, valueJSON string, recordedAt time.Time) error {
	if m.AddStatFunc != nil {
		return m.AddStatFunc(deviceID, monitorType, valueJSON, recordedAt)
	}
	return nil
}

func (m *TestMockStatStore) GetLastStats(deviceID int, monitorType string, limit int) ([]types.Stat, error) {
	if m.GetLastStatsFunc != nil {
		return m.GetLastStatsFunc(deviceID, monitorType, limit)
	}
	return nil, nil
}

func (m *TestMockStatStore) GetLastStatsForDevices(deviceIDs []int, monitorType string) ([]types.Stat, error) {
	if m.GetLastStatsForDevicesFunc != nil {
		return m.GetLastStatsForDevicesFunc(deviceIDs, monitorType)
	}
	return nil, nil
}

func (m *TestMockStatStore) GetLastStatsForDevicesForTypes(deviceIDs []int, monitorTypes []string) ([]types.Stat, error) {
	if m.GetLastStatsForDevicesForTypesFunc != nil {
		return m.GetLastStatsForDevicesForTypesFunc(deviceIDs, monitorTypes)
	}
	return nil, nil
}

func (m *TestMockStatStore) GetStatsInRange(monitorType string, from, to time.Time) ([]types.Stat, error) {
	if m.GetStatsInRangeFunc != nil {
		return m.GetStatsInRangeFunc(monitorType, from, to)
	}
	return nil, nil
}

func (m *TestMockStatStore) GetStatsInRangeForDevices(deviceIDs []int, monitorType string, from, to time.Time) ([]types.Stat, error) {
	if m.GetStatsInRangeForDevicesFunc != nil {
		return m.GetStatsInRangeForDevicesFunc(deviceIDs, monitorType, from, to)
	}
	return nil, nil
}

func (m *TestMockStatStore) GetStatsInRangeForDevicesForTypes(deviceIDs []int, monitorTypes []string, from, to time.Time) ([]types.Stat, error) {
	if m.GetStatsInRangeForDevicesForTypesFunc != nil {
		return m.GetStatsInRangeForDevicesForTypesFunc(deviceIDs, monitorTypes, from, to)
	}
	return nil, nil
}

func (m *TestMockStatStore) GetEarliestStatTime(monitorType string) (*time.Time, error) {
	if m.GetEarliestStatTimeFunc != nil {
		return m.GetEarliestStatTimeFunc(monitorType)
	}
	return nil, nil
}

func (m *TestMockStatStore) DeleteStatsOlderThanForGroup(groupID int, cutoff time.Time) (int64, error) {
	if m.DeleteStatsOlderThanForGroupFunc != nil {
		return m.DeleteStatsOlderThanForGroupFunc(groupID, cutoff)
	}
	return 0, nil
}

// TestMockStatRollupStore implements db.StatRollupStore for testing.
type TestMockStatRollupStore struct {
	AddRollupsFunc                          func(rows []types.StatRollup) error
	GetLatestRollupBucketStartFunc          func(monitorType, granularity string) (*time.Time, error)
	GetEarliestRollupBucketStartFunc        func(monitorType, granularity string) (*time.Time, error)
	GetRollupsInRangeFunc                   func(monitorType, granularity string, from, to time.Time) ([]types.StatRollup, error)
	GetRollupsForDevicesInRangeFunc         func(deviceIDs []int, monitorType, granularity string, from, to time.Time) ([]types.StatRollup, error)
	GetRollupsForDevicesInRangeForTypesFunc func(deviceIDs []int, monitorTypes []string, granularity string, from, to time.Time) ([]types.StatRollup, error)
	DeleteRollupsOlderThanFunc              func(granularity string, cutoff time.Time) (int64, error)
}

func (m *TestMockStatRollupStore) AddRollups(rows []types.StatRollup) error {
	if m.AddRollupsFunc != nil {
		return m.AddRollupsFunc(rows)
	}
	return nil
}

func (m *TestMockStatRollupStore) GetLatestRollupBucketStart(monitorType, granularity string) (*time.Time, error) {
	if m.GetLatestRollupBucketStartFunc != nil {
		return m.GetLatestRollupBucketStartFunc(monitorType, granularity)
	}
	return nil, nil
}

func (m *TestMockStatRollupStore) GetEarliestRollupBucketStart(monitorType, granularity string) (*time.Time, error) {
	if m.GetEarliestRollupBucketStartFunc != nil {
		return m.GetEarliestRollupBucketStartFunc(monitorType, granularity)
	}
	return nil, nil
}

func (m *TestMockStatRollupStore) GetRollupsInRange(monitorType, granularity string, from, to time.Time) ([]types.StatRollup, error) {
	if m.GetRollupsInRangeFunc != nil {
		return m.GetRollupsInRangeFunc(monitorType, granularity, from, to)
	}
	return nil, nil
}

func (m *TestMockStatRollupStore) GetRollupsForDevicesInRange(deviceIDs []int, monitorType, granularity string, from, to time.Time) ([]types.StatRollup, error) {
	if m.GetRollupsForDevicesInRangeFunc != nil {
		return m.GetRollupsForDevicesInRangeFunc(deviceIDs, monitorType, granularity, from, to)
	}
	return nil, nil
}

func (m *TestMockStatRollupStore) GetRollupsForDevicesInRangeForTypes(deviceIDs []int, monitorTypes []string, granularity string, from, to time.Time) ([]types.StatRollup, error) {
	if m.GetRollupsForDevicesInRangeForTypesFunc != nil {
		return m.GetRollupsForDevicesInRangeForTypesFunc(deviceIDs, monitorTypes, granularity, from, to)
	}
	return nil, nil
}

func (m *TestMockStatRollupStore) DeleteRollupsOlderThan(granularity string, cutoff time.Time) (int64, error) {
	if m.DeleteRollupsOlderThanFunc != nil {
		return m.DeleteRollupsOlderThanFunc(granularity, cutoff)
	}
	return 0, nil
}

// TestMockGroupStore implements db.GroupStore for testing.
type TestMockGroupStore struct {
	AddGroupFunc               func(parentID int, prettyName string) (types.Group, error)
	GetGroupByIDFunc           func(id int) (types.Group, error)
	GetDefaultGroupFunc        func() (types.Group, error)
	ListGroupsFunc             func() ([]types.Group, error)
	ListDescendantGroupIDsFunc func(groupID int) ([]int, error)
	RenameGroupFunc            func(id int, prettyName string) error
	DeleteGroupFunc            func(id int) error
}

func (m *TestMockGroupStore) AddGroup(parentID int, prettyName string) (types.Group, error) {
	if m.AddGroupFunc != nil {
		return m.AddGroupFunc(parentID, prettyName)
	}
	return types.Group{}, nil
}

func (m *TestMockGroupStore) GetGroupByID(id int) (types.Group, error) {
	if m.GetGroupByIDFunc != nil {
		return m.GetGroupByIDFunc(id)
	}
	return types.Group{}, nil
}

func (m *TestMockGroupStore) GetDefaultGroup() (types.Group, error) {
	if m.GetDefaultGroupFunc != nil {
		return m.GetDefaultGroupFunc()
	}
	return types.Group{}, nil
}

func (m *TestMockGroupStore) ListGroups() ([]types.Group, error) {
	if m.ListGroupsFunc != nil {
		return m.ListGroupsFunc()
	}
	return nil, nil
}

func (m *TestMockGroupStore) ListDescendantGroupIDs(groupID int) ([]int, error) {
	if m.ListDescendantGroupIDsFunc != nil {
		return m.ListDescendantGroupIDsFunc(groupID)
	}
	return nil, nil
}

func (m *TestMockGroupStore) RenameGroup(id int, prettyName string) error {
	if m.RenameGroupFunc != nil {
		return m.RenameGroupFunc(id, prettyName)
	}
	return nil
}

func (m *TestMockGroupStore) DeleteGroup(id int) error {
	if m.DeleteGroupFunc != nil {
		return m.DeleteGroupFunc(id)
	}
	return nil
}

// TestMockGeneralSettingsStore implements db.GeneralSettingsStore for testing.
type TestMockGeneralSettingsStore struct {
	GetGeneralSettingsByGroupFunc         func(groupID int) (types.GeneralSettings, error)
	UpsertGeneralSettingsFunc             func(groupID int, monitorIntervalSeconds, statsRetentionHours *int) (types.GeneralSettings, error)
	DeleteGeneralSettingsFunc             func(groupID int) error
	ResolveEffectiveSettingsFunc          func(groupID int) (types.EffectiveGeneralSettings, error)
	ResolveEffectiveSettingsForDeviceFunc func(deviceID int) (types.EffectiveGeneralSettings, error)
}

func (m *TestMockGeneralSettingsStore) GetGeneralSettingsByGroup(groupID int) (types.GeneralSettings, error) {
	if m.GetGeneralSettingsByGroupFunc != nil {
		return m.GetGeneralSettingsByGroupFunc(groupID)
	}
	return types.GeneralSettings{}, nil
}

func (m *TestMockGeneralSettingsStore) UpsertGeneralSettings(groupID int, monitorIntervalSeconds, statsRetentionHours *int) (types.GeneralSettings, error) {
	if m.UpsertGeneralSettingsFunc != nil {
		return m.UpsertGeneralSettingsFunc(groupID, monitorIntervalSeconds, statsRetentionHours)
	}
	return types.GeneralSettings{}, nil
}

func (m *TestMockGeneralSettingsStore) DeleteGeneralSettings(groupID int) error {
	if m.DeleteGeneralSettingsFunc != nil {
		return m.DeleteGeneralSettingsFunc(groupID)
	}
	return nil
}

func (m *TestMockGeneralSettingsStore) ResolveEffectiveSettings(groupID int) (types.EffectiveGeneralSettings, error) {
	if m.ResolveEffectiveSettingsFunc != nil {
		return m.ResolveEffectiveSettingsFunc(groupID)
	}
	return types.EffectiveGeneralSettings{}, nil
}

func (m *TestMockGeneralSettingsStore) ResolveEffectiveSettingsForDevice(deviceID int) (types.EffectiveGeneralSettings, error) {
	if m.ResolveEffectiveSettingsForDeviceFunc != nil {
		return m.ResolveEffectiveSettingsForDeviceFunc(deviceID)
	}
	return types.EffectiveGeneralSettings{}, nil
}

// TestMockGlobalSystemSettingsStore implements db.GlobalSystemSettingsStore for testing.
type TestMockGlobalSystemSettingsStore struct {
	GetGlobalSystemSettingsFunc              func() (types.GlobalSystemSettings, error)
	UpsertGlobalSystemSettingsFunc           func(fields types.GlobalSystemSettings) (types.GlobalSystemSettings, error)
	DeleteGlobalSystemSettingsFunc           func() error
	ResolveEffectiveGlobalSystemSettingsFunc func() (types.EffectiveGlobalSystemSettings, error)
}

func (m *TestMockGlobalSystemSettingsStore) GetGlobalSystemSettings() (types.GlobalSystemSettings, error) {
	if m.GetGlobalSystemSettingsFunc != nil {
		return m.GetGlobalSystemSettingsFunc()
	}
	return types.GlobalSystemSettings{}, nil
}

func (m *TestMockGlobalSystemSettingsStore) UpsertGlobalSystemSettings(fields types.GlobalSystemSettings) (types.GlobalSystemSettings, error) {
	if m.UpsertGlobalSystemSettingsFunc != nil {
		return m.UpsertGlobalSystemSettingsFunc(fields)
	}
	return fields, nil
}

func (m *TestMockGlobalSystemSettingsStore) DeleteGlobalSystemSettings() error {
	if m.DeleteGlobalSystemSettingsFunc != nil {
		return m.DeleteGlobalSystemSettingsFunc()
	}
	return nil
}

func (m *TestMockGlobalSystemSettingsStore) ResolveEffectiveGlobalSystemSettings() (types.EffectiveGlobalSystemSettings, error) {
	if m.ResolveEffectiveGlobalSystemSettingsFunc != nil {
		return m.ResolveEffectiveGlobalSystemSettingsFunc()
	}
	return types.EffectiveGlobalSystemSettings{}, nil
}

// TestMockAgentReleaseStore implements db.AgentReleaseStore for testing.
type TestMockAgentReleaseStore struct {
	GetAgentReleaseFunc        func() (types.AgentRelease, error)
	UpsertAgentVersionFunc     func(version string) error
	UpsertBootstrapVersionFunc func(version string) error
}

func (m *TestMockAgentReleaseStore) GetAgentRelease() (types.AgentRelease, error) {
	if m.GetAgentReleaseFunc != nil {
		return m.GetAgentReleaseFunc()
	}
	return types.AgentRelease{}, ErrNotFound
}

func (m *TestMockAgentReleaseStore) UpsertAgentVersion(version string) error {
	if m.UpsertAgentVersionFunc != nil {
		return m.UpsertAgentVersionFunc(version)
	}
	return nil
}

func (m *TestMockAgentReleaseStore) UpsertBootstrapVersion(version string) error {
	if m.UpsertBootstrapVersionFunc != nil {
		return m.UpsertBootstrapVersionFunc(version)
	}
	return nil
}

// TestMockDevicePackageStore implements db.DevicePackageStore for testing.
type TestMockDevicePackageStore struct {
	ReplaceDevicePackagesFunc func(deviceID int, pkgs []types.DevicePackage) error
	ListDevicePackagesFunc    func(deviceID int) ([]types.DevicePackage, error)
}

func (m *TestMockDevicePackageStore) ReplaceDevicePackages(deviceID int, pkgs []types.DevicePackage) error {
	if m.ReplaceDevicePackagesFunc != nil {
		return m.ReplaceDevicePackagesFunc(deviceID, pkgs)
	}
	return nil
}

func (m *TestMockDevicePackageStore) ListDevicePackages(deviceID int) ([]types.DevicePackage, error) {
	if m.ListDevicePackagesFunc != nil {
		return m.ListDevicePackagesFunc(deviceID)
	}
	return []types.DevicePackage{}, nil
}

// TestMockDeviceNetworkSettingsStore implements db.DeviceNetworkSettingsStore for testing.
type TestMockDeviceNetworkSettingsStore struct {
	GetNetworkSettingsByGroupFunc                func(groupID int) (types.DeviceNetworkSettings, error)
	UpsertNetworkSettingsFunc                    func(groupID int, vlans []types.DeviceVLANSettings, untaggedDHCP *bool) (types.DeviceNetworkSettings, error)
	DeleteNetworkSettingsFunc                    func(groupID int) error
	ResolveEffectiveNetworkSettingsFunc          func(groupID int) (types.EffectiveDeviceNetworkSettings, error)
	ResolveEffectiveNetworkSettingsForDeviceFunc func(deviceID int) (types.EffectiveDeviceNetworkSettings, error)
}

func (m *TestMockDeviceNetworkSettingsStore) GetNetworkSettingsByGroup(groupID int) (types.DeviceNetworkSettings, error) {
	if m.GetNetworkSettingsByGroupFunc != nil {
		return m.GetNetworkSettingsByGroupFunc(groupID)
	}
	return types.DeviceNetworkSettings{}, nil
}

func (m *TestMockDeviceNetworkSettingsStore) UpsertNetworkSettings(groupID int, vlans []types.DeviceVLANSettings, untaggedDHCP *bool) (types.DeviceNetworkSettings, error) {
	if m.UpsertNetworkSettingsFunc != nil {
		return m.UpsertNetworkSettingsFunc(groupID, vlans, untaggedDHCP)
	}
	return types.DeviceNetworkSettings{}, nil
}

func (m *TestMockDeviceNetworkSettingsStore) DeleteNetworkSettings(groupID int) error {
	if m.DeleteNetworkSettingsFunc != nil {
		return m.DeleteNetworkSettingsFunc(groupID)
	}
	return nil
}

func (m *TestMockDeviceNetworkSettingsStore) ResolveEffectiveNetworkSettings(groupID int) (types.EffectiveDeviceNetworkSettings, error) {
	if m.ResolveEffectiveNetworkSettingsFunc != nil {
		return m.ResolveEffectiveNetworkSettingsFunc(groupID)
	}
	return types.EffectiveDeviceNetworkSettings{}, nil
}

func (m *TestMockDeviceNetworkSettingsStore) ResolveEffectiveNetworkSettingsForDevice(deviceID int) (types.EffectiveDeviceNetworkSettings, error) {
	if m.ResolveEffectiveNetworkSettingsForDeviceFunc != nil {
		return m.ResolveEffectiveNetworkSettingsForDeviceFunc(deviceID)
	}
	return types.EffectiveDeviceNetworkSettings{}, nil
}

// TestMockDeviceSystemSettingsStore implements db.DeviceSystemSettingsStore for testing.
type TestMockDeviceSystemSettingsStore struct {
	GetSystemSettingsByGroupFunc                func(groupID int) (types.DeviceSystemSettings, error)
	UpsertSystemSettingsFunc                    func(groupID int, fields types.DeviceSystemSettings) (types.DeviceSystemSettings, error)
	DeleteSystemSettingsFunc                    func(groupID int) error
	ResolveEffectiveSystemSettingsFunc          func(groupID int) (types.EffectiveDeviceSystemSettings, error)
	ResolveEffectiveSystemSettingsForDeviceFunc func(deviceID int) (types.EffectiveDeviceSystemSettings, error)
}

func (m *TestMockDeviceSystemSettingsStore) GetSystemSettingsByGroup(groupID int) (types.DeviceSystemSettings, error) {
	if m.GetSystemSettingsByGroupFunc != nil {
		return m.GetSystemSettingsByGroupFunc(groupID)
	}
	return types.DeviceSystemSettings{}, nil
}

func (m *TestMockDeviceSystemSettingsStore) UpsertSystemSettings(groupID int, fields types.DeviceSystemSettings) (types.DeviceSystemSettings, error) {
	if m.UpsertSystemSettingsFunc != nil {
		return m.UpsertSystemSettingsFunc(groupID, fields)
	}
	return types.DeviceSystemSettings{}, nil
}

func (m *TestMockDeviceSystemSettingsStore) DeleteSystemSettings(groupID int) error {
	if m.DeleteSystemSettingsFunc != nil {
		return m.DeleteSystemSettingsFunc(groupID)
	}
	return nil
}

func (m *TestMockDeviceSystemSettingsStore) ResolveEffectiveSystemSettings(groupID int) (types.EffectiveDeviceSystemSettings, error) {
	if m.ResolveEffectiveSystemSettingsFunc != nil {
		return m.ResolveEffectiveSystemSettingsFunc(groupID)
	}
	return types.EffectiveDeviceSystemSettings{}, nil
}

func (m *TestMockDeviceSystemSettingsStore) ResolveEffectiveSystemSettingsForDevice(deviceID int) (types.EffectiveDeviceSystemSettings, error) {
	if m.ResolveEffectiveSystemSettingsForDeviceFunc != nil {
		return m.ResolveEffectiveSystemSettingsForDeviceFunc(deviceID)
	}
	return types.EffectiveDeviceSystemSettings{}, nil
}

// TestMockDeviceSSHSettingsStore implements db.DeviceSSHSettingsStore for testing.
type TestMockDeviceSSHSettingsStore struct {
	GetSSHSettingsByGroupFunc                func(groupID int) (types.DeviceSSHSettings, error)
	UpsertSSHSettingsFunc                    func(groupID int, fields types.DeviceSSHSettings) (types.DeviceSSHSettings, error)
	DeleteSSHSettingsFunc                    func(groupID int) error
	ResolveEffectiveSSHSettingsFunc          func(groupID int) (types.EffectiveDeviceSSHSettings, error)
	ResolveEffectiveSSHSettingsForDeviceFunc func(deviceID int) (types.EffectiveDeviceSSHSettings, error)
}

func (m *TestMockDeviceSSHSettingsStore) GetSSHSettingsByGroup(groupID int) (types.DeviceSSHSettings, error) {
	if m.GetSSHSettingsByGroupFunc != nil {
		return m.GetSSHSettingsByGroupFunc(groupID)
	}
	return types.DeviceSSHSettings{}, nil
}

func (m *TestMockDeviceSSHSettingsStore) UpsertSSHSettings(groupID int, fields types.DeviceSSHSettings) (types.DeviceSSHSettings, error) {
	if m.UpsertSSHSettingsFunc != nil {
		return m.UpsertSSHSettingsFunc(groupID, fields)
	}
	return types.DeviceSSHSettings{}, nil
}

func (m *TestMockDeviceSSHSettingsStore) DeleteSSHSettings(groupID int) error {
	if m.DeleteSSHSettingsFunc != nil {
		return m.DeleteSSHSettingsFunc(groupID)
	}
	return nil
}

func (m *TestMockDeviceSSHSettingsStore) ResolveEffectiveSSHSettings(groupID int) (types.EffectiveDeviceSSHSettings, error) {
	if m.ResolveEffectiveSSHSettingsFunc != nil {
		return m.ResolveEffectiveSSHSettingsFunc(groupID)
	}
	return types.EffectiveDeviceSSHSettings{}, nil
}

func (m *TestMockDeviceSSHSettingsStore) ResolveEffectiveSSHSettingsForDevice(deviceID int) (types.EffectiveDeviceSSHSettings, error) {
	if m.ResolveEffectiveSSHSettingsForDeviceFunc != nil {
		return m.ResolveEffectiveSSHSettingsForDeviceFunc(deviceID)
	}
	return types.EffectiveDeviceSSHSettings{}, nil
}

// TestMockDeviceWirelessSettingsStore implements db.DeviceWirelessSettingsStore for testing.
type TestMockDeviceWirelessSettingsStore struct {
	GetWirelessSettingsByGroupFunc                func(groupID int) (types.DeviceWirelessSettings, error)
	UpsertWirelessSettingsFunc                    func(groupID int, fields types.DeviceWirelessSettings) (types.DeviceWirelessSettings, error)
	DeleteWirelessSettingsFunc                    func(groupID int) error
	ResolveEffectiveWirelessSettingsFunc          func(groupID int) (types.EffectiveDeviceWirelessSettings, error)
	ResolveEffectiveWirelessSettingsForDeviceFunc func(deviceID int) (types.EffectiveDeviceWirelessSettings, error)
}

func (m *TestMockDeviceWirelessSettingsStore) GetWirelessSettingsByGroup(groupID int) (types.DeviceWirelessSettings, error) {
	if m.GetWirelessSettingsByGroupFunc != nil {
		return m.GetWirelessSettingsByGroupFunc(groupID)
	}
	return types.DeviceWirelessSettings{}, nil
}

func (m *TestMockDeviceWirelessSettingsStore) UpsertWirelessSettings(groupID int, fields types.DeviceWirelessSettings) (types.DeviceWirelessSettings, error) {
	if m.UpsertWirelessSettingsFunc != nil {
		return m.UpsertWirelessSettingsFunc(groupID, fields)
	}
	return types.DeviceWirelessSettings{}, nil
}

func (m *TestMockDeviceWirelessSettingsStore) DeleteWirelessSettings(groupID int) error {
	if m.DeleteWirelessSettingsFunc != nil {
		return m.DeleteWirelessSettingsFunc(groupID)
	}
	return nil
}

func (m *TestMockDeviceWirelessSettingsStore) ResolveEffectiveWirelessSettings(groupID int) (types.EffectiveDeviceWirelessSettings, error) {
	if m.ResolveEffectiveWirelessSettingsFunc != nil {
		return m.ResolveEffectiveWirelessSettingsFunc(groupID)
	}
	return types.EffectiveDeviceWirelessSettings{}, nil
}

func (m *TestMockDeviceWirelessSettingsStore) ResolveEffectiveWirelessSettingsForDevice(deviceID int) (types.EffectiveDeviceWirelessSettings, error) {
	if m.ResolveEffectiveWirelessSettingsForDeviceFunc != nil {
		return m.ResolveEffectiveWirelessSettingsForDeviceFunc(deviceID)
	}
	return types.EffectiveDeviceWirelessSettings{}, nil
}

// TestMockAuthStore implements db.AuthStore for testing.
type TestMockAuthStore struct {
	CreateUserFunc        func(username, passwordHash, role string) (types.User, error)
	GetUserFunc           func(id int) (types.User, error)
	GetUserByUsernameFunc func(username string) (types.User, error)
	ListUsersFunc         func() ([]types.User, error)
	UpdateUserRoleFunc    func(id int, role string) error
	SetUserPasswordFunc   func(id int, passwordHash string) error
	DeleteUserFunc        func(id int) error
	HasAnyUserFunc        func() (bool, error)
	ValidatePasswordFunc  func(username, password string) (types.User, error)
	CreateAPITokenFunc    func(userID int, label string) (string, types.APIToken, error)
	ListAPITokensFunc     func(userID int) ([]types.APIToken, error)
	GetAPITokenFunc       func(id int) (types.APIToken, error)
	RevokeAPITokenFunc    func(id int) error
	ValidateAPITokenFunc  func(rawToken string) (types.User, types.APIToken, error)
	CreateSessionFunc     func(userID int) (types.Session, error)
	GetSessionFunc        func(id string) (types.Session, error)
	DeleteSessionFunc     func(id string) error
}

func (m *TestMockAuthStore) CreateUser(username, passwordHash, role string) (types.User, error) {
	if m.CreateUserFunc != nil {
		return m.CreateUserFunc(username, passwordHash, role)
	}
	return types.User{}, nil
}

func (m *TestMockAuthStore) GetUser(id int) (types.User, error) {
	if m.GetUserFunc != nil {
		return m.GetUserFunc(id)
	}
	return types.User{}, nil
}

func (m *TestMockAuthStore) GetUserByUsername(username string) (types.User, error) {
	if m.GetUserByUsernameFunc != nil {
		return m.GetUserByUsernameFunc(username)
	}
	return types.User{}, nil
}

func (m *TestMockAuthStore) ListUsers() ([]types.User, error) {
	if m.ListUsersFunc != nil {
		return m.ListUsersFunc()
	}
	return nil, nil
}

func (m *TestMockAuthStore) UpdateUserRole(id int, role string) error {
	if m.UpdateUserRoleFunc != nil {
		return m.UpdateUserRoleFunc(id, role)
	}
	return nil
}

func (m *TestMockAuthStore) SetUserPassword(id int, passwordHash string) error {
	if m.SetUserPasswordFunc != nil {
		return m.SetUserPasswordFunc(id, passwordHash)
	}
	return nil
}

func (m *TestMockAuthStore) DeleteUser(id int) error {
	if m.DeleteUserFunc != nil {
		return m.DeleteUserFunc(id)
	}
	return nil
}

func (m *TestMockAuthStore) HasAnyUser() (bool, error) {
	if m.HasAnyUserFunc != nil {
		return m.HasAnyUserFunc()
	}
	return false, nil
}

func (m *TestMockAuthStore) ValidatePassword(username, password string) (types.User, error) {
	if m.ValidatePasswordFunc != nil {
		return m.ValidatePasswordFunc(username, password)
	}
	return types.User{}, nil
}

func (m *TestMockAuthStore) CreateAPIToken(userID int, label string) (string, types.APIToken, error) {
	if m.CreateAPITokenFunc != nil {
		return m.CreateAPITokenFunc(userID, label)
	}
	return "", types.APIToken{}, nil
}

func (m *TestMockAuthStore) ListAPITokens(userID int) ([]types.APIToken, error) {
	if m.ListAPITokensFunc != nil {
		return m.ListAPITokensFunc(userID)
	}
	return nil, nil
}

func (m *TestMockAuthStore) GetAPIToken(id int) (types.APIToken, error) {
	if m.GetAPITokenFunc != nil {
		return m.GetAPITokenFunc(id)
	}
	return types.APIToken{}, nil
}

func (m *TestMockAuthStore) RevokeAPIToken(id int) error {
	if m.RevokeAPITokenFunc != nil {
		return m.RevokeAPITokenFunc(id)
	}
	return nil
}

func (m *TestMockAuthStore) ValidateAPIToken(rawToken string) (types.User, types.APIToken, error) {
	if m.ValidateAPITokenFunc != nil {
		return m.ValidateAPITokenFunc(rawToken)
	}
	return types.User{}, types.APIToken{}, nil
}

func (m *TestMockAuthStore) CreateSession(userID int) (types.Session, error) {
	if m.CreateSessionFunc != nil {
		return m.CreateSessionFunc(userID)
	}
	return types.Session{}, nil
}

func (m *TestMockAuthStore) GetSession(id string) (types.Session, error) {
	if m.GetSessionFunc != nil {
		return m.GetSessionFunc(id)
	}
	return types.Session{}, nil
}

func (m *TestMockAuthStore) DeleteSession(id string) error {
	if m.DeleteSessionFunc != nil {
		return m.DeleteSessionFunc(id)
	}
	return nil
}

// TestMockDeviceStaticIPStore implements db.DeviceStaticIPStore for testing.
type TestMockDeviceStaticIPStore struct {
	ListStaticIPsFunc    func(deviceID int) ([]types.DeviceStaticIP, error)
	ReplaceStaticIPsFunc func(deviceID int, ips []types.DeviceStaticIP) ([]types.DeviceStaticIP, error)
	ListAllStaticIPsFunc func() ([]types.DeviceStaticIP, error)
}

func (m *TestMockDeviceStaticIPStore) ListStaticIPs(deviceID int) ([]types.DeviceStaticIP, error) {
	if m.ListStaticIPsFunc != nil {
		return m.ListStaticIPsFunc(deviceID)
	}
	return []types.DeviceStaticIP{}, nil
}

func (m *TestMockDeviceStaticIPStore) ListAllStaticIPs() ([]types.DeviceStaticIP, error) {
	if m.ListAllStaticIPsFunc != nil {
		return m.ListAllStaticIPsFunc()
	}
	return []types.DeviceStaticIP{}, nil
}

func (m *TestMockDeviceStaticIPStore) ReplaceStaticIPs(deviceID int, ips []types.DeviceStaticIP) ([]types.DeviceStaticIP, error) {
	if m.ReplaceStaticIPsFunc != nil {
		return m.ReplaceStaticIPsFunc(deviceID, ips)
	}
	return ips, nil
}

// TestMockDeviceNetworkMACStore implements db.DeviceNetworkMACStore for testing.
type TestMockDeviceNetworkMACStore struct {
	ListNetworkMACsFunc    func(deviceID int) ([]types.DeviceNetworkMAC, error)
	ReplaceNetworkMACsFunc func(deviceID int, macs []types.DeviceNetworkMAC) ([]types.DeviceNetworkMAC, error)
}

func (m *TestMockDeviceNetworkMACStore) ListNetworkMACs(deviceID int) ([]types.DeviceNetworkMAC, error) {
	if m.ListNetworkMACsFunc != nil {
		return m.ListNetworkMACsFunc(deviceID)
	}
	return []types.DeviceNetworkMAC{}, nil
}

func (m *TestMockDeviceNetworkMACStore) ReplaceNetworkMACs(deviceID int, macs []types.DeviceNetworkMAC) ([]types.DeviceNetworkMAC, error) {
	if m.ReplaceNetworkMACsFunc != nil {
		return m.ReplaceNetworkMACsFunc(deviceID, macs)
	}
	return macs, nil
}

// TestMockWifiClientStore implements db.WifiClientStore for testing.
type TestMockWifiClientStore struct {
	AddWifiClientsFunc                  func(rows []types.WifiClient) error
	GetWifiClientsInRangeFunc           func(from, to time.Time) ([]types.WifiClient, error)
	GetWifiClientsInRangeForDevicesFunc func(deviceIDs []int, from, to time.Time) ([]types.WifiClient, error)
	GetEarliestWifiClientTimeFunc       func() (*time.Time, error)
	GetWifiClientCountsForDevicesFunc   func(deviceIDs []int) (map[int]int, error)
	DeleteWifiClientsOlderThanFunc      func(cutoff time.Time) (int64, error)
}

func (m *TestMockWifiClientStore) AddWifiClients(rows []types.WifiClient) error {
	if m.AddWifiClientsFunc != nil {
		return m.AddWifiClientsFunc(rows)
	}
	return nil
}

func (m *TestMockWifiClientStore) GetWifiClientsInRange(from, to time.Time) ([]types.WifiClient, error) {
	if m.GetWifiClientsInRangeFunc != nil {
		return m.GetWifiClientsInRangeFunc(from, to)
	}
	return []types.WifiClient{}, nil
}

func (m *TestMockWifiClientStore) GetWifiClientsInRangeForDevices(deviceIDs []int, from, to time.Time) ([]types.WifiClient, error) {
	if m.GetWifiClientsInRangeForDevicesFunc != nil {
		return m.GetWifiClientsInRangeForDevicesFunc(deviceIDs, from, to)
	}
	return []types.WifiClient{}, nil
}

func (m *TestMockWifiClientStore) GetEarliestWifiClientTime() (*time.Time, error) {
	if m.GetEarliestWifiClientTimeFunc != nil {
		return m.GetEarliestWifiClientTimeFunc()
	}
	return nil, nil
}

func (m *TestMockWifiClientStore) GetWifiClientCountsForDevices(deviceIDs []int) (map[int]int, error) {
	if m.GetWifiClientCountsForDevicesFunc != nil {
		return m.GetWifiClientCountsForDevicesFunc(deviceIDs)
	}
	return map[int]int{}, nil
}

func (m *TestMockWifiClientStore) DeleteWifiClientsOlderThan(cutoff time.Time) (int64, error) {
	if m.DeleteWifiClientsOlderThanFunc != nil {
		return m.DeleteWifiClientsOlderThanFunc(cutoff)
	}
	return 0, nil
}

// TestMockWifiSSIDStatStore implements db.WifiSSIDStatStore for testing.
type TestMockWifiSSIDStatStore struct {
	AddWifiSSIDStatsFunc                   func(rows []types.WifiSSIDStat) error
	GetLatestWifiSSIDStatBucketStartFunc   func(granularity string) (*time.Time, error)
	GetEarliestWifiSSIDStatBucketStartFunc func(granularity string) (*time.Time, error)
	GetWifiSSIDStatsInRangeFunc            func(granularity string, from, to time.Time) ([]types.WifiSSIDStat, error)
	GetWifiSSIDStatsForDevicesInRangeFunc  func(deviceIDs []int, granularity string, from, to time.Time) ([]types.WifiSSIDStat, error)
	DeleteWifiSSIDStatsOlderThanFunc       func(cutoff time.Time) (int64, error)
}

func (m *TestMockWifiSSIDStatStore) AddWifiSSIDStats(rows []types.WifiSSIDStat) error {
	if m.AddWifiSSIDStatsFunc != nil {
		return m.AddWifiSSIDStatsFunc(rows)
	}
	return nil
}

func (m *TestMockWifiSSIDStatStore) GetLatestWifiSSIDStatBucketStart(granularity string) (*time.Time, error) {
	if m.GetLatestWifiSSIDStatBucketStartFunc != nil {
		return m.GetLatestWifiSSIDStatBucketStartFunc(granularity)
	}
	return nil, nil
}

func (m *TestMockWifiSSIDStatStore) GetEarliestWifiSSIDStatBucketStart(granularity string) (*time.Time, error) {
	if m.GetEarliestWifiSSIDStatBucketStartFunc != nil {
		return m.GetEarliestWifiSSIDStatBucketStartFunc(granularity)
	}
	return nil, nil
}

func (m *TestMockWifiSSIDStatStore) GetWifiSSIDStatsInRange(granularity string, from, to time.Time) ([]types.WifiSSIDStat, error) {
	if m.GetWifiSSIDStatsInRangeFunc != nil {
		return m.GetWifiSSIDStatsInRangeFunc(granularity, from, to)
	}
	return []types.WifiSSIDStat{}, nil
}

func (m *TestMockWifiSSIDStatStore) GetWifiSSIDStatsForDevicesInRange(deviceIDs []int, granularity string, from, to time.Time) ([]types.WifiSSIDStat, error) {
	if m.GetWifiSSIDStatsForDevicesInRangeFunc != nil {
		return m.GetWifiSSIDStatsForDevicesInRangeFunc(deviceIDs, granularity, from, to)
	}
	return []types.WifiSSIDStat{}, nil
}

func (m *TestMockWifiSSIDStatStore) DeleteWifiSSIDStatsOlderThan(cutoff time.Time) (int64, error) {
	if m.DeleteWifiSSIDStatsOlderThanFunc != nil {
		return m.DeleteWifiSSIDStatsOlderThanFunc(cutoff)
	}
	return 0, nil
}

// TestMockFirmwareImageStore implements db.FirmwareImageStore for testing.
type TestMockFirmwareImageStore struct {
	CreateFirmwareImageFunc                  func(img types.FirmwareImage) (types.FirmwareImage, error)
	GetFirmwareImageByIDFunc                 func(id int) (types.FirmwareImage, error)
	GetFirmwareImageByModelVersionSourceFunc func(model, version, source string) (types.FirmwareImage, error)
	ListFirmwareImagesFunc                   func() ([]types.FirmwareImage, error)
	ListFirmwareImagesByModelFunc            func(model string) ([]types.FirmwareImage, error)
	DeleteFirmwareImageFunc                  func(id int) error
	CreateFirmwareDownloadTokenFunc          func(token string, firmwareImageID, deviceID int, expiresAt time.Time) (types.FirmwareDownloadToken, error)
	GetFirmwareDownloadTokenFunc             func(token string) (types.FirmwareDownloadToken, error)
	DeleteFirmwareDownloadTokenFunc          func(token string) error
	DeleteExpiredFirmwareDownloadTokensFunc  func(cutoff time.Time) (int64, error)
}

func (m *TestMockFirmwareImageStore) CreateFirmwareImage(img types.FirmwareImage) (types.FirmwareImage, error) {
	if m.CreateFirmwareImageFunc != nil {
		return m.CreateFirmwareImageFunc(img)
	}
	return types.FirmwareImage{}, nil
}

func (m *TestMockFirmwareImageStore) GetFirmwareImageByID(id int) (types.FirmwareImage, error) {
	if m.GetFirmwareImageByIDFunc != nil {
		return m.GetFirmwareImageByIDFunc(id)
	}
	return types.FirmwareImage{}, ErrNotFound
}

func (m *TestMockFirmwareImageStore) GetFirmwareImageByModelVersionSource(model, version, source string) (types.FirmwareImage, error) {
	if m.GetFirmwareImageByModelVersionSourceFunc != nil {
		return m.GetFirmwareImageByModelVersionSourceFunc(model, version, source)
	}
	return types.FirmwareImage{}, ErrNotFound
}

func (m *TestMockFirmwareImageStore) ListFirmwareImages() ([]types.FirmwareImage, error) {
	if m.ListFirmwareImagesFunc != nil {
		return m.ListFirmwareImagesFunc()
	}
	return []types.FirmwareImage{}, nil
}

func (m *TestMockFirmwareImageStore) ListFirmwareImagesByModel(model string) ([]types.FirmwareImage, error) {
	if m.ListFirmwareImagesByModelFunc != nil {
		return m.ListFirmwareImagesByModelFunc(model)
	}
	return []types.FirmwareImage{}, nil
}

func (m *TestMockFirmwareImageStore) DeleteFirmwareImage(id int) error {
	if m.DeleteFirmwareImageFunc != nil {
		return m.DeleteFirmwareImageFunc(id)
	}
	return nil
}

func (m *TestMockFirmwareImageStore) CreateFirmwareDownloadToken(token string, firmwareImageID, deviceID int, expiresAt time.Time) (types.FirmwareDownloadToken, error) {
	if m.CreateFirmwareDownloadTokenFunc != nil {
		return m.CreateFirmwareDownloadTokenFunc(token, firmwareImageID, deviceID, expiresAt)
	}
	return types.FirmwareDownloadToken{}, nil
}

func (m *TestMockFirmwareImageStore) GetFirmwareDownloadToken(token string) (types.FirmwareDownloadToken, error) {
	if m.GetFirmwareDownloadTokenFunc != nil {
		return m.GetFirmwareDownloadTokenFunc(token)
	}
	return types.FirmwareDownloadToken{}, ErrNotFound
}

func (m *TestMockFirmwareImageStore) DeleteFirmwareDownloadToken(token string) error {
	if m.DeleteFirmwareDownloadTokenFunc != nil {
		return m.DeleteFirmwareDownloadTokenFunc(token)
	}
	return nil
}

func (m *TestMockFirmwareImageStore) DeleteExpiredFirmwareDownloadTokens(cutoff time.Time) (int64, error) {
	if m.DeleteExpiredFirmwareDownloadTokensFunc != nil {
		return m.DeleteExpiredFirmwareDownloadTokensFunc(cutoff)
	}
	return 0, nil
}
