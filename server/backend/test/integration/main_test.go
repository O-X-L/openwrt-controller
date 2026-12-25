//go:build integration

// Package integration exercises the full stack against real, containerized
// dependencies (see docker-compose.yml / run.sh in this directory): a real
// Postgres, the actual apiserver and mqttservice wiring (including the real
// embedded MQTT broker - no separate broker container needed), and a
// simulated OpenWRT agent (a paho MQTT client, mTLS + username/password,
// exactly like a real device) standing in for
// client/package/controller-agent/files/usr/sbin/controller-agent.lua.
package integration

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	mqtt_client "github.com/eclipse/paho.mqtt.golang"

	"controller/internal/apiserver"
	apitask "controller/internal/apiserver/task"
	"controller/internal/cleanup"
	"controller/internal/config"
	"controller/internal/config/openwrt_models"
	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/mqttservice"
	"controller/internal/pki"
	"controller/internal/scheduler"
	"controller/internal/statrollup"
	"controller/internal/types"
	"controller/internal/util"
)

// testAdminToken is the raw API token this suite's HTTP client presents as a
// Bearer header. There is no seeded token anymore (auth is username+password
// based now, see internal/db/seed_auth.go): setupStack logs in on the admin
// user's behalf by creating an API token for it and stashing the raw value
// here. testHTTPClient is every HTTP call this suite makes - see apiRequest
// (group_test.go) plus every bare http.Get/http.Post/http.DefaultClient.Do
// call site across this package, all switched to it.
var testAdminToken string

type testAuthTransport struct{}

func (testAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+testAdminToken)
	return http.DefaultTransport.RoundTrip(req)
}

var testHTTPClient = &http.Client{Transport: testAuthTransport{}}

// TestMain sets the same JSON slog handler cmd/controller/main.go installs
// in production. This suite builds apiserver/mqttservice directly rather
// than going through main() - without this, slog falls back to its
// built-in default handler (plain "2006/01/02 ... INFO msg key=val" text),
// which would make the one thing this package is meant to prove end-to-end
// - that the real wiring's logs are actually JSON - false by omission.
func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	adminHash, err := util.Argon2HashSecret("integration-admin-password")
	if err != nil {
		panic(fmt.Sprintf("failed to hash the integration admin password: %v", err))
	}
	os.Setenv(config.ENV_INITIAL_ADMIN_PWD_HASH, adminHash)
	// Required (like the passphrase) for POST /api/devices (onboarding) to
	// build the config blob - the controller validates it on startup in
	// production, but this suite builds apiserver directly, so set it here.
	os.Setenv(config.ENV_DEVICE_CONTROLLER_ENDPOINT, "controller.test")
	// Optional (db.GlobalSystemSettingsStore.ResolveEffectiveGlobalSystemSettings
	// falls back to "" without it) - set anyway so POST /api/devices
	// (onboarding) encrypts its config blob with a real, known passphrase
	// rather than an empty one.
	os.Setenv(config.ENV_DEVICE_ONBOARDING_PASSPHRASE, "test-onboarding-passphrase")
	os.Exit(m.Run())
}

func setEnvDefaults(t *testing.T) {
	t.Helper()
	env := map[string]string{
		config.ENV_PSQL_HOST:     "127.0.0.1",
		config.ENV_PSQL_PORT:     "15432",
		config.ENV_PSQL_USER:     "controller",
		config.ENV_PSQL_PASSWORD: "test-secret",
		config.ENV_PSQL_DB:       "controller",
		config.ENV_PSQL_SSLMODE:  "disable",
	}
	for k, v := range env {
		if os.Getenv(k) == "" {
			os.Setenv(k, v)
		}
	}
}

// freeTCPAddr picks a free localhost port by briefly binding to port 0.
func freeTCPAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to find a free port: %v", err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

// signServerCert issues a throwaway server-auth leaf cert (SAN 127.0.0.1)
// for the embedded broker's own listener, signed by ca. pki.CA only signs
// client-auth certs (SignClientCert) since production code never touches
// server-side certs (see internal/pki's package doc) - this is test-only.
func signServerCert(ca *pki.CA) (certPEM, keyPEM string, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", err
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	certDER, err := x509.CreateCertificate(rand.Reader, template, ca.Cert, &key.PublicKey, ca.Key)
	if err != nil {
		return "", "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", err
	}
	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}))
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	return certPEM, keyPEM, nil
}

// setupStack wires up a real DB (driver is "sqlite" - a fresh temp file, no
// container needed - or "postgres" - the docker-compose container in this
// directory) + the real embedded broker + the actual apiserver and
// mqttservice packages, returning an httptest server for the public API
// and a cleanup func. Both backends run through the exact same
// GORM-mediated store code (internal/db) - this is what confirms the two
// dialectors don't drift apart from each other.
func setupStack(t *testing.T, driver string) (apiURL, mqttAddr string, clientTLSConfig *tls.Config, ca *pki.CA, store *db.DataStore, publisher mqttservice.Publisher, cleanup func()) {
	t.Helper()
	os.Setenv(config.ENV_DB_DRIVER, driver)
	switch driver {
	case "sqlite":
		os.Setenv(config.ENV_SQLITE_PATH, filepath.Join(t.TempDir(), "test.db"))
	case "postgres":
		setEnvDefaults(t)
	default:
		t.Fatalf("unknown driver %q", driver)
	}

	gormDB, err := db.InitDB()
	if err != nil {
		t.Fatalf("failed to init DB (driver=%s; is docker-compose up? see test/integration/run.sh): %v", driver, err)
	}
	if err = gormDB.Exec(`DELETE FROM tasks`).Error; err != nil {
		t.Fatalf("failed to clean tasks table: %v", err)
	}
	if err = gormDB.Exec(`DELETE FROM devices`).Error; err != nil {
		t.Fatalf("failed to clean devices table: %v", err)
	}
	if err = gormDB.Exec(`DELETE FROM stats`).Error; err != nil {
		t.Fatalf("failed to clean stats table: %v", err)
	}
	if err = gormDB.Exec(`DELETE FROM stat_rollups`).Error; err != nil {
		t.Fatalf("failed to clean stat_rollups table: %v", err)
	}

	store = &db.DataStore{
		Auth:                 &db.DefaultAuthStore{DB: gormDB},
		Device:               &db.DefaultDeviceStore{DB: gormDB},
		Task:                 &db.DefaultTaskStore{DB: gormDB},
		Stat:                 &db.DefaultStatStore{DB: gormDB},
		StatRollup:           &db.DefaultStatRollupStore{DB: gormDB},
		Group:                &db.DefaultGroupStore{DB: gormDB},
		GeneralSettings:      &db.DefaultGeneralSettingsStore{DB: gormDB},
		GlobalSystemSettings: &db.DefaultGlobalSystemSettingsStore{DB: gormDB},
		NetworkSettings:      &db.DefaultDeviceNetworkSettingsStore{DB: gormDB},
		StaticIPs:            &db.DefaultDeviceStaticIPStore{DB: gormDB},
		NetworkMACs:          &db.DefaultDeviceNetworkMACStore{DB: gormDB},
		SystemSettings:       &db.DefaultDeviceSystemSettingsStore{DB: gormDB},
		SSHSettings:          &db.DefaultDeviceSSHSettingsStore{DB: gormDB},
		WirelessSettings:     &db.DefaultDeviceWirelessSettingsStore{DB: gormDB},
		OnlineTransition:     &db.DefaultOnlineTransitionStore{DB: gormDB},
		FirmwareImage:        &db.DefaultFirmwareImageStore{DB: gormDB},
	}

	// Create the admin user's API token this suite's HTTP client uses. The
	// admin user itself was seeded by db.InitDB (from
	// OWC_INITIAL_ADMIN_PWD_HASH, set in TestMain).
	admin, err := store.Auth.GetUserByUsername(db.AdminUsername)
	if err != nil {
		t.Fatalf("failed to get the seeded admin user: %v", err)
	}
	raw, _, err := store.Auth.CreateAPIToken(admin.ID, "integration-test")
	if err != nil {
		t.Fatalf("failed to create the admin API token: %v", err)
	}
	testAdminToken = raw

	dir := t.TempDir()
	ca, err = pki.GenerateCA(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatalf("failed to create CA: %v", err)
	}

	// Throwaway server cert for the embedded broker's own listener, and a
	// throwaway client cert for the simulated agent - both signed by the
	// same test CA (production keeps root/sub-CA separate, but a single
	// CA is enough here).
	serverCertPEM, serverKeyPEM, err := signServerCert(ca)
	if err != nil {
		t.Fatalf("failed to sign broker server cert: %v", err)
	}
	serverCertPath := filepath.Join(dir, "mqtt-server.crt")
	serverKeyPath := filepath.Join(dir, "mqtt-server.key")
	if err = os.WriteFile(serverCertPath, []byte(serverCertPEM), 0o644); err != nil {
		t.Fatalf("failed to write broker server cert: %v", err)
	}
	if err = os.WriteFile(serverKeyPath, []byte(serverKeyPEM), 0o600); err != nil {
		t.Fatalf("failed to write broker server key: %v", err)
	}

	clientCertPEM, clientKeyPEM, err := ca.SignClientCert("simulated-agent")
	if err != nil {
		t.Fatalf("failed to sign simulated-agent client cert: %v", err)
	}
	clientCert, err := tls.X509KeyPair([]byte(clientCertPEM), []byte(clientKeyPEM))
	if err != nil {
		t.Fatalf("failed to parse simulated-agent client cert: %v", err)
	}
	caPool := x509.NewCertPool()
	caPool.AddCert(ca.Cert)
	clientTLSConfig = &tls.Config{
		Certificates: []tls.Certificate{clientCert},
		RootCAs:      caPool,
		ServerName:   "127.0.0.1",
	}

	mqttAddr = freeTCPAddr(t)
	os.Setenv(config.ENV_MQTT_LISTENER, mqttAddr)
	os.Setenv(config.ENV_TLS_CERT, serverCertPath)
	os.Setenv(config.ENV_TLS_KEY, serverKeyPath)
	os.Setenv(config.ENV_CA_CERT_PATH, filepath.Join(dir, "ca.crt"))

	broker, err := mqttservice.NewEmbeddedBroker(store)
	if err != nil {
		t.Fatalf("failed to start embedded broker: %v", err)
	}

	svc := mqttservice.NewService(broker, store)
	if err = svc.Subscribe(); err != nil {
		t.Fatalf("failed to subscribe: %v", err)
	}

	publisher = mqttservice.NewLocalPublisher(broker)

	apiSrv := apiserver.NewServer(store, ca, dir, "root-ca-pem", publisher)
	httpAPISrv := httptest.NewServer(apiSrv.Mux)

	cleanup = func() {
		httpAPISrv.Close()
		broker.Disconnect()
		if sqlDB, err := gormDB.DB(); err == nil {
			sqlDB.Close()
		}
	}
	return httpAPISrv.URL, mqttAddr, clientTLSConfig, ca, store, publisher, cleanup
}

// simulatedAgent stands in for client/package/controller-agent/files/usr/sbin/controller-agent.lua: it
// connects to the same embedded broker as a distinct MQTT client, over
// mTLS + username/password exactly like a real device, and reacts to
// rx/task messages exactly like the real agent's handle_generic_task would.
type simulatedAgent struct {
	client mqtt_client.Client
}

// connectSimulatedAgent connects with paho's own defaults, which includes
// AutoReconnect(true) - fine for every normal single-connection test case
// here, but not for deliberately simulating a session-takeover: paho
// reconnecting the *evicted* client would immediately re-evict the new one
// right back, turning a single takeover event into the real
// reconnect-thrashing loop Design.md's "Device Identity" section describes
// for an accidentally-duplicated onboarding command - a real behavior, but
// not what a takeover-race test wants to isolate. configureOpts (optional)
// lets a caller override client options, e.g. SetAutoReconnect(false) via
// connectSimulatedAgentWithOptions, before Connect() is called.
func connectSimulatedAgent(t *testing.T, addr string, tlsConfig *tls.Config, connectID, connectKey string) *simulatedAgent {
	t.Helper()
	return connectSimulatedAgentWithOptions(t, addr, tlsConfig, connectID, connectKey, nil)
}

func connectSimulatedAgentWithOptions(t *testing.T, addr string, tlsConfig *tls.Config, connectID, connectKey string, configureOpts func(*mqtt_client.ClientOptions)) *simulatedAgent {
	t.Helper()
	opts := mqtt_client.NewClientOptions().
		AddBroker("tls://" + addr).
		SetTLSConfig(tlsConfig).
		SetClientID(connectID).
		SetUsername(connectID).
		SetPassword(connectKey)
	if configureOpts != nil {
		configureOpts(opts)
	}
	client := mqtt_client.NewClient(opts)
	if token := client.Connect(); !token.WaitTimeout(5*time.Second) || token.Error() != nil {
		t.Fatalf("simulated agent failed to connect: %v", token.Error())
	}
	return &simulatedAgent{client: client}
}

func (a *simulatedAgent) respondToGenericTasks(connectID string) {
	topic := config.MQTT_TOPIC_PREFIX + connectID + config.MQTT_TOPIC_RX_TASK
	a.client.Subscribe(topic, 1, func(_ mqtt_client.Client, msg mqtt_client.Message) {
		var payload types.AgentTaskPayload
		if err := json.Unmarshal(msg.Payload(), &payload); err != nil {
			return
		}
		resp, _ := json.Marshal(map[string]any{
			"id": payload.ID, "trigger": "end", "result": "ok:" + payload.Task, "rc": 0,
		})
		a.client.Publish(config.MQTT_TOPIC_PREFIX+connectID+config.MQTT_TOPIC_TX_TASK_RESPONSE, 1, false, resp)
	})
}

// respondToMonitoringTasks reacts like respondToGenericTasks, but returns
// realistic canned output for the specific shell commands
// internal/monitor.Tasks dispatches - used by
// TestEndToEndMonitoringScheduleAndStatsAPI to exercise the actual
// internal/monitor.Parse path, not just "the round trip happened".
func (a *simulatedAgent) respondToMonitoringTasks(connectID string) {
	topic := config.MQTT_TOPIC_PREFIX + connectID + config.MQTT_TOPIC_RX_TASK
	a.client.Subscribe(topic, 1, func(_ mqtt_client.Client, msg mqtt_client.Message) {
		var payload types.AgentTaskPayload
		if err := json.Unmarshal(msg.Payload(), &payload); err != nil {
			return
		}

		var result string
		switch payload.Task {
		case "cat /proc/loadavg":
			result = "0.15 0.10 0.05 1/123 4567"
		case "cat /proc/meminfo | head -n 5":
			result = "MemTotal:         131072 kB\n" +
				"MemFree:           60000 kB\n" +
				"MemAvailable:      80000 kB\n" +
				"Buffers:            2000 kB\n" +
				"Cached:            24072 kB"
		case "df -P /":
			result = "Filesystem     1024-blocks   Used Available Capacity Mounted on\n" +
				"overlay             102400  20480     81920      20% /"
		case "df -P /tmp":
			result = "Filesystem     1024-blocks   Used Available Capacity Mounted on\n" +
				"tmpfs                32768   1024     31744       3% /tmp"
		case "cat /proc/net/dev":
			result = "Inter-|   Receive                                                |  Transmit\n" +
				" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n" +
				"    lo:    1296      16    0    0    0     0          0         0     1296      16    0    0    0     0       0          0\n" +
				"  eth0: 1234567    5678    0    0    0     0          0         0   234567    3456    0    0    0     0       0          0"
		case "ubus call system board":
			result = `{"kernel":"5.15.150","hostname":"OpenWrt","model":"OWRT-Controller Test AP (DSA, 1 NIC)","board_name":"test,ap"}`
		case "cat " + openwrt_models.DummyMACAddressFile:
			result = "AA:BB:CC:DD:EE:01\n"
		case "grep -c '^processor' /proc/cpuinfo":
			result = "4\n"
		case "ip -o addr show scope global":
			result = "2: br-lan    inet 192.168.1.5/24 brd 192.168.1.255 scope global br-lan\n"
		default:
			result = "ok:" + payload.Task
		}

		resp, _ := json.Marshal(map[string]any{"id": payload.ID, "trigger": "end", "result": result, "rc": 0})
		a.client.Publish(config.MQTT_TOPIC_PREFIX+connectID+config.MQTT_TOPIC_TX_TASK_RESPONSE, 1, false, resp)
	})
}

func (a *simulatedAgent) publishHeartbeat(connectID string, uptime int64) {
	payload, _ := json.Marshal(types.AgentHeartbeat{Type: "heartbeat", Uptime: uptime, Mem: map[string]any{"total": 65536}})
	a.client.Publish(config.MQTT_TOPIC_PREFIX+connectID+config.MQTT_TOPIC_TX_HEARTBEAT, 0, false, payload)
}

// publishFirmwareHeartbeat publishes a heartbeat that also carries the device's
// firmware version (`fw`) - the signal the server uses to close an in-flight
// firmware-upgrade task once the device reconnects on the target version.
func (a *simulatedAgent) publishFirmwareHeartbeat(connectID, firmwareVersion string) {
	payload, _ := json.Marshal(types.AgentHeartbeat{
		Type: "heartbeat", Uptime: 1, Mem: map[string]any{"total": 65536}, FirmwareVersion: firmwareVersion,
	})
	a.client.Publish(config.MQTT_TOPIC_PREFIX+connectID+config.MQTT_TOPIC_TX_HEARTBEAT, 0, false, payload)
}

// respondToUpgradeTasks reacts to rx/upgrade messages the way the real agent's
// handle_system_upgrade does: it walks the event sequence (rcv -> start ->
// preflight -> apply) over tx/upgrade_response, so the server's
// HandleUpgradeResponse advances the task to "upgrading" - the status it holds
// until the device reconnects on the target firmware version.
func (a *simulatedAgent) respondToUpgradeTasks(connectID string) {
	topic := config.MQTT_TOPIC_PREFIX + connectID + config.MQTT_TOPIC_RX_UPGRADE
	a.client.Subscribe(topic, 1, func(_ mqtt_client.Client, msg mqtt_client.Message) {
		var payload types.AgentSystemUpgradePayload
		if err := json.Unmarshal(msg.Payload(), &payload); err != nil {
			return
		}
		for _, event := range []string{"rcv", "start", "preflight", "apply"} {
			resp := map[string]any{"id": payload.ID, "event": event}
			if event == "preflight" {
				resp["result"] = "ok"
			}
			b, _ := json.Marshal(resp)
			a.client.Publish(config.MQTT_TOPIC_PREFIX+connectID+config.MQTT_TOPIC_TX_UPGRADE_RESPONSE, 1, false, b)
		}
	})
}

func (a *simulatedAgent) disconnect() {
	a.client.Disconnect(250)
}

func createDevice(t *testing.T, apiURL, name string) (id int, connectID, connectKey string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"name": name})
	resp, err := testHTTPClient.Post(apiURL+"/api/devices", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("failed to create device: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating device, got %d", resp.StatusCode)
	}

	var onboarding types.DeviceOnboarding
	if err = json.NewDecoder(resp.Body).Decode(&onboarding); err != nil {
		t.Fatalf("failed to decode onboarding response: %v", err)
	}
	return onboarding.Device.ID, onboarding.Device.ConnectID, onboarding.ConnectKey
}

func TestEndToEndGenericTaskDispatchAndResponse(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-router-1")

			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			agent.respondToGenericTasks(connectID)
			time.Sleep(300 * time.Millisecond) // let the subscription settle

			taskBody, _ := json.Marshal(types.GenericTaskRequest{Task: "echo hi", Triggers: []string{"end"}})
			resp, err := testHTTPClient.Post(fmt.Sprintf("%s/api/devices/%d/tasks", apiURL, deviceID), "application/json", bytes.NewReader(taskBody))
			if err != nil {
				t.Fatalf("failed to dispatch task: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("expected 201 dispatching task, got %d", resp.StatusCode)
			}

			var createdTask types.Task
			if err = json.NewDecoder(resp.Body).Decode(&createdTask); err != nil {
				t.Fatalf("failed to decode task response: %v", err)
			}
			if createdTask.Status != config.TASK_STATUS_DISPATCHED {
				t.Fatalf("expected task to be dispatched immediately, got status %q", createdTask.Status)
			}

			finalTask := pollUntilTerminal(t, apiURL, createdTask.TaskID)
			if finalTask.Status != config.TASK_STATUS_FINISHED {
				t.Fatalf("expected task to finish successfully, got status %q", finalTask.Status)
			}
			if !bytes.Contains([]byte(finalTask.EventsJSON), []byte("ok:echo hi")) {
				t.Errorf("expected task events to contain the agent's result, got: %s", finalTask.EventsJSON)
			}
		})
	}
}

// terminalTaskStatuses is every status pollUntilTerminal accepts as "done,
// one way or another" - callers assert which specific one they expect
// themselves, this just stops polling once any of them is reached.
var terminalTaskStatuses = map[string]bool{
	config.TASK_STATUS_FINISHED:           true,
	config.TASK_STATUS_FAILED:             true,
	config.TASK_STATUS_FAILED_ROLLED_BACK: true,
	config.TASK_STATUS_TIMED_OUT:          true,
}

func pollUntilTerminal(t *testing.T, apiURL, taskID string) types.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := testHTTPClient.Get(fmt.Sprintf("%s/api/tasks/%s", apiURL, taskID))
		if err == nil && resp.StatusCode == http.StatusOK {
			var task types.Task
			decodeErr := json.NewDecoder(resp.Body).Decode(&task)
			resp.Body.Close()
			if decodeErr == nil && terminalTaskStatuses[task.Status] {
				return task
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("task %s did not reach a terminal status in time", taskID)
	return types.Task{}
}

// TestEndToEndDeletedDeviceRejectedAtTLSHandshake proves A3's requirement
// directly: a revoked device must never get to speak MQTT at all, not just
// fail the separate connect_id/connect_key application-layer check. It
// dials the raw TLS connection itself (not through paho, which would only
// tell us the connect attempt failed *somewhere*) so the assertion is
// specifically about tls.Dial's handshake step - completed synchronously,
// before any MQTT CONNECT packet could ever be sent.
func TestEndToEndDeletedDeviceRejectedAtTLSHandshake(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, sharedTLSConfig, ca, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-router-revoke")

			// Revocation is checked by the client-cert's CommonName, which
			// real onboarding always sets to connect_id (see
			// internal/onboarding.IssueDeviceConfig -> ca.SignClientCert)
			// - unlike every other test in this file, this one needs a
			// cert whose CN actually matches the device being deleted,
			// not the shared "simulated-agent" test cert.
			deviceCertPEM, deviceKeyPEM, err := ca.SignClientCert(connectID)
			if err != nil {
				t.Fatalf("failed to sign device-specific client cert: %v", err)
			}
			deviceCert, err := tls.X509KeyPair([]byte(deviceCertPEM), []byte(deviceKeyPEM))
			if err != nil {
				t.Fatalf("failed to parse device-specific client cert: %v", err)
			}
			deviceTLSConfig := &tls.Config{
				Certificates: []tls.Certificate{deviceCert},
				RootCAs:      sharedTLSConfig.RootCAs,
				ServerName:   sharedTLSConfig.ServerName,
				// TLS 1.3 lets the server finish its own handshake flight
				// (and a client's Dial() return) before it has processed
				// the client's Certificate/Finished flight - client-cert
				// verification then only surfaces lazily on the server's
				// first Read, not synchronously inside Handshake(). Pinning
				// the client to 1.2 here (test-only - production sets no
				// version floor/ceiling at all) makes the full
				// Certificate-then-Finished exchange synchronous again, so
				// a rejection is guaranteed to fail tls.Dial itself below -
				// exactly what this test is asserting.
				MaxVersion: tls.VersionTLS12,
			}

			// Confirm the device can connect at all before revocation.
			agent := connectSimulatedAgent(t, mqttAddr, deviceTLSConfig, connectID, connectKey)
			agent.disconnect()

			req, err := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/devices/%d", apiURL, deviceID), nil)
			if err != nil {
				t.Fatalf("failed to build delete request: %v", err)
			}
			resp, err := testHTTPClient.Do(req)
			if err != nil {
				t.Fatalf("failed to delete device: %v", err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200 deleting device, got %d", resp.StatusCode)
			}

			conn, err := tls.Dial("tcp", mqttAddr, deviceTLSConfig)
			if err == nil {
				conn.Close()
				t.Fatal("expected the TLS handshake to fail for a revoked client-certificate, it succeeded")
			}
			t.Logf("got expected TLS handshake failure for revoked device: %v", err)
		})
	}
}

func TestEndToEndHeartbeatUpdatesDevice(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-router-2")

			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			time.Sleep(300 * time.Millisecond)
			agent.publishHeartbeat(connectID, 4242)

			deadline := time.Now().Add(10 * time.Second)
			for time.Now().Before(deadline) {
				resp, err := testHTTPClient.Get(fmt.Sprintf("%s/api/devices/%d", apiURL, deviceID))
				if err == nil {
					var e types.Device
					decodeErr := json.NewDecoder(resp.Body).Decode(&e)
					resp.Body.Close()
					if decodeErr == nil && e.LastHeartbeatAt != nil {
						if e.LastHeartbeatUptime != 4242 {
							t.Errorf("expected uptime 4242, got %d", e.LastHeartbeatUptime)
						}
						return
					}
				}
				time.Sleep(200 * time.Millisecond)
			}
			t.Fatalf("device %d never received the heartbeat in time", deviceID)
		})
	}
}

// TestEndToEndMonitoringScheduleAndStatsAPI exercises Vision.md's
// "Gathering device-stats" flow end-to-end: internal/scheduler dispatches
// every internal/monitor.Tasks entry as an ordinary handle_generic_task,
// the (simulated) device responds with realistic command output,
// mqttservice.HandleTaskResponse parses it via internal/monitor.Parse and
// stores it, and the new GET /api/stats_device/{id}/last/{task} API returns it. Uses
// a fast (10ms) interval instead of monitor.Tasks' real 60s ones - only the
// interval differs from production wiring, scheduler.New/Start's dispatch
// logic and the parsing/storage path it triggers are exactly what
// cmd/controller runs.
func TestEndToEndMonitoringScheduleAndStatsAPI(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, store, publisher, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-router-monitoring")
			// network-load is now a per-NIC rate gauge, which needs a linked
			// model to know which interfaces to sum (see recordNetworkLoad).
			if err := store.Device.UpdateDeviceModel(deviceID, "OWRT-Controller Test AP (DSA, 1 NIC)"); err != nil {
				t.Fatalf("failed to link the model: %v", err)
			}

			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			agent.respondToMonitoringTasks(connectID)
			time.Sleep(300 * time.Millisecond) // let the subscription settle

			sched := scheduler.New(store, publisher)
			sched.Tasks = []monitor.MonitoringTask{
				{Type: monitor.TypeCPULoad, Command: "cat /proc/loadavg", Interval: 10 * time.Millisecond},
				{Type: monitor.TypeRAMUsage, Command: "cat /proc/meminfo | head -n 5", Interval: 10 * time.Millisecond},
				{Type: monitor.TypeDiskUsageMain, Command: "df -P /", Interval: 10 * time.Millisecond},
				{Type: monitor.TypeDiskUsageTmp, Command: "df -P /tmp", Interval: 10 * time.Millisecond},
				{Type: monitor.TypeNetworkLoad, Command: "cat /proc/net/dev", Interval: 10 * time.Millisecond},
			}
			sched.Start()
			defer sched.Stop()

			for _, monitorType := range []string{monitor.TypeCPULoad, monitor.TypeRAMUsage, monitor.TypeDiskUsageMain, monitor.TypeDiskUsageTmp, monitor.TypeNetworkLoad} {
				stats := pollUntilStatsRecorded(t, apiURL, monitorType, deviceID)
				if len(stats) == 0 {
					t.Fatalf("expected at least one %s stat to be recorded", monitorType)
				}
			}

			// cpu-load specifically: confirm the value stored is really
			// the *parsed* structured output (internal/monitor.Parse),
			// not just "some non-empty stat got written".
			stats := pollUntilStatsRecorded(t, apiURL, monitor.TypeCPULoad, deviceID)
			if !bytes.Contains([]byte(stats[0].ValueJSON), []byte(`"load1":0.15`)) {
				t.Errorf("expected parsed cpu-load stat to contain load1=0.15, got: %s", stats[0].ValueJSON)
			}
		})
	}
}

// TestEndToEndIdentityTasksFillModelAndMACAfterOnboarding runs the real
// default task set: a freshly onboarded device reports its hardware model
// first, and only once that is linked is its MAC address read (from the
// file that model names); the CPU count needs no model - all land on the
// device without any manual step.
func TestEndToEndIdentityTasksFillModelAndMACAfterOnboarding(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, store, publisher, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-router-identity")
			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			agent.respondToMonitoringTasks(connectID)
			time.Sleep(300 * time.Millisecond) // let the subscription settle

			sched := scheduler.New(store, publisher)
			sched.Tasks = nil
			for _, task := range monitor.Tasks {
				if task.Type == monitor.TypeHardwareModel || task.Type == monitor.TypeMACAddress || task.Type == monitor.TypeCPUCores || task.Type == monitor.TypeIPAddresses {
					task.Interval = 50 * time.Millisecond
					sched.Tasks = append(sched.Tasks, task)
				}
			}
			if len(sched.Tasks) != 4 {
				t.Fatalf("expected the hardware-model, mac-address, cpu-cores and ip-addresses tasks, got %d", len(sched.Tasks))
			}
			sched.Start()
			defer sched.Stop()

			deadline := time.Now().Add(10 * time.Second)
			for time.Now().Before(deadline) {
				d, err := store.Device.GetDeviceByID(deviceID)
				if err != nil {
					t.Fatalf("failed to load device: %v", err)
				}
				if d.Model != nil && d.MACAddress != "" && d.CPUCores != 0 && len(d.IPAddresses) != 0 {
					if d.MACAddress != "aa:bb:cc:dd:ee:01" {
						t.Fatalf("expected the normalized MAC aa:bb:cc:dd:ee:01, got %q", d.MACAddress)
					}
					if d.CPUCores != 4 {
						t.Fatalf("expected 4 CPU cores, got %d", d.CPUCores)
					}
					if ip := d.IPAddresses[0]; ip.Address != "192.168.1.5" || ip.Interface != "br-lan" || ip.Family != "ipv4" {
						t.Fatalf("unexpected IP address: %+v", ip)
					}
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatalf("device never got its model, MAC address, CPU count and IP address")
		})
	}
}

// createDeviceInGroup is createDevice plus an explicit group_id - used to
// prove the scheduler's group-organized dispatch (Roadmap.md's E13) still
// reaches devices in a nested (non-default) group, not just the default one
// every other test in this file relies on implicitly.
func createDeviceInGroup(t *testing.T, apiURL, name string, groupID int) (id int, connectID, connectKey string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"name": name, "group_id": groupID})
	resp := apiRequest(t, http.MethodPost, apiURL+"/api/devices", body)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating device in group %d, got %d", groupID, resp.StatusCode)
	}

	var onboarding types.DeviceOnboarding
	if err := json.NewDecoder(resp.Body).Decode(&onboarding); err != nil {
		t.Fatalf("failed to decode onboarding response: %v", err)
	}
	return onboarding.Device.ID, onboarding.Device.ConnectID, onboarding.ConnectKey
}

// TestEndToEndMonitoringDispatchReachesNestedGroups proves E13's
// group-organized scheduler dispatch against a real DB and a real nested
// group tree - not just the mock-based double-dispatch guard in
// internal/scheduler/scheduler_test.go. One device sits in a parent group,
// another in that group's own child - both must still receive monitoring
// tasks, since the scheduler now loops over every group's direct members
// rather than one flat device list.
func TestEndToEndMonitoringDispatchReachesNestedGroups(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, store, publisher, cleanup := setupStack(t, driver)
			defer cleanup()

			_, defaultGroupID := globalAndDefaultGroupIDs(t, apiURL)
			parent := createGroupExpectStatus(t, apiURL, defaultGroupID, "E13 Parent", http.StatusCreated)
			child := createGroupExpectStatus(t, apiURL, parent.ID, "E13 Child", http.StatusCreated)

			parentDeviceID, parentConnectID, parentConnectKey := createDeviceInGroup(t, apiURL, "it-router-parent-group", parent.ID)
			childDeviceID, childConnectID, childConnectKey := createDeviceInGroup(t, apiURL, "it-router-child-group", child.ID)

			parentAgent := connectSimulatedAgent(t, mqttAddr, tlsConfig, parentConnectID, parentConnectKey)
			defer parentAgent.disconnect()
			parentAgent.respondToMonitoringTasks(parentConnectID)

			childAgent := connectSimulatedAgent(t, mqttAddr, tlsConfig, childConnectID, childConnectKey)
			defer childAgent.disconnect()
			childAgent.respondToMonitoringTasks(childConnectID)

			time.Sleep(300 * time.Millisecond) // let both subscriptions settle

			sched := scheduler.New(store, publisher)
			sched.Tasks = []monitor.MonitoringTask{
				{Type: monitor.TypeCPULoad, Command: "cat /proc/loadavg", Interval: 10 * time.Millisecond},
			}
			sched.Start()
			defer sched.Stop()

			if stats := pollUntilStatsRecorded(t, apiURL, monitor.TypeCPULoad, parentDeviceID); len(stats) == 0 {
				t.Fatalf("expected the device in the parent group to receive monitoring dispatches")
			}
			if stats := pollUntilStatsRecorded(t, apiURL, monitor.TypeCPULoad, childDeviceID); len(stats) == 0 {
				t.Fatalf("expected the device in the nested child group to receive monitoring dispatches")
			}
		})
	}
}

func pollUntilStatsRecorded(t *testing.T, apiURL, monitorType string, deviceID int) []types.Stat {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := testHTTPClient.Get(fmt.Sprintf("%s/api/stats_device/%d/last/%s", apiURL, deviceID, monitorType))
		if err == nil && resp.StatusCode == http.StatusOK {
			var stats []types.Stat
			decodeErr := json.NewDecoder(resp.Body).Decode(&stats)
			resp.Body.Close()
			if decodeErr == nil && len(stats) > 0 {
				return stats
			}
		} else if resp != nil {
			resp.Body.Close()
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no %s stats recorded for device %d in time", monitorType, deviceID)
	return nil
}

// TestEndToEndStatsRetentionJobPurgesOldStats proves internal/cleanup's
// stats-retention job actually removes expired rows from a real DB (both
// drivers) and leaves fresh ones alone - not just that its Run func calls
// the right store method (see internal/cleanup/stats_test.go for that, with
// a mock store). Retention is resolved per group now (Roadmap.md's B5), so
// this sets an explicit 24h override on the device's own ("default") group
// via the real settings API rather than passing a fixed duration - see
// TestEndToEndGroupScopedStatsRetention for proof that two groups with
// different overrides are purged independently.
func TestEndToEndStatsRetentionJobPurgesOldStats(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, store, _, cleanupStack := setupStack(t, driver)
			defer cleanupStack()

			_, defaultGroupID := globalAndDefaultGroupIDs(t, apiURL)
			putGeneralSettings(t, apiURL, defaultGroupID, nil, intPtr(24))

			deviceID, _, _ := createDevice(t, apiURL, "it-router-retention")

			now := time.Now()
			if err := store.Stat.AddStat(deviceID, monitor.TypeCPULoad, `{"load1":0.1}`, now.Add(-48*time.Hour)); err != nil {
				t.Fatalf("setup: failed to seed old stat: %v", err)
			}
			if err := store.Stat.AddStat(deviceID, monitor.TypeCPULoad, `{"load1":0.2}`, now.Add(-1*time.Minute)); err != nil {
				t.Fatalf("setup: failed to seed recent stat: %v", err)
			}

			job := cleanup.NewStatsRetentionJob(store)
			if err := job.Run(); err != nil {
				t.Fatalf("unexpected error running the retention job: %v", err)
			}

			resp, err := testHTTPClient.Get(fmt.Sprintf("%s/api/stats_device/%d/last/%s?n=10", apiURL, deviceID, monitor.TypeCPULoad))
			if err != nil {
				t.Fatalf("failed to fetch stats: %v", err)
			}
			defer resp.Body.Close()
			var stats []types.Stat
			if err := json.NewDecoder(resp.Body).Decode(&stats); err != nil {
				t.Fatalf("failed to decode stats response: %v", err)
			}

			if len(stats) != 1 || stats[0].ValueJSON != `{"load1":0.2}` {
				t.Fatalf("expected only the recent stat to survive, got %+v", stats)
			}
		})
	}
}

// TestEndToEndTaskRetentionJobPurgesOldTasks proves internal/cleanup's
// task-retention job actually removes expired rows from a real DB (both
// drivers) and leaves fresh ones alone - not just that its Run func calls
// the right store method (see internal/cleanup/tasks_test.go for that,
// with a mock store).
func TestEndToEndTaskRetentionJobPurgesOldTasks(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, store, _, cleanupStack := setupStack(t, driver)
			defer cleanupStack()

			deviceID, _, _ := createDevice(t, apiURL, "it-router-task-retention")

			oldTask := dispatchGenericTask(t, apiURL, deviceID, "echo old")
			recentTask := dispatchGenericTask(t, apiURL, deviceID, "echo recent")

			// AddTask/the create-task API have no way to set created_at
			// directly (GORM stamps it at insert time) - backdating it
			// afterward, straight through the underlying DB, is the only
			// way to exercise the cutoff without an actual 48h wait.
			taskStore, ok := store.Task.(*db.DefaultTaskStore)
			if !ok {
				t.Fatalf("expected store.Task to be *db.DefaultTaskStore, got %T", store.Task)
			}
			old := time.Now().Add(-48 * time.Hour)
			if err := taskStore.DB.Model(&types.Task{}).Where("task_id = ?", oldTask.TaskID).Update("created_at", old).Error; err != nil {
				t.Fatalf("setup: failed to backdate task: %v", err)
			}

			job := cleanup.NewTaskRetentionJob(store, 24*time.Hour, 2*time.Hour)
			if err := job.Run(); err != nil {
				t.Fatalf("unexpected error running the retention job: %v", err)
			}

			resp, err := testHTTPClient.Get(fmt.Sprintf("%s/api/devices/%d/tasks", apiURL, deviceID))
			if err != nil {
				t.Fatalf("failed to list tasks: %v", err)
			}
			defer resp.Body.Close()
			var list apitask.TaskListResponse
			if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
				t.Fatalf("failed to decode tasks response: %v", err)
			}

			if len(list.Tasks) != 1 || list.Tasks[0].ID != recentTask.ID || list.Total != 1 {
				t.Fatalf("expected only the recent task (id=%d) to survive, got %+v (total %d)", recentTask.ID, list.Tasks, list.Total)
			}
		})
	}
}

// TestEndToEndTaskTimeoutSweepJobMarksStuckTasksTimedOut proves
// internal/cleanup's task-timeout-sweep job actually corrects a stuck task
// via a real DB (both drivers) - not just that its Run func calls the right
// store method (see internal/cleanup/tasks_test.go for that, with a mock
// store). No simulated agent is connected here at all: the dispatched task
// never receives any response, exactly the "device went silent" scenario
// the sweep exists for.
func TestEndToEndTaskTimeoutSweepJobMarksStuckTasksTimedOut(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, store, _, cleanupStack := setupStack(t, driver)
			defer cleanupStack()

			deviceID, _, _ := createDevice(t, apiURL, "it-router-task-timeout")
			stuckTask := dispatchGenericTask(t, apiURL, deviceID, "echo stuck")

			// AddTask/SetTaskStatus have no way to backdate updated_at
			// directly (GORM stamps it at write time) - backdating it
			// afterward, straight through the underlying DB, is the only
			// way to exercise the cutoff without an actual wait.
			taskStore, ok := store.Task.(*db.DefaultTaskStore)
			if !ok {
				t.Fatalf("expected store.Task to be *db.DefaultTaskStore, got %T", store.Task)
			}
			old := time.Now().Add(-time.Hour).UTC()
			if err := taskStore.DB.Model(&types.Task{}).Where("task_id = ?", stuckTask.TaskID).Update("updated_at", old).Error; err != nil {
				t.Fatalf("setup: failed to backdate task: %v", err)
			}

			job := cleanup.NewTaskTimeoutSweepJob(store, 10*time.Minute, 20*time.Minute)
			if err := job.Run(); err != nil {
				t.Fatalf("unexpected error running the timeout sweep job: %v", err)
			}

			resp, err := testHTTPClient.Get(fmt.Sprintf("%s/api/tasks/%s", apiURL, stuckTask.TaskID))
			if err != nil {
				t.Fatalf("failed to get task: %v", err)
			}
			defer resp.Body.Close()
			var task types.Task
			if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
				t.Fatalf("failed to decode task response: %v", err)
			}
			if task.Status != config.TASK_STATUS_TIMED_OUT {
				t.Fatalf("expected task to be marked %q, got %q", config.TASK_STATUS_TIMED_OUT, task.Status)
			}
		})
	}
}

// TestEndToEndStatAggregateAndTimeseries proves Roadmap.md's B9 against a
// real DB and a real nested group tree: a live snapshot across a group's
// devices (HandleGetAggregate), and a rolled-up graph over time
// (HandleGetTimeseries), backed by internal/statrollup's real cascading job
// - not just the mock-based unit/package tests for either.
func TestEndToEndStatAggregateAndTimeseries(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, _, _, _, store, _, cleanupStack := setupStack(t, driver)
			defer cleanupStack()

			_, defaultGroupID := globalAndDefaultGroupIDs(t, apiURL)
			parent := createGroupExpectStatus(t, apiURL, defaultGroupID, "B9 Parent", http.StatusCreated)
			child := createGroupExpectStatus(t, apiURL, parent.ID, "B9 Child", http.StatusCreated)

			parentDeviceID, _, _ := createDeviceInGroup(t, apiURL, "it-router-b9-parent", parent.ID)
			childDeviceID, _, _ := createDeviceInGroup(t, apiURL, "it-router-b9-child", child.ID)

			// A safely-closed historical hour, so both the rollup job's
			// "fully closed bucket" cutoff and the timeseries endpoint's
			// own tail-fill cutoff treat every seeded value as historical -
			// no partial/live tail involved in the timeseries assertion.
			hourStart := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Hour)

			seed := func(deviceID int, load1 float64, at time.Time) {
				if err := store.Stat.AddStat(deviceID, monitor.TypeCPULoad, fmt.Sprintf(`{"load1":%v}`, load1), at); err != nil {
					t.Fatalf("setup: failed to seed stat: %v", err)
				}
			}
			seed(parentDeviceID, 0.1, hourStart.Add(time.Minute))
			seed(parentDeviceID, 0.2, hourStart.Add(2*time.Minute)) // parent device's latest raw value
			seed(childDeviceID, 0.3, hourStart.Add(time.Minute))    // child device's latest (and only) raw value

			// --- Live snapshot: HandleGetAggregate ---
			// Combines each device's single *latest* raw value: parent
			// device contributes 0.2 (its most recent), child contributes
			// 0.3 - sum=0.5, count=2, min=0.2, max=0.3.
			aggResp, err := testHTTPClient.Get(fmt.Sprintf("%s/api/stats_group/%d/aggregate/%s", apiURL, parent.ID, monitor.TypeCPULoad))
			if err != nil {
				t.Fatalf("failed to fetch aggregate: %v", err)
			}
			defer aggResp.Body.Close()
			var agg struct {
				DeviceCount int                               `json:"device_count"`
				Fields      map[string]monitor.FieldAggregate `json:"fields"`
			}
			if err := json.NewDecoder(aggResp.Body).Decode(&agg); err != nil {
				t.Fatalf("failed to decode aggregate response: %v", err)
			}
			if agg.DeviceCount != 2 {
				t.Fatalf("expected device_count 2 (parent group includes its child), got %d", agg.DeviceCount)
			}
			load1 := agg.Fields["load1"]
			if load1.Count != 2 || load1.Min != 0.2 || load1.Max != 0.3 {
				t.Fatalf("expected load1={count:2,min:0.2,max:0.3}, got %+v", load1)
			}

			// --- Roll up the seeded raw data into the hourly tier ---
			rollupJob := statrollup.NewRollupJob(store)
			if err := rollupJob.Run(); err != nil {
				t.Fatalf("unexpected error running the rollup job: %v", err)
			}

			// --- Time-series: HandleGetTimeseries ---
			// Combines *every* raw value across the hour, across both
			// devices: sum=0.1+0.2+0.3=0.6, count=3, min=0.1, max=0.3.
			from := hourStart.Add(-time.Minute)
			to := hourStart.Add(time.Hour)
			// url.QueryEscape matters here, not just cosmetic: an RFC3339
			// timestamp outside UTC ("...+02:00") contains a literal "+",
			// which url.ParseQuery would otherwise decode as a space (the
			// application/x-www-form-urlencoded convention), corrupting
			// the timestamp before it ever reaches time.Parse.
			tsURL := fmt.Sprintf("%s/api/stats_group/%d/timeseries/%s?granularity=1h&from=%s&to=%s",
				apiURL, parent.ID, monitor.TypeCPULoad,
				url.QueryEscape(from.Format(time.RFC3339)), url.QueryEscape(to.Format(time.RFC3339)))
			tsResp, err := testHTTPClient.Get(tsURL)
			if err != nil {
				t.Fatalf("failed to fetch timeseries: %v", err)
			}
			defer tsResp.Body.Close()
			var ts struct {
				Points []struct {
					BucketStart time.Time                         `json:"bucket_start"`
					Partial     bool                              `json:"partial"`
					Fields      map[string]monitor.FieldAggregate `json:"fields"`
				} `json:"points"`
			}
			if err := json.NewDecoder(tsResp.Body).Decode(&ts); err != nil {
				t.Fatalf("failed to decode timeseries response: %v", err)
			}
			if len(ts.Points) != 1 {
				t.Fatalf("expected exactly 1 hourly point, got %d: %+v", len(ts.Points), ts.Points)
			}
			point := ts.Points[0]
			if point.Partial {
				t.Errorf("expected a fully-closed historical point, got partial=true")
			}
			if !point.BucketStart.Equal(hourStart) {
				t.Errorf("expected bucket_start %v, got %v", hourStart, point.BucketStart)
			}
			gotLoad1 := point.Fields["load1"]
			if gotLoad1.Count != 3 || gotLoad1.Min != 0.1 || gotLoad1.Max != 0.3 {
				t.Fatalf("expected load1={count:3,min:0.1,max:0.3}, got %+v", gotLoad1)
			}
			if gotLoad1.Avg < 0.199 || gotLoad1.Avg > 0.201 {
				t.Errorf("expected load1 avg ~0.2, got %v", gotLoad1.Avg)
			}
		})
	}
}

// dispatchGenericTask dispatches a handle_generic_task via the public API
// and returns the decoded, newly-created task.
func dispatchGenericTask(t *testing.T, apiURL string, deviceID int, cmd string) types.Task {
	t.Helper()
	body, _ := json.Marshal(types.GenericTaskRequest{Task: cmd, Triggers: []string{"end"}})
	resp, err := testHTTPClient.Post(fmt.Sprintf("%s/api/devices/%d/tasks", apiURL, deviceID), "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("failed to dispatch task: %v", err)
	}
	defer resp.Body.Close()

	var task types.Task
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatalf("failed to decode task response: %v", err)
	}
	return task
}

// pollDeviceOnline polls GET /api/devices/{id} until its Online field
// matches want, or fails the test after 10s - device online/offline
// (Roadmap.md's B11) is written asynchronously off the embedded broker's
// own connect/disconnect hooks (internal/mqttservice/auth_hook.go), not
// synchronously with connect()/disconnect() returning.
func pollDeviceOnline(t *testing.T, apiURL string, deviceID int, want bool) types.Device {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var last types.Device
	for time.Now().Before(deadline) {
		resp, err := testHTTPClient.Get(fmt.Sprintf("%s/api/devices/%d", apiURL, deviceID))
		if err == nil {
			var e types.Device
			decodeErr := json.NewDecoder(resp.Body).Decode(&e)
			resp.Body.Close()
			if decodeErr == nil {
				last = e
				if e.Online == want {
					return e
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("device %d never reached online=%v in time (last seen: %+v)", deviceID, want, last)
	return types.Device{}
}

// onlineHistoryResult mirrors internal/apiserver/stat.onlineHistoryResponse/
// onlineHistoryPeriod (both unexported) - a local decode target for GET
// /api/stats_device/{id}/timeseries/online.
type onlineHistoryResult struct {
	DeviceID           int        `json:"device_id"`
	Online             bool       `json:"online"`
	LastOnlineChangeAt *time.Time `json:"last_online_change_at,omitempty"`
	Transitions        []struct {
		WentOfflineAt    time.Time  `json:"went_offline_at"`
		CameBackOnlineAt *time.Time `json:"came_back_online_at,omitempty"`
	} `json:"transitions"`
}

func getOnlineHistory(t *testing.T, apiURL string, deviceID int) onlineHistoryResult {
	t.Helper()
	resp, err := testHTTPClient.Get(fmt.Sprintf("%s/api/stats_device/%d/timeseries/online", apiURL, deviceID))
	if err != nil {
		t.Fatalf("failed to get online history: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 getting online history, got %d", resp.StatusCode)
	}
	var result onlineHistoryResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode online history response: %v", err)
	}
	return result
}

// TestEndToEndDeviceOnlineOfflineViaConnectDisconnect proves Roadmap.md's
// B11 against the real embedded broker and its real
// mqttservice.deviceAuthHook - not just the hook-level unit tests
// (internal/mqttservice/auth_hook_test.go, mocked store) or the
// store-level ones (internal/db/store_device_test.go, no broker at all).
// A real MQTT connect/clean-disconnect/reconnect cycle must move
// types.Device.Online and open/close a types.OnlineTransition row exactly
// as the unit tests predict, through the real DB.
func TestEndToEndDeviceOnlineOfflineViaConnectDisconnect(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, _, _, cleanupStack := setupStack(t, driver)
			defer cleanupStack()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-router-online-1")

			// A freshly onboarded, never-connected device starts offline.
			initial := pollDeviceOnline(t, apiURL, deviceID, false)
			if initial.LastOnlineChangeAt != nil {
				t.Errorf("expected a never-connected device to have a nil LastOnlineChangeAt, got %v", initial.LastOnlineChangeAt)
			}
			if hist := getOnlineHistory(t, apiURL, deviceID); len(hist.Transitions) != 0 {
				t.Errorf("expected no transitions before the device ever connected, got %+v", hist.Transitions)
			}

			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			online := pollDeviceOnline(t, apiURL, deviceID, true)
			if online.LastOnlineChangeAt == nil {
				t.Fatalf("expected LastOnlineChangeAt to be set once online")
			}
			if hist := getOnlineHistory(t, apiURL, deviceID); !hist.Online || len(hist.Transitions) != 0 {
				t.Errorf("expected online=true with no transitions yet, got %+v", hist)
			}

			// A clean disconnect (not a session takeover) must record the
			// device offline and open a transition.
			agent.disconnect()
			pollDeviceOnline(t, apiURL, deviceID, false)

			hist := getOnlineHistory(t, apiURL, deviceID)
			if hist.Online {
				t.Fatalf("expected online=false after a clean disconnect")
			}
			if len(hist.Transitions) != 1 {
				t.Fatalf("expected exactly one open transition after disconnect, got %+v", hist.Transitions)
			}
			if hist.Transitions[0].CameBackOnlineAt != nil {
				t.Errorf("expected the transition to still be open (nil CameBackOnlineAt), got %+v", hist.Transitions[0])
			}

			// Reconnecting (a fresh connection, the old one already fully
			// gone - not a takeover) must close that same transition.
			agent2 := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent2.disconnect()
			pollDeviceOnline(t, apiURL, deviceID, true)

			hist = getOnlineHistory(t, apiURL, deviceID)
			if !hist.Online {
				t.Fatalf("expected online=true after reconnecting")
			}
			if len(hist.Transitions) != 1 {
				t.Fatalf("expected the same single transition, now closed, got %+v", hist.Transitions)
			}
			if hist.Transitions[0].CameBackOnlineAt == nil {
				t.Errorf("expected the transition to be closed after reconnecting, got %+v", hist.Transitions[0])
			}
		})
	}
}

// TestEndToEndSessionTakeoverNeverFlipsDeviceOffline proves the race
// mqttservice.deviceAuthHook.OnDisconnect's doc comment describes doesn't
// actually happen against the real broker: a second real connection with
// the same connect_id (Design.md's duplicate-onboarding-protection
// scenario) must never leave a visible offline blip - the new connection's
// OnConnectAuthenticate always wins, and the old connection's own
// OnDisconnect(ErrSessionTakenOver) must skip writing offline. A fixed-size
// poll for "never went false" would be flaky/racy to assert directly, so
// this instead checks the history's own transitions list after everything
// has settled: even a single instantaneous false-then-true flip would have
// left a closed types.OnlineTransition row behind (SetDeviceOffline always
// inserts one), so "zero transitions" is a deterministic, non-flaky proof
// that the flip never happened at all.
func TestEndToEndSessionTakeoverNeverFlipsDeviceOffline(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, _, _, cleanupStack := setupStack(t, driver)
			defer cleanupStack()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-router-online-takeover")

			// AutoReconnect disabled on this first connection deliberately -
			// see connectSimulatedAgent's doc comment: this test isolates a
			// single takeover event, not the real reconnect-thrashing loop
			// two genuinely-live duplicate clients would produce.
			connectSimulatedAgentWithOptions(t, mqttAddr, tlsConfig, connectID, connectKey, func(o *mqtt_client.ClientOptions) {
				o.SetAutoReconnect(false)
			})
			pollDeviceOnline(t, apiURL, deviceID, true)

			// A second connection with the same connect_id while the first
			// is still connected - the broker disconnects the first with
			// ErrSessionTakenOver (see server.go's inheritClientSession).
			agent2 := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent2.disconnect()

			// Let both connections' hooks settle (agent1's own OnDisconnect
			// fires asynchronously, in its own goroutine, sometime after
			// agent2's OnConnectAuthenticate already returned).
			time.Sleep(1 * time.Second)

			final := pollDeviceOnline(t, apiURL, deviceID, true)
			if final.LastOnlineChangeAt == nil {
				t.Fatalf("expected LastOnlineChangeAt to still be set")
			}
			if hist := getOnlineHistory(t, apiURL, deviceID); len(hist.Transitions) != 0 {
				t.Errorf("expected zero transitions - a session takeover must never record an offline period, got %+v", hist.Transitions)
			}
		})
	}
}

// TestEndToEndOnlineHeartbeatFallbackJobMarksStaleDeviceOffline proves
// Roadmap.md's B11 heartbeat-fallback safety net (internal/cleanup.
// NewOnlineHeartbeatFallbackJob) against the real store - the "missed
// heartbeats" half of what this test file's disconnect-based tests above
// don't cover: the simulated agent here stays connected to the real broker
// throughout (never calls disconnect()), so mqttservice.deviceAuthHook's
// OnDisconnect never fires - only a stale LastHeartbeatAt should be able to
// mark this device offline, exactly like a real dead link the MQTT
// keepalive hasn't noticed yet. Runs the job directly (same pattern as
// TestEndToEndTaskTimeoutSweepJobMarksStuckTasksTimedOut) rather than
// waiting out its real 30s ticker.
func TestEndToEndOnlineHeartbeatFallbackJobMarksStaleDeviceOffline(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, store, _, cleanupStack := setupStack(t, driver)
			defer cleanupStack()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-router-online-fallback")

			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			pollDeviceOnline(t, apiURL, deviceID, true)

			agent.publishHeartbeat(connectID, 100)
			deadline := time.Now().Add(5 * time.Second)
			var lastHeartbeatAt time.Time
			for time.Now().Before(deadline) {
				d := pollDeviceOnline(t, apiURL, deviceID, true)
				if d.LastHeartbeatAt != nil {
					lastHeartbeatAt = *d.LastHeartbeatAt
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if lastHeartbeatAt.IsZero() {
				t.Fatalf("device %d never received the heartbeat in time", deviceID)
			}

			// Backdate the heartbeat straight through the DB - no way to
			// actually wait out OWC_ONLINE_HEARTBEAT_TIMEOUT_SEC'
			// default (120s) for real, same reasoning as the task-timeout
			// test's own backdating comment. .UTC() matters here, not just
			// cosmetic - see internal/db's DefaultStatStore.AddStat doc
			// comment: SQLite's TEXT-based storage compares two time.Time
			// values representing the exact same instant as *unequal* if
			// they carry different Locations, so a non-UTC time.Now() here
			// would make ListStaleOnlineDevices' UTC-zoned cutoff silently
			// never match on any host whose local timezone isn't already
			// UTC - this exact gap is what caused this test to hang for
			// the full 10s pollDeviceOnline timeout below on a non-UTC
			// machine while passing fine in a UTC one.
			old := time.Now().Add(-time.Hour).UTC()
			deviceStore, ok := store.Device.(*db.DefaultDeviceStore)
			if !ok {
				t.Fatalf("expected store.Device to be *db.DefaultDeviceStore, got %T", store.Device)
			}
			if err := deviceStore.DB.Model(&types.Device{}).Where("id = ?", deviceID).Update("last_heartbeat_at", old).Error; err != nil {
				t.Fatalf("setup: failed to backdate heartbeat: %v", err)
			}

			job := cleanup.NewOnlineHeartbeatFallbackJob(store, 2*time.Minute)
			if err := job.Run(); err != nil {
				t.Fatalf("unexpected error running the online-heartbeat-fallback job: %v", err)
			}

			pollDeviceOnline(t, apiURL, deviceID, false)

			hist := getOnlineHistory(t, apiURL, deviceID)
			if len(hist.Transitions) != 1 {
				t.Fatalf("expected exactly one transition after the fallback sweep, got %+v", hist.Transitions)
			}
			// Backdated to the device's own last-known-good heartbeat, not
			// to "now" - see NewOnlineHeartbeatFallbackJob's doc comment.
			if diff := hist.Transitions[0].WentOfflineAt.Sub(old).Abs(); diff > time.Second {
				t.Errorf("expected went_offline_at to be backdated to ~%v, got %v (diff %v)", old, hist.Transitions[0].WentOfflineAt, diff)
			}
			if hist.Transitions[0].CameBackOnlineAt != nil {
				t.Errorf("expected the transition to still be open (device still hasn't reconnected/re-heartbeated), got %+v", hist.Transitions[0])
			}
		})
	}
}
