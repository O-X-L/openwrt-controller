package types

import "time"

// DeviceIP is one address the device reported for one of its interfaces.
type DeviceIP struct {
	Interface string `json:"interface"`        // e.g. "br-lan"
	Address   string `json:"address"`          // without the prefix length
	Prefix    int    `json:"prefix,omitempty"` // prefix length
	Family    string `json:"family"`           // "ipv4" or "ipv6"
}

// DeviceSSID is one Wi-Fi network a device is configured to broadcast.
type DeviceSSID struct {
	SSID   string   `json:"ssid"`
	Bands  []string `json:"bands"`             // "2g", "5g", "6g": the radios it actually runs on
	VLANID int      `json:"vlan_id,omitempty"` // the VLAN's ID; 0 = untagged
	Hidden bool     `json:"hidden,omitempty"`
}

// Device is an onboarded OpenWRT device. Identity is fully defined by
// ConnectID (see Design.md's "Device Identity" section) - never by hardware.
//
// Doubles as the GORM model for the "devices" table (see internal/db) -
// every field carries an explicit gorm column tag rather than relying on
// GORM's name-derivation heuristics, which are unreliable for abbreviations
// like MACAddress.
type Device struct {
	ID int `json:"id" gorm:"column:id;primaryKey"`
	// Name is a user-facing label, not an identifier. It is never empty and
	// is trimmed of leading/trailing whitespace at creation (see
	// apiserver/device.HandleCreate); it is not required to be unique.
	Name      string    `json:"name" gorm:"column:name;not null"`
	ConnectID string    `json:"connect_id" gorm:"column:connect_id;uniqueIndex;not null"`
	CreatedAt time.Time `json:"created_at" gorm:"column:created_at"`

	// GroupID is never 0 in steady state - see internal/db.seedDefaultGroups
	// and InitDB's post-migrate backfill. 0 only ever appears transiently on
	// a freshly-migrated pre-existing row, immediately overwritten by that
	// backfill (0 is never a real group ID; IDs start at 1).
	GroupID int `json:"group_id" gorm:"column:group_id;not null;default:0;index"`

	// ConnectKeyHash is never serialized to JSON - it's only ever read via
	// the dedicated GetDeviceConnectKeyHash store method, matching the
	// pre-GORM behavior of never including it in the general column list.
	ConnectKeyHash string `json:"-" gorm:"column:connect_key_hash;not null"`

	MACAddress string `json:"mac_address,omitempty" gorm:"column:mac_address;default:''"`

	// CPUCores is the number of (logical) CPUs the device reported - 0 until
	// it has. What turns a load average into a load percentage: load / cores.
	CPUCores int `json:"cpu_cores,omitempty" gorm:"column:cpu_cores;not null;default:0"`

	// IPAddresses are the global-scope addresses the device last reported
	// (monitor.TypeIPAddresses) - static or DHCP-assigned, it does not matter
	// where they came from. Stored as JSON text; nil until it has reported.
	IPAddresses []DeviceIP `json:"ip_addresses,omitempty" gorm:"column:ip_addresses;serializer:json"`

	// StaticIPs are the addresses configured for this device
	// (types.DeviceStaticIP, without the prefix length) - what the controller
	// will apply, as opposed to IPAddresses, what the device reported.
	// Computed on read, never stored here.
	StaticIPs []string `json:"static_ips,omitempty" gorm:"-"`

	// SSIDs are the Wi-Fi networks the device is configured to broadcast
	// (deviceconfig.Renderer.SSIDs) - computed on read, never stored.
	SSIDs []DeviceSSID `json:"ssids,omitempty" gorm:"-"`

	// Comment is free text a user keeps about the device (multi-line); never
	// touched by the device itself.
	Comment string `json:"comment,omitempty" gorm:"column:comment;not null;default:''"`

	LastHeartbeatAt     *time.Time `json:"last_heartbeat_at,omitempty" gorm:"column:last_heartbeat_at"`
	LastHeartbeatUptime int64      `json:"last_heartbeat_uptime,omitempty" gorm:"column:last_heartbeat_uptime;default:0"`
	LastHeartbeatMemRaw string     `json:"last_heartbeat_mem,omitempty" gorm:"column:last_heartbeat_mem;default:''"`

	// LastConfigUpdateAt is when the device last reported a config update
	// as succeeded (task status "finished": applied and verified, or
	// nothing to change) - nil until one has. A column of its own rather
	// than derived from the tasks table, whose rows the retention job
	// purges.
	LastConfigUpdateAt *time.Time `json:"last_config_update_at,omitempty" gorm:"column:last_config_update_at"`
	// LastConfigHash fingerprints the files of that update
	// (deviceconfig.Hash) - compared against what would be rendered now to
	// tell whether the device's config is still up to date.
	LastConfigHash string `json:"-" gorm:"column:last_config_hash;default:''"`
	// ConfigStatus is computed on read (deviceconfig.Status*), never stored.
	ConfigStatus string `json:"config_status,omitempty" gorm:"-"`

	// Online/LastOnlineChangeAt are the current-state half of Roadmap.md's B11 (device
	// online/offline tracking); the history half is OnlineTransition. Online defaults to
	// false (a fresh device hasn't connected yet). Set true by mqttservice's
	// OnConnectAuthenticate; set false by OnDisconnect (except a session-takeover) or, as
	// a safety net for a never-observed disconnect, by internal/cleanup's
	// online-heartbeat-fallback job. Both writers are idempotent (db.DeviceStore.
	// SetDeviceOnline/SetDeviceOffline), so a transition is never double-written.
	Online             bool       `json:"online" gorm:"column:online;not null;default:false;index"`
	LastOnlineChangeAt *time.Time `json:"last_online_change_at,omitempty" gorm:"column:last_online_change_at"`

	// Model is the hardware-model string the device reported (the "hardware-model" task),
	// exactly matching a key in internal/config/openwrt_models' lookup. nil means "unlinked"
	// - not reported yet, or reported an unsupported model (mqttservice.recordHardwareModel).
	//
	// nil means *unmanaged*: no config-update may be dispatched (HandleCreateConfig rejects
	// it) since there's no per-model hardware info to resolve the templates against.
	// Monitoring is unaffected - unmanaged only restricts config-changes.
	Model *string `json:"model,omitempty" gorm:"column:model"`

	// FirmwareVersion is the OpenWrt release the device last reported ("release.version"),
	// recorded alongside the model link. Empty until it has reported.
	FirmwareVersion string `json:"firmware_version,omitempty" gorm:"column:firmware_version;not null;default:''"`

	// AgentVersion is the controller-agent package version the device last reported
	// (heartbeat's `v`), stored by mqttservice.recordAgentVersion. Empty until reported.
	AgentVersion string `json:"agent_version,omitempty" gorm:"column:agent_version;not null;default:''"`

	// ApkPinVersion is the agent compatibility line (internal/agent.ExpectedVersion,
	// e.g. "1.2") the device's /etc/apk/world constraint was last re-pinned to.
	// Recorded by mqttservice when an apk-pin task finishes; compared against
	// agent.ExpectedVersion by internal/apkpin to decide whether a re-pin is
	// still owed (empty = never re-pinned, so a fresh device reads as stale).
	// Internal-only, never surfaced to the WebUI.
	ApkPinVersion string `json:"-" gorm:"column:apk_pin_version;not null;default:''"`

	// FirmwareStatus classifies FirmwareVersion against the latest stable release
	// (internal/firmware.Classify) - computed on read. Empty = unknown.
	FirmwareStatus string `json:"firmware_status,omitempty" gorm:"-"`

	// AgentStatus classifies AgentVersion against the controller-agent version this release
	// expects (internal/agent.Classify) - computed on read. Empty = unknown.
	AgentStatus string `json:"agent_status,omitempty" gorm:"-"`

	// ActiveTask is the kind of an in-flight reboot/upgrade task ("upgrade" /
	// "reboot") - computed on read, never stored. The WebUI greys out a device's
	// action buttons while it is set. Empty = none.
	ActiveTask string `json:"active_task,omitempty" gorm:"-"`

	// WifiClientCount is the number of clients in the most recent wifi-clients sample -
	// computed on read, never stored. nil until the task has run; "0" via a presence row.
	WifiClientCount *int `json:"wifi_client_count,omitempty" gorm:"-"`
}

// DeviceOnboarding is only ever returned once, right after creation - it
// carries the secret material the device needs to authenticate.
type DeviceOnboarding struct {
	Device
	ConnectKey string `json:"connect_key"`
	CACertPEM  string `json:"ca_cert_pem"`
	ClientCert string `json:"client_cert_pem"`
	ClientKey  string `json:"client_key_pem"`
}

// RevokedCertificate records a connect_id whose client cert must be rejected going
// forward - written at device-deletion time, in its own table so the record survives the
// device row. Client certs are valid 30 years (internal/pki), so this must outlive deletion
// that long - checked at the TLS handshake (mqttservice.VerifyPeerCertificate), not just the
// app-level connect_id/connect_key check.
type RevokedCertificate struct {
	ID        int       `json:"id" gorm:"column:id;primaryKey"`
	ConnectID string    `json:"connect_id" gorm:"column:connect_id;uniqueIndex;not null"`
	RevokedAt time.Time `json:"revoked_at" gorm:"column:revoked_at;not null"`
}
