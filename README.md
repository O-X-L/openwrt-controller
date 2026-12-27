# OpenWRT Controller

[![Lint - Backend](https://github.com/O-X-L/openwrt-controller/actions/workflows/lint-backend.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/lint-backend.yml)
[![Lint - Frontend](https://github.com/O-X-L/openwrt-controller/actions/workflows/lint-frontend.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/lint-frontend.yml)
[![Check Docs](https://github.com/O-X-L/openwrt-controller/actions/workflows/check-docs.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/check-docs.yml)

[![Unit tests - Frontend](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-unit-frontend.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-unit-frontend.yml)
[![Unit tests - Backend](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-unit-backend.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-unit-backend.yml)
[![Unit tests - Client Cleanup](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-unit-client-cleanup.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-unit-client-cleanup.yml)
[![Unit tests - Client MQTT](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-unit-client-mqtt.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-unit-client-mqtt.yml)
[![Unit tests - Client Service](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-unit-client-service.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-unit-client-service.yml)

[![Backend integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-backend.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-backend.yml)
[![Device Cleanup integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-cleanup.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-cleanup.yml)
[![Device Decrypt integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-decrypt.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-decrypt.yml)
[![Device E2E integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-e2e.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-e2e.yml)
[![Device Network integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-network.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-network.yml)
[![Device Setup integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-setup.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-setup.yml)
[![Device Config-Templates integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-templates.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-templates.yml)
[![Device TLS integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-tls.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-tls.yml)
[![Device APK-Repository-Update integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-update-repo.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-update-repo.yml)
[![Device Firmware-Upgrade integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-upgrade.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-upgrade.yml)
[![Device Package-Upgrade integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-package-upgrade.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-device-package-upgrade.yml)
[![Frontend E2E integration tests](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-frontend-e2e.yml/badge.svg?branch=latest)](https://github.com/O-X-L/openwrt-controller/actions/workflows/test-integration-frontend-e2e.yml)

## Intro

The controller manages OpenWRT devices from one server.

> [!NOTE]
> Currently this project is focused on controlling Wireless-AccessPoint OpenWRT-devices.

> [!NOTE]
> This is a community project - not associated with [the OpenWrt Project](https://openwrt.org/) itself.

- **Controller (server):** A single [golang](https://go.dev/) binary running the HTTPS API, the WebUI and an [embedded MQTT broker](https://github.com/mochi-mqtt/server). Backed by SQLite or Postgres.

  The modern WebUI is built using [SvelteJS](https://svelte.dev/), [TailwindCSS](http://tailwindcss.com/) and [shadcn components](https://ui.shadcn.com/).

- **Agent (device):** A small & simple Lua service (`controller-agent`) on each device, that utilizes the [lua-eco](https://github.com/zhaojh329/lua-eco) library.

![Tech stack](https://skillicons.dev/icons?i=go,svelte,tailwind,lua)

---

## Documentation

See: [openwrt-controller.oxl.app](https://openwrt-controller.oxl.app)

[![Docs Uptime](https://status.oxl.at/api/v1/endpoints/1--oxl_openwrt-controller-docs/uptimes/30d/badge.svg)](https://status.oxl.at/endpoints/1--oxl_openwrt-controller-docs)

---

## Roadmap / Features

**Device Management:**

- [x] Very simple Onboarding of new Devices via single Shell-command
- [x] Encrypting all Traffic between Devices & Controller
- [x] Mutual TLS-authentication with per-device client-certificates
- [x] Ability to idempotently update Config-Files
- [x] Config-changes are validated & rolled-back if a major issue was detected (controller unreachable, not all configured WIFI-SSID's up)
- [x] Monitoring: CPU / RAM / disk / network-load / Wi-Fi-client stats and online history
- [x] Firmware registry, version reporting and update-availability checks
- [x] Performing firmware upgrades
- [x] Adding dedicated APK-repository to install/upgrade the `controller-agent` package(s) from
- [x] Support for OpenWRT network-config formats: default, DSA, swconfig
  - [x] Support to configure devices as Wireless-AccessPoints
  - [ ] Support to configure devices as Switches and Routers/Network-Firewalls
  - [ ] Support to configure devices with Wireless-Bridge/-Uplink aka as "Mesh"
- [ ] Actively detecting config-drift of devices
- [ ] Ability to configure the device firewall ruleset
- [ ] Ability to control services running on devices
- [ ] Ability to install/upgrade/uninstall APK-packages on devices
- [ ] Extending config-file management (currently: network, wireless + usteer, system, ssh)
- [ ] Semi-automatic rollout of config-changes
- [ ] Ability to download Firmware-Images to devices over MQTT instead of HTTPS

**WebUI / Frontend:**

- [x] Local User Management
- [x] Simple User Roles (read-only, write, admin)
- [x] Device groups with inheriting network / wireless / system config
- [x] Dashboard to view summarized device-group-stats
- [x] Device-list page that gives quick overview over the status of many devices
- [x] Device-detail page to view device-specific stats & management-task stati
- [x] Enabling group-based configuration of device-services (network, wireless + usteer, system, ssh)
- [x] Ability to push Config-Updates
- [x] Ability to manage Firmware-Images
- [x] Ability to push Firmware-Upgrades
- [ ] Building/floor-plan maps with estimated Wi-Fi coverage
- [ ] Client-connection troubleshooting page
  - [ ] Ability to search/find a Mac-Address across all devices
- [ ] SSO (SAML/OAuth2) and LDAP authentication
- [ ] User-roles scoped by Device-group
- [ ] Implement Websockets for realtime info

**Controller / Backend:**

- [x] Single Go binary containing the whole Controller-System
- [x] Device-communication & -control over MQTT protocol
- [x] Database: SQLite or Postgres
- [x] Ability to serve the `controller-agent` APK-package(s) internally
- [ ] Ability to build custom OpenWRT firmware-images on the controller-system
- [ ] Prometheus metrics, external monitoring API

---

## LLM/AI Usage

LLM's were/are used to speed-up the development of this project.

But the system-design, tech-stack, topology and high-level planning is done by humans.

All changes are reviewed in detail & tested manually.

Unit- & integration-tests are used to easily test for regressions and edge-case issues of changes.

See also: [Developer Docs](https://github.com/O-X-L/openwrt-controller/blob/latest/docs_dev/)
