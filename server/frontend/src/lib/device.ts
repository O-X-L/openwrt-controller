import type { Device, DeviceIP } from './types';

// How long since the last heartbeat (the agent sends one every 10 s) before a
// device is shown as "contact lost", and then as offline. Deliberately
// generous: a short network hiccup must not flap the state.
export const CONTACT_LOST_AFTER_MS = 30_000;
export const OFFLINE_AFTER_MS = 120_000;

export type ConnectionState = 'online' | 'contact_lost' | 'offline';

/**
 * The state shown for a device, from the age of its last heartbeat - not
 * from the broker's instant connect/disconnect flag, which would flip to
 * offline the moment a connection drops. A device that is connected but has
 * not sent a heartbeat yet counts as online; one that never has been seen at
 * all is offline. A heartbeat time in the future (clock skew) reads as
 * "just now".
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
 * Whether the device currently reads as online (a recent heartbeat) - the
 * single source of truth the badge, the uptime display and the action
 * buttons all share, so the WebUI can never disagree about a device's state.
 * The broker's instant `online` connect/disconnect flag is deliberately *not*
 * used: it can lag behind (a device that reconnected can still be flagged
 * offline) while a heartbeat is the one signal that can only arrive over a
 * live connection.
 */
export function isOnline(d: Pick<Device, 'online' | 'last_heartbeat_at'>, now: number): boolean {
	return connectionState(d, now) === 'online';
}

/**
 * Why an action can't be sent to this device right now because of its
 * connection state, or '' if it can. Mirrors the badge's state so the
 * buttons never contradict it.
 */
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
 * Why every action on this device is currently locked, or '' if it isn't: an
 * in-flight reboot/upgrade task greys out all action buttons until it settles.
 * Checked first by every *BlockedReason below, since it takes precedence over
 * the connection state (a device is also offline mid-reboot/upgrade).
 */
export function actionLockReason(d: Pick<Device, 'active_task'>): string {
	if (d.active_task === 'upgrade') return 'Firmware upgrade in progress - wait for it to finish';
	if (d.active_task === 'reboot') return 'Reboot in progress - wait for the device to come back';
	return '';
}

/**
 * Why a config update can't be applied to this device right now, or '' if it
 * can. The server enforces the same rules (apply_config answers 400 for an
 * unmanaged or MAC-less device and 409 for an offline one) - this just keeps
 * the button from offering something that can't work.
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

/**
 * Why a reboot can't be sent to this device right now, or '' if it can. The
 * server answers 409 for a device that is not connected; unlike a config
 * update it works for an unmanaged device too.
 */
export function rebootBlockedReason(d: Pick<Device, 'active_task' | 'online' | 'last_heartbeat_at'>, now: number): string {
	return actionLockReason(d) || connectionBlockedReason(d, now);
}

/**
 * Why a firmware upgrade can't be dispatched to this device right now, or '' if
 * it can. The server rejects an unmanaged device (400) and an offline one (409);
 * this just keeps the button from offering something that can't work.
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

// Slack for clock differences and the heartbeat's own timing when comparing
// an uptime against the time since the reboot was requested.
const REBOOT_UPTIME_SLACK_S = 10;

export type RebootVerdict = 'pending' | 'confirmed' | 'not_rebooted';

/**
 * Did the device actually reboot after the request at `requestedAt` (ms)? Judged
 * from the heartbeat's uptime: the first heartbeat after the request must
 * report an uptime shorter than the time since the request - a device that
 * kept running would report a larger one. 'pending' until such a heartbeat
 * arrives; 'not_rebooted' once one did and the uptime says it never restarted.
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

/**
 * Every address of a device: the configured static ones first (a static one
 * the device also reports is one entry, with its interface), then the other
 * reported ones, IPv4 before IPv6.
 */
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

/**
 * The address to show for a device: a configured static one if there is
 * one, else the first reported IPv4, else IPv6 - an interface that is not one
 * of our VLAN interfaces (br-vlan_<uid>) first. '' without any.
 */
export function primaryIp(d: Pick<Device, 'ip_addresses' | 'static_ips'>): string {
	return deviceAddresses(d)[0]?.address ?? '';
}

/** Every address with where it is from: "192.168.1.5 (br-lan, static)". */
export function describeIps(d: Pick<Device, 'ip_addresses' | 'static_ips'>): string[] {
	return deviceAddresses(d).map((a) => `${a.address} (${a.label})`);
}
