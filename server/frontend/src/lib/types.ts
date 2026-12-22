// Mirrors server/backend/internal/types/*.go's JSON shapes - keep in sync
// by hand (no shared schema/codegen yet).

// deviceconfig.Status* - computed by the backend on every device read.
export type ConfigStatus = 'up_to_date' | 'outdated' | 'unknown' | 'unmanaged';

// internal/firmware.Status - computed by the backend on every device read
// (firmware version vs the latest stable OpenWrt release).
export type FirmwareStatus = 'up-to-date' | 'update-available' | 'outdated' | 'very-old';

// internal/agent.Status - computed by the backend on every device read
// (agent package version vs the version this controller release expects).
export type AgentStatus = 'up-to-date' | 'update-available' | 'outdated' | 'very-old';

// GET /api/firmware - the latest stable OpenWrt release the backend knows about,
// plus the full list of available releases (newest first, release-candidates
// excluded) the firmware registry offers when fetching an image.
export interface FirmwareInfo {
	latest_stable: string;
	versions: string[];
}

// types.FirmwareImage - one cached firmware image on the controller.
export interface FirmwareImage {
	id: number;
	model: string;
	version: string;
	source: 'download.openwrt.org' | 'uploaded';
	source_url?: string;
	comment?: string;
	sha256: string;
	size_bytes: number;
	cached_at: string;
	created_at: string;
}

// GET /api/firmware-images/available/{model} - the selection-UI source.
export interface FirmwareImageAvailable {
	model: string;
	latest_stable: string;
	images: FirmwareImage[];
}

// GET /api/agent - the controller-agent version this controller release expects.
export interface AgentInfo {
	expected_version: string;
}

export interface DeviceIP {
	interface: string;
	address: string;
	prefix?: number;
	family: 'ipv4' | 'ipv6';
}

// A Wi-Fi network the device is configured to broadcast (the device's group's wireless settings, on the radios it has).
export interface DeviceSSID {
	ssid: string;
	bands: ('2g' | '5g' | '6g')[];
	vlan_id?: number; // the VLAN's ID; unset = untagged
	hidden?: boolean;
}

export interface Device {
	id: number;
	name: string;
	connect_id: string;
	group_id: number;
	mac_address?: string;
	comment?: string;
	ip_addresses?: DeviceIP[];
	static_ips?: string[]; // configured, without the prefix length
	ssids?: DeviceSSID[];
	cpu_cores?: number;
	last_heartbeat_at?: string;
	last_config_update_at?: string;
	last_online_change_at?: string;
	online?: boolean;
	config_status?: ConfigStatus;
	last_heartbeat_uptime?: number;
	last_heartbeat_mem?: string;
	model?: string;
	firmware_version?: string; // OpenWrt release version the device reported
	firmware_status?: FirmwareStatus; // firmware vs the latest stable OpenWrt release
	agent_version?: string; // controller-agent package version the device reported
	agent_status?: AgentStatus; // agent version vs the version this controller expects
	active_task?: 'upgrade' | 'reboot'; // an in-flight reboot/upgrade task locks the action buttons
	wifi_client_count?: number; // connected Wi-Fi clients (latest wifi-clients task)
	created_at: string;
}

export interface DeviceOnboarding extends Device {
	connect_key: string;
	ca_cert_pem: string;
	client_cert_pem: string;
	client_key_pem: string;
	onboarding_command: string;
	onboarding_blob: string; // the base64-encrypted config blob, for manual setup
	repo_url_set: boolean; // true when the operator runs a custom/local repo (OWC_REPO_URL is set)
}

export interface Group {
	id: number;
	parent_id: number | null;
	pretty_name: string;
	is_default: boolean;
	created_at: string;
	/** Settings categories this group itself overrides (general/network/system/ssh/wireless). */
	overrides?: string[];
}

// GlobalSystemSettings is a true singleton (server/backend's
// types.GlobalSystemSettings) - no group_id, unlike every other settings
// kind. device_onboarding_passphrase itself is never present (the backend
// excludes it from JSON entirely - see GlobalSystemSettingsResponse's
// device_onboarding_passphrase_set for how the WebUI knows it's configured
// without ever seeing its value).
export interface GlobalSystemSettings {
	id: number;
	created_at: string;
	device_controller_endpoint: string | null;
	device_controller_port: number | null;
	repo_mirror: string | null;
	repo_url: string | null;
	repo_ca_file: string | null;
	repo_signing_pubkey: string | null;
}

// GlobalSystemSettingsResponse is GET /api/settings/global_system's actual
// shape (settings.GlobalSystemGetResponse): the raw overrides above, plus
// computed fields the settings page uses to warn before a blocked
// onboarding attempt.
export interface GlobalSystemSettingsResponse extends GlobalSystemSettings {
	device_onboarding_passphrase_set: boolean;
	effective_device_controller_endpoint: string;
	effective_device_controller_port: number;
	onboarding_blocked: boolean;
	device_controller_endpoint_env_set: boolean;
	device_controller_port_env_set: boolean;
	device_onboarding_passphrase_env_set: boolean;
	effective_repo_mirror: string;
	effective_repo_url: string;
	effective_repo_ca_file: string;
	effective_repo_signing_pubkey: string;
	repo_mirror_env_set: boolean;
	repo_url_env_set: boolean;
	repo_ca_file_env_set: boolean;
	repo_signing_pubkey_env_set: boolean;
	repo_mirror_options: string[];
}

export interface GeneralSettings {
	id: number;
	group_id: number;
	created_at: string;
	monitor_interval_seconds: number | null;
	stats_retention_hours: number | null;
}

export interface EffectiveGeneralSettings {
	monitor_interval_seconds: number;
	stats_retention_hours: number;
}

export interface VLAN {
	uid: string;
	vid: number;
	ip_dhcp: boolean;
	name?: string; // optional controller-side label; empty = fall back to "VLAN {vid}"
	description?: string;
}

// GET /api/groups/{id}/settings/device_network: a group's own overrides.
// vlans null / untagged_dhcp null = inherit from the nearest ancestor.
export interface NetworkSettings {
	group_id: number;
	vlans: VLAN[] | null;
	untagged_dhcp: boolean | null;
}

// types.UntaggedVLANUID - stands for the untagged network wherever a VLAN is referenced by uid.
export const UNTAGGED_VLAN_UID = 'untagged';

export interface StaticIP {
	vlan_uid: string; // a VLAN's uid, or UNTAGGED_VLAN_UID
	address: string; // IPv4 CIDR
	gateway?: string;
	dns?: string[];
}

export interface NetworkMAC {
	vlan_uid: string; // a VLAN's uid, or UNTAGGED_VLAN_UID
	mac: string; // colon-separated, lowercase
}

// GET /api/settings/network/{group|device}/{id}
export interface EffectiveNetworkSettings {
	vlans: VLAN[];
	untagged_dhcp: boolean;
	static_ips?: StaticIP[];
	network_macs?: NetworkMAC[];
}

// GET /api/stats_device/{id}/sawtooth/{metric}: a compressed turning-point
// history of a resetting counter (uptime) - see types.StatSawtooth.
export interface SawtoothPoint {
	value: number;
	recorded_at: string;
}

export interface SawtoothResponse {
	device_id: number;
	metric_type: string;
	points: SawtoothPoint[];
}

// config.TASK_STATUS_* - see internal/config/hardcoded.go.
export type TaskStatus =
	| 'queued'
	| 'dispatched'
	| 'received'
	| 'started'
	| 'verifying'
	| 'upgrading'
	| 'finished'
	| 'failed'
	| 'timed_out'
	| 'failed_rolled_back';

export const TASK_STATUSES_IN_PROGRESS: TaskStatus[] = [
	'queued',
	'dispatched',
	'received',
	'started',
	'verifying',
	'upgrading'
];

// Task is the full shape server/backend's types.Task/GET /api/tasks/{task_id}
// return - e.g. right after POST /api/devices/{id}/tasks, to poll the task
// it just created by task_id.
export interface Task {
	id: number;
	task_id: string;
	device_id: number;
	kind: 'generic' | 'config' | 'system_upgrade';
	payload: string;
	monitor_type?: string;
	status: TaskStatus;
	events: string;
	created_at: string;
	updated_at: string;
}

// TaskListItem is GET /api/devices/{id}/tasks's trimmed per-item shape
// (task.TaskListItem) - a table-view row, not a per-task detail lookup, so
// task_id/device_id/payload/created_at are all omitted: task_id is only
// ever needed to poll a single task right after dispatching it (Task
// above, from the POST response), device_id is already implied by which
// device's list this is, and payload/created_at add nothing this view
// needs over kind/monitor_type/updated_at.
export const ALL_TASK_STATUSES: TaskStatus[] = [
	'queued',
	'dispatched',
	'received',
	'started',
	'verifying',
	'upgrading',
	'finished',
	'failed',
	'failed_rolled_back',
	'timed_out'
];

export interface TaskListItem {
	id: number;
	kind: 'generic' | 'config' | 'system_upgrade';
	monitor_type?: string;
	command?: string; // an ad-hoc generic task's shell command (e.g. "reboot")
	category: 'monitoring' | 'management';
	status: TaskStatus;
	events: string;
	updated_at: string;
}

// GET /api/devices/{id}/tasks: one page of a device's task history, newest first.
export interface TaskPage {
	tasks: TaskListItem[];
	total: number; // every task matching the filters, not just this page
	has_more: boolean;
	next_before?: number; // the cursor of the next, older page
	types: string[]; // the task types of the requested category
	category_totals: { monitoring: number; management: number };
}

export interface APIToken {
	id: number;
	user_id: number;
	label: string;
	created_at: string;
	last_used_at?: string;
	revoked: boolean;
}

// internal/types.User role - see internal/types/auth.go (Roadmap.md F3).
export type UserRole = 'admin' | 'read-write' | 'read-only';

// internal/types.User - the admin-only user-management API's row shape
// (PasswordHash is never serialized).
export interface User {
	id: number;
	username: string;
	role: UserRole;
	created_at: string;
}

// GET /a/session - the current session's user (for role-aware UI).
export interface SessionInfo {
	username: string;
	role: UserRole;
}

export interface MessageResponse {
	message: string;
}

// GET /api/groups/{id}/settings/device_system: a group's own overrides; null = inherit.
export interface SystemSettings {
	group_id: number;
	timezone: string | null;
	timezone_name: string | null;
	urandom_seed_file: string | null;
	require_console_login: boolean | null;
	syslog_forwarding: boolean | null;
	syslog_protocol: string | null;
	syslog_server_ip: string | null;
	syslog_server_port: number | null;
	syslog_prefix: string | null;
	syslog_tcp_trailer_null: boolean | null;
	log_level_kernel: number | null;
	log_level_cron: number | null;
	timeservers: string[] | null;
}

// GET /api/settings/system/group/{id}: what the group ends up with.
export interface EffectiveSystemSettings {
	timezone: string;
	timezone_name: string;
	urandom_seed_file: string;
	require_console_login: boolean;
	syslog_forwarding: boolean;
	syslog_protocol: string;
	syslog_server_ip: string;
	syslog_server_port: number;
	syslog_prefix: string;
	syslog_tcp_trailer_null: boolean;
	log_level_kernel: number;
	log_level_cron: number;
	timeservers: string[];
}

// GET /api/groups/{id}/settings/device_ssh: a group's own SSH (dropbear)
// overrides; null = inherit. authorized_keys: [] is an override too - the
// controller then manages the device's authorized_keys file with no keys.
export interface SSHSettings {
	group_id: number;
	enabled: boolean | null;
	port: number | null;
	password_auth: boolean | null;
	root_password_auth: boolean | null;
	authorized_keys: string[] | null;
}

// GET /api/settings/ssh/group/{id}: what the group ends up with.
// authorized_keys null = no group manages the file (the device's own stays).
export interface EffectiveSSHSettings {
	enabled: boolean;
	port: number;
	password_auth: boolean;
	root_password_auth: boolean;
	authorized_keys: string[] | null;
}

export interface Wifi {
	uid: string;
	wifi_2g: boolean | null;
	wifi_5g: boolean | null;
	wifi_6g: boolean | null;
	network_untagged: boolean | null;
	network_vlan_uid: string | null;
	isolate: boolean | null;
	usteer: boolean | null;
	ssid: string;
	hidden: boolean | null;
	encryption: string | null;
	key: string;
	mac_filter_type: string | null;
	mac_filter_list: string[] | null;
}

// GET /api/groups/{id}/settings/device_wireless: a group's own overrides; null = inherit.
export interface WirelessSettings {
	group_id: number;
	country_code: string | null;
	log_level: number | null;
	wifi_2g_disabled: boolean | null;
	wifi_2g_ht_mode: string | null;
	wifi_2g_channels: number[] | null;
	wifi_5g_disabled: boolean | null;
	wifi_5g_ht_mode: string | null;
	wifi_5g_channels: number[] | null;
	wifi_6g_disabled: boolean | null;
	wifi_6g_ht_mode: string | null;
	wifi_6g_channels: number[] | null;
	usteer_enabled: boolean | null;
	usteer_load_balancing_threshold: number | null;
	usteer_band_steering_threshold: number | null;
	usteer_roam_scan_snr: number | null;
	usteer_roam_trigger_snr: number | null;
	usteer_signal_diff_threshold: number | null;
	wifis: Wifi[] | null;
}

// GET /api/settings/wireless/group/{id}
export interface EffectiveWirelessSettings {
	country_code: string;
	log_level: number;
	wifi_2g_disabled: boolean;
	wifi_2g_ht_mode: string;
	wifi_2g_channels: number[] | null;
	wifi_5g_disabled: boolean;
	wifi_5g_ht_mode: string;
	wifi_5g_channels: number[] | null;
	wifi_6g_disabled: boolean;
	wifi_6g_ht_mode: string;
	wifi_6g_channels: number[] | null;
	usteer_enabled: boolean;
	usteer_load_balancing_threshold: number;
	usteer_band_steering_threshold: number;
	usteer_roam_scan_snr: number;
	usteer_roam_trigger_snr: number;
	usteer_signal_diff_threshold: number;
	wifis: Wifi[] | null;
}
