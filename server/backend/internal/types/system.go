package types

import "time"

// GlobalSystemSettings is a true singleton - exactly one row for the whole
// controller installation (see internal/db's globalSystemSettingsID) -
// unlike every other settings kind in this package, which is per-group with
// nil-means-inherit overrides. This configures the controller itself: what
// a device's onboarding command tells it to connect to, and the passphrase
// used to encrypt that command's config blob (internal/onboarding.
// BuildOnboardingCommand) - not per-device-group OpenWRT config.
//
// Every field is a pointer, same nil-means-not-set convention as every
// other settings kind - except here nil doesn't mean "inherit from a
// parent group," it means "fall back to the corresponding env var, if the
// env var is itself set - otherwise the hardcoded default" (see
// EffectiveGlobalSystemSettings / db.GlobalSystemSettingsStore.
// ResolveEffectiveGlobalSystemSettings for the full precedence - unlike
// every other settings kind, a non-nil field here can still be overridden:
// the env var wins over it whenever the operator actually configured that
// env var). A row need not exist at all until an operator overrides
// something via PUT /api/settings/global_system - same as a per-group
// settings row.
type GlobalSystemSettings struct {
	ID        int       `json:"id" gorm:"column:id;primaryKey"`
	CreatedAt time.Time `json:"created_at" gorm:"column:created_at"`

	// DeviceOnboardingPassphrase encrypts the onboarding command's config
	// blob (client/setup.sh prompts the operator for it interactively at
	// onboarding time - it's never itself embedded in the generated
	// command). Deliberately excluded from JSON: it's a secret the operator
	// sets and is expected to already know, not something a GET should ever
	// echo back - matching this codebase's existing style of never
	// returning a hash/raw-secret on read (see Device.ConnectKeyHash,
	// APIToken).
	DeviceOnboardingPassphrase *string `json:"-" gorm:"column:device_onboarding_passphrase"`
	// DeviceControllerEndpoint - dns name or IP - is what the onboarding
	// command tells the device to connect to (embedded as the config
	// blob's "server" field).
	DeviceControllerEndpoint *string `json:"device_controller_endpoint" gorm:"column:device_controller_endpoint"`
	// DeviceControllerPort is the embedded MQTT broker's device-facing
	// port (internal/mqttservice.EmbeddedBroker, OWC_MQTT_LISTENER default
	// 8883) - not the HTTPS API port devices never talk to directly.
	DeviceControllerPort *int `json:"device_controller_port" gorm:"column:device_controller_port"`

	// RepoMirror selects which public apk-repository mirror to use when no
	// custom repo URL is set (OWC_REPO_MIRROR): "github" (default) or
	// "codeberg" or "oxl.app". Only consulted when RepoURL is nil.
	RepoMirror *string `json:"repo_mirror" gorm:"column:repo_mirror"`
	// RepoURL is the base URL of the agent apk repo devices fetch from
	// (OWC_REPO_URL). When set it overrides the public mirror entirely -
	// the knob for a custom/local apk-repository.
	RepoURL *string `json:"repo_url" gorm:"column:repo_url"`
	// RepoCAFile is the path to the CA certificate the custom repository is
	// served with when it isn't the controller's root CA (OWC_REPO_CA_FILE);
	// the onboarding command embeds it as the repo's trust anchor.
	RepoCAFile *string `json:"repo_ca_file" gorm:"column:repo_ca_file"`
	// RepoSigningPubkeyB64 is the base64 apk repo-signing public key to
	// trust (OWC_REPO_SIGNING_PUBKEY), overriding the public-repository
	// default. Only needed for a custom repository that re-signs its own
	// packages (a plain mirror keeps the project key).
	RepoSigningPubkeyB64 *string `json:"repo_signing_pubkey" gorm:"column:repo_signing_pubkey"`
}

// EffectiveGlobalSystemSettings is GlobalSystemSettings fully resolved -
// every field guaranteed populated: the corresponding env var if the
// operator actually set it (config.IsDeviceControllerEndpointSetViaEnv/
// PortSetViaEnv/IsDeviceOnboardingPassphraseSetViaEnv), else the DB
// override if one exists, else the hardcoded default (config.
// GetDeviceControllerEndpoint/Port/GetDeviceOnboardingPassphrase's own
// fallback) - what internal/onboarding actually needs to build a device's
// config blob. Deliberately the reverse of every other settings kind's own
// precedence (there, a DB override always wins over its env var fallback) -
// see db.GlobalSystemSettingsStore.ResolveEffectiveGlobalSystemSettings's
// doc comment for why.
type EffectiveGlobalSystemSettings struct {
	DeviceOnboardingPassphrase string
	DeviceControllerEndpoint   string
	DeviceControllerPort       int

	// RepoMirror is the public apk-repository mirror in effect when no
	// custom repo URL is set (resolved: env var, else DB override, else the
	// "github" default).
	RepoMirror string
	// RepoURL is the base URL of the agent apk repo devices fetch from,
	// always resolved to a concrete value: the custom/local repo URL when
	// one is configured (env var or DB override), else the public mirror
	// selected by RepoMirror.
	RepoURL string
	// RepoCAFile is the CA-certificate path the repo is served with when it
	// isn't the controller's root CA; empty means "use the root CA".
	RepoCAFile string
	// RepoSigningPubkeyB64 is the base64 apk repo-signing public key the
	// onboarding command embeds (env var/DB override, else the
	// public-repository default).
	RepoSigningPubkeyB64 string
}
