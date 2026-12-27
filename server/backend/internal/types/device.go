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
// ConnectID (see Design.md "Device Identity"), never by hardware.
//
// Doubles as the GORM model for the "devices" table (see internal/db); explicit
// gorm column tags everywhere because GORM's name-derivation is unreliable for
// abbreviations like MACAddress.
type Device struct {
	ID int `json:"id" gorm:"column:id;primaryKey"`
	// Name is a user-facing label, not an identifier; trimmed at creation (see
	// apiserver/device.HandleCreate), never required to be unique.
	Name      string    `json:"name" gorm:"column:name;not null"`
	ConnectID string    `json:"connect_id" gorm:"column:connect_id;uniqueIndex;not null"`
	CreatedAt time.Time `json:"created_at" gorm:"column:created_at"`

	// GroupID is never 0 in steady state (see internal/db.seedDefaultGroups and
	// InitDB's post-migrate backfill); 0 only appears transiently on a
	// freshly-migrated row before that backfill (IDs start at 1).
	GroupID int `json:"group_id" gorm:"column:group_id;not null;default:0;index"`

	// ConnectKeyHash is never serialized; read only via GetDeviceConnectKeyHash
	// (matching pre-GORM behavior of never including it in the general column list).
	ConnectKeyHash string `json:"-" gorm:"column:connect_key_hash;not null"`

	MACAddress string `json:"mac_address,omitempty" gorm:"column:mac_address;default:''"`

	// CPUCores is the reported logical-CPU count (0 until reported); load /
	// cores is the load percentage.
	CPUCores int `json:"cpu_cores,omitempty" gorm:"column:cpu_cores;not null;default:0"`

	// IPAddresses are the global-scope addresses the device last reported
	// (monitor.TypeIPAddresses), static or DHCP; JSON text, nil until reported.
	IPAddresses []DeviceIP `json:"ip_addresses,omitempty" gorm:"column:ip_addresses;serializer:json"`

	// StaticIPs are the addresses configured for this device
	// (types.DeviceStaticIP, without prefix length) - what the controller
	// applies, vs. IPAddresses (what the device reported). Computed on read,
	// never stored.
	StaticIPs []string `json:"static_ips,omitempty" gorm:"-"`

	// SSIDs are the Wi-Fi networks the device is configured to broadcast
	// (deviceconfig.Renderer.SSIDs) - computed on read, never stored.
	SSIDs []DeviceSSID `json:"ssids,omitempty" gorm:"-"`

	// Comment is free user text about the device (multi-line); never touched by
	// the device itself.
	Comment string `json:"comment,omitempty" gorm:"column:comment;not null;default:''"`

	LastHeartbeatAt     *time.Time `json:"last_heartbeat_at,omitempty" gorm:"column:last_heartbeat_at"`
	LastHeartbeatUptime int64      `json:"last_heartbeat_uptime,omitempty" gorm:"column:last_heartbeat_uptime;default:0"`
	LastHeartbeatMemRaw string     `json:"last_heartbeat_mem,omitempty" gorm:"column:last_heartbeat_mem;default:''"`

	// LastConfigUpdateAt is when the device last reported a config update as
	// succeeded ("finished" task status) - nil until one has. Its own column,
	// since the retention job purges tasks rows.
	LastConfigUpdateAt *time.Time `json:"last_config_update_at,omitempty" gorm:"column:last_config_update_at"`
	// LastConfigHash fingerprints that update's files (deviceconfig.Hash),
	// compared against a fresh render to tell if the config is still up to date.
	LastConfigHash string `json:"-" gorm:"column:last_config_hash;default:''"`
	// ConfigStatus is computed on read (deviceconfig.Status*), never stored.
	ConfigStatus string `json:"config_status,omitempty" gorm:"-"`

	// Online/LastOnlineChangeAt are the current-state half of Roadmap.md B11; the
	// history half is OnlineTransition. Set by mqttservice's
	// OnConnectAuthenticate/OnDisconnect (except session-takeover) and, as a
	// safety net for a never-observed disconnect, internal/cleanup's
	// online-heartbeat-fallback. Writers are idempotent
	// (SetDeviceOnline/SetDeviceOffline), so a transition is never double-written.
	Online             bool       `json:"online" gorm:"column:online;not null;default:false;index"`
	LastOnlineChangeAt *time.Time `json:"last_online_change_at,omitempty" gorm:"column:last_online_change_at"`

	// Model is the reported hardware-model string ("hardware-model" task),
	// matching a key in internal/config/openwrt_models. nil = "unlinked"
	// (unreported or unsupported, see mqttservice.recordHardwareModel), and
	// unmanaged: no config-update may be dispatched (HandleCreateConfig rejects
	// it) since there's no per-model hardware info to resolve templates against.
	// Monitoring is unaffected.
	Model *string `json:"model,omitempty" gorm:"column:model"`

	// FirmwareVersion is the OpenWrt release the device last reported
	// ("release.version"), recorded with the model link; empty until reported.
	FirmwareVersion string `json:"firmware_version,omitempty" gorm:"column:firmware_version;not null;default:''"`

	// AgentVersion is the controller-agent package version the device last
	// reported (heartbeat's `v`), stored by mqttservice.recordAgentVersion;
	// empty until reported.
	AgentVersion string `json:"agent_version,omitempty" gorm:"column:agent_version;not null;default:''"`

	// BootstrapVersion is the controller-agent-bootstrap package version the
	// device last reported (heartbeat's `bv`), stored by
	// mqttservice.recordBootstrapVersion; empty until reported. Info-only (the
	// bootstrap is deliberately not version-pinned, so there's no compatibility
	// classification).
	BootstrapVersion string `json:"bootstrap_version,omitempty" gorm:"column:bootstrap_version;not null;default:''"`

	// ApkPinVersion is the agent compatibility line (internal/agent.ExpectedVersion,
	// e.g. "1.2") the device's /etc/apk/world constraint was last re-pinned to.
	// Recorded by mqttservice when an apk-pin task finishes; internal/apkpin
	// compares it against agent.ExpectedVersion to decide if a re-pin is still
	// owed (empty = never re-pinned). Internal-only, never surfaced to the WebUI.
	ApkPinVersion string `json:"-" gorm:"column:apk_pin_version;not null;default:''"`

	// FirmwareStatus classifies FirmwareVersion against the latest stable release
	// (internal/firmware.Classify); computed on read, empty = unknown.
	FirmwareStatus string `json:"firmware_status,omitempty" gorm:"-"`

	// AgentStatus classifies AgentVersion against the expected controller-agent
	// version (internal/agent.Classify); computed on read, empty = unknown.
	AgentStatus string `json:"agent_status,omitempty" gorm:"-"`

	// BootstrapStatus classifies BootstrapVersion against the newest known
	// controller-agent-bootstrap version (internal/agent.ClassifyBootstrap);
	// computed on read, empty = unknown. Info-only (the bootstrap is deliberately
	// not version-pinned, so there's no compatibility line).
	BootstrapStatus string `json:"bootstrap_status,omitempty" gorm:"-"`

	// ActiveTask is the kind of an in-flight reboot/upgrade task
	// ("upgrade"/"reboot") - computed on read, never stored. The WebUI greys out
	// action buttons while set; empty = none.
	ActiveTask string `json:"active_task,omitempty" gorm:"-"`

	// WifiClientCount is the client count in the most recent wifi-clients sample -
	// computed on read, never stored; nil until the task has run, "0" via a presence row.
	WifiClientCount *int `json:"wifi_client_count,omitempty" gorm:"-"`
}

// DeviceOnboarding is returned once, right after creation, carrying the secret
// material the device needs to authenticate.
type DeviceOnboarding struct {
	Device
	ConnectKey string `json:"connect_key"`
	CACertPEM  string `json:"ca_cert_pem"`
	ClientCert string `json:"client_cert_pem"`
	ClientKey  string `json:"client_key_pem"`
}

// RevokedCertificate records a connect_id whose client cert must be rejected -
// written at device-deletion time, in its own table so it survives the device
// row (client certs are valid 30 years, internal/pki). Checked at the TLS
// handshake (mqttservice.VerifyPeerCertificate), not just the app-level
// connect_id/connect_key check.
type RevokedCertificate struct {
	ID        int       `json:"id" gorm:"column:id;primaryKey"`
	ConnectID string    `json:"connect_id" gorm:"column:connect_id;uniqueIndex;not null"`
	RevokedAt time.Time `json:"revoked_at" gorm:"column:revoked_at;not null"`
}
