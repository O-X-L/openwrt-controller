# OpenWRT Controller - System Vision

----

## Device-control via Server-Backend

### Gathering device-stats

* Backend should publish monitoring-tasks (shell commands) to MQTT
* The devices should subscribe to that "generic-task" topic, run the commands and send-back the output to the server
  * NOTE: the user should be able to send "generic-tasks" (like a device-reboot) to single devices - so they should not be restricted to be broad-/multicasts
* The backend then should read the command-output and parse it to a structured format
* The structured stats should be stored inside the DB
* There should be an API that returns aggregated & minimized stats that can be visualized by the client-side JS

### Configuration management

* The WebUI should allow the user to manage simplified device-config
* When a config-change is detected (server-side):
  * The server resolves it to the required config-files and then per-device to the required file-templates
  * The device-specific MQTT-topic for config-file changes is used to post a task that contains the config-file to-be-modified and its should-be content
  * The device processes the config-update via its "controller-agent.lua" service-logic (including system-verification and config-rollback is necessary)
  * The device reports-back the config-update stati (starting, verifying, finished/failed)

#### Configuration logic

* There should be a Server-Side Plugin-System for Config-Files
* User-friendly abstracted config (vlans, wlans, ...)
* Merge + translation to abstracted OpenWRT-config (as seen in '/etc/config/': network, wireless, system, ...)
* Device-Model (+OpenWRT version) specific config-file templates
  * When config-change (server-side) is detected - the server resolves it to the required config-files and then per-device to the required file-templates
  * Abstracted-config should be saved as per user-specified device-group (even some layers of nesting)
    * Nested groups should inherit settings from their parent-groups (overrides)
    * User-facing config should be able to have constraints (p.e.: network-vlan required if referenced/used in wireless-config)

----

## User-facing workflow

* Setup OpenWRT controller
* Create device on server WebUI

### Device management
* Onboard device with 1-2 shell commands (over ssh; device untagged network has to be set to DHCP)
* Add device to server-side group
* Configure devices in group via WebUI
  * Networks & VLANs
  * Wireless (WLAN, Wireless Upstream/Bridge) => Reference VLANs
  * Save config so it gets applied
* User can see the near-realtime-status of the device-config-update (pending, started, verifying, finished/failed)
* User can delete devices (revoke certificate)

### Monitoring
* See device-stats
  * details on a per-device basis
  * overview grouped for all devices inside a group
* Overview over all connected devices with history

----

## Future Feature-Support

* Enabling devices to connect to the internet through a VPN-tunnel: Clients => WLAN => Device => VPN => INET
