import type { Device, DeviceIP } from './types';

// Heartbeat age thresholds (agent sends every 10 s). Generous so a brief
// hiccup doesn't flap the state.
export const CONTACT_LOST_AFTER_MS = 30_000;
export const OFFLINE_AFTER_MS = 120_000;

export type ConnectionState = 'online' | 'contact_lost' | 'offline';

/**
 * State from the age of the last heartbeat - not the broker's instant
 * connect/disconnect flag, which flips offline the moment a connection drops.
 * Connected-but-not-yet-heartbeat counts as online; never seen = offline. A
 * future heartbeat (clock skew) reads as "just now".
 */
export function connectionState(
	d: Pick<Device, 'online' | 'last_heartbeat_at'>,
	now: number
): ConnectionState {
	if (!d.last_heartbeat_at) return d.online ? 'online' : 'offline';
	const age = now - new Date(d.last_heartbeat_at).getTime();
	if (Number.isNaN(age) || age <= CONTACT_LOST_AFTER_MS) return 'online';
	if (age <= OFFLINE_AFTER_MS) return 'contact_lost';
	return 'offline';
}

/**
 * Online iff a recent heartbeat - the single source of truth shared by the
 * badge, uptime and action buttons. The broker's instant flag is *not* used: it
 * can lag behind a reconnect, while a heartbeat only arrives over a live link.
 */
export function isOnline(d: Pick<Device, 'online' | 'last_heartbeat_at'>, now: number): boolean {
	return connectionState(d, now) === 'online';
}

/** Why an action can't be sent due to connection state, or '' if it can. */
export function connectionBlockedReason(d: Pick<Device, 'online' | 'last_heartbeat_at'>, now: number): string {
	switch (connectionState(d, now)) {
		case 'online':
			return '';
		case 'contact_lost':
			return 'Device has lost contact';
		case 'offline':
			return 'Device is offline';
	}
}

/**
 * Why every action is locked, or '' if it isn't: an in-flight reboot/upgrade/
 * package-upgrade task. Checked first by every *BlockedReason - it beats
 * connection state (a device is also offline mid-reboot/upgrade).
 */
export function actionLockReason(d: Pick<Device, 'active_task'>): string {
	if (d.active_task === 'upgrade') return 'Firmware upgrade in progress - wait for it to finish';
	if (d.active_task === 'reboot') return 'Reboot in progress - wait for the device to come back';
	if (d.active_task === 'package-upgrade') return 'Package upgrade in progress - wait for it to finish';
	return '';
}

/**
 * Why a config update can't be applied, or '' if it can. The server enforces
 * the same rules (400 unmanaged/MAC-less, 409 offline) - this just keeps the
 * button from offering what can't work.
 */
export function applyBlockedReason(
	d: Pick<Device, 'active_task' | 'model' | 'mac_address' | 'online' | 'last_heartbeat_at'>,
	now: number
): string {
	const lock = actionLockReason(d);
	if (lock) return lock;
	if (!d.model) return 'No supported hardware model linked - config updates are unavailable';
	if (!d.mac_address) return 'No MAC address reported yet - config updates are unavailable';
	return connectionBlockedReason(d, now);
}

/** Why a reboot can't be sent, or '' if it can (server 409 if not connected). */
export function rebootBlockedReason(d: Pick<Device, 'active_task' | 'online' | 'last_heartbeat_at'>, now: number): string {
	return actionLockReason(d) || connectionBlockedReason(d, now);
}

/**
 * Why a firmware upgrade can't be dispatched, or '' if it can (server 400
 * unmanaged, 409 offline).
 */
export function upgradeBlockedReason(
	d: Pick<Device, 'active_task' | 'model' | 'online' | 'last_heartbeat_at'>,
	now: number
): string {
	const lock = actionLockReason(d);
	if (lock) return lock;
	if (!d.model) return 'No supported hardware model linked - firmware upgrades are unavailable';
	return connectionBlockedReason(d, now);
}

/**
 * Why any package upgrade (the generic per-package path) can't be dispatched,
 * or '' if it can: an in-flight disruptive task or a lost connection. Unlike a
 * firmware upgrade, this has no model gate - packages upgrade on unmanaged
 * devices too.
 */
export function packageUpgradeBlockedReason(
	d: Pick<Device, 'active_task' | 'online' | 'last_heartbeat_at'>,
	now: number
): string {
	return actionLockReason(d) || connectionBlockedReason(d, now);
}

/**
 * Why the agent-upgrade button is disabled, or '' if it can be dispatched. In
 * addition to the shared package-upgrade lock (and connection) it requires the
 * device to have reported an agent version and a non-up-to-date status - a
 * redundant upgrade is a no-op that would needlessly restart the agent, and the
 * server 409s it anyway.
 */
export function agentUpgradeBlockedReason(
	d: Pick<Device, 'active_task' | 'online' | 'last_heartbeat_at' | 'agent_version' | 'agent_status'>,
	now: number
): string {
	const lock = actionLockReason(d);
	if (lock) return lock;
	if (!d.agent_version) return 'No agent version reported yet';
	if (d.agent_status === 'up-to-date') return 'Agent is up-to-date';
	if (d.agent_status === 'unsupported') return 'Agent is not supported by this controller';
	if (!d.agent_status) return 'Agent status unknown - waiting for version discovery';
	return connectionBlockedReason(d, now);
}

/**
 * Why the core-update button is disabled, or '' if it can be dispatched.
 * Mirrors agentUpgradeBlockedReason, but for the bootstrap ("core") package,
 * which is not version-pinned. A missing core version is *not* a blocker: a
 * device migrating to this controller may not report `bv` yet, and the operator
 * must still be able to push the core package onto it.
 */
export function bootstrapUpgradeBlockedReason(
	d: Pick<Device, 'active_task' | 'online' | 'last_heartbeat_at' | 'bootstrap_version' | 'bootstrap_status'>,
	now: number
): string {
	const lock = actionLockReason(d);
	if (lock) return lock;
	if (d.bootstrap_version && d.bootstrap_status === 'up-to-date') return 'Core is up-to-date';
	if (d.bootstrap_version && !d.bootstrap_status) return 'Core status unknown - waiting for version discovery';
	return connectionBlockedReason(d, now);
}

// Slack for clock skew / heartbeat timing when comparing uptime vs time since reboot request.
const REBOOT_UPTIME_SLACK_S = 10;

export type RebootVerdict = 'pending' | 'confirmed' | 'not_rebooted';

/**
 * Did the device reboot after `requestedAt`? Judged from the heartbeat's
 * uptime: the first post-request heartbeat must report an uptime shorter than
 * the time since the request. 'pending' until it arrives; 'not_rebooted' once
 * the uptime says it never restarted.
 */
export function rebootVerdict(
	requestedAt: number,
	d: Pick<Device, 'last_heartbeat_at' | 'last_heartbeat_uptime'>
): RebootVerdict {
	if (!d.last_heartbeat_at) return 'pending';
	const hb = new Date(d.last_heartbeat_at).getTime();
	if (Number.isNaN(hb) || hb <= requestedAt) return 'pending';
	const sinceRequest = (hb - requestedAt) / 1000;
	return (d.last_heartbeat_uptime ?? 0) <= sinceRequest + REBOOT_UPTIME_SLACK_S ? 'confirmed' : 'not_rebooted';
}

export interface DeviceAddress {
	address: string;
	interface?: string; // where the device reported it; unset for a configured address it has not reported
	source: 'static' | 'reported';
	/** "br-lan, static" / "static, not reported yet" / "br-lan" */
	label: string;
}

/** Every device address: configured statics first, then reported, IPv4 before IPv6. */
export function deviceAddresses(d: Pick<Device, 'ip_addresses' | 'static_ips'>): DeviceAddress[] {
	const reported = d.ip_addresses ?? [];
	const out: DeviceAddress[] = [];
	for (const address of d.static_ips ?? []) {
		const seen = reported.find((r) => r.address === address);
		out.push({
			address,
			interface: seen?.interface,
			source: 'static',
			label: seen ? `${seen.interface}, static` : 'static, inactive'
		});
	}
	const rank = (ip: DeviceIP) => (ip.family === 'ipv4' ? 0 : 2) + (/vlan_/.test(ip.interface) ? 1 : 0);
	for (const ip of [...reported].sort((a, b) => rank(a) - rank(b))) {
		if (out.some((o) => o.address === ip.address)) continue;
		out.push({ address: ip.address, interface: ip.interface, source: 'reported', label: ip.interface });
	}
	return out;
}

/** The address to show: a configured static, else first reported IPv4, else IPv6. '' without any. */
export function primaryIp(d: Pick<Device, 'ip_addresses' | 'static_ips'>): string {
	return deviceAddresses(d)[0]?.address ?? '';
}

/** Every address with where it is from: "192.168.1.5 (br-lan, static)". */
export function describeIps(d: Pick<Device, 'ip_addresses' | 'static_ips'>): string[] {
	return deviceAddresses(d).map((a) => `${a.address} (${a.label})`);
}

/** Devices ordered by name, case-insensitively; input not modified, ties keep order. */
export function sortDevicesByName<T extends Pick<Device, 'name'>>(devices: T[]): T[] {
	return [...devices].sort((a, b) => a.name.toLowerCase().localeCompare(b.name.toLowerCase()));
}
