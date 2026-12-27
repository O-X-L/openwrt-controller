import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
	actionLockReason,
	agentUpgradeBlockedReason,
	applyBlockedReason,
	bootstrapUpgradeBlockedReason,
	connectionBlockedReason,
	connectionState,
	CONTACT_LOST_AFTER_MS,
	isOnline,
	OFFLINE_AFTER_MS,
	packageUpgradeBlockedReason,
	rebootBlockedReason,
	upgradeBlockedReason
} from './device.ts';

const NOW = Date.parse('2026-10-31T18:00:00Z');
const ago = (ms: number) => new Date(NOW - ms).toISOString();

test('a recent heartbeat is online, even if the broker already saw the disconnect', () => {
	assert.equal(connectionState({ online: false, last_heartbeat_at: ago(2_000) }, NOW), 'online');
});

test('the state changes exactly at the contact-lost and offline thresholds', () => {
	const at = (ms: number) => connectionState({ online: true, last_heartbeat_at: ago(ms) }, NOW);
	assert.equal(at(CONTACT_LOST_AFTER_MS), 'online');
	assert.equal(at(CONTACT_LOST_AFTER_MS + 1), 'contact_lost');
	assert.equal(at(OFFLINE_AFTER_MS), 'contact_lost');
	assert.equal(at(OFFLINE_AFTER_MS + 1), 'offline');
});

test('the thresholds are 30 s and 2 min', () => {
	assert.equal(CONTACT_LOST_AFTER_MS, 30_000);
	assert.equal(OFFLINE_AFTER_MS, 120_000);
});

test('a heartbeat in the future (clock skew) counts as online', () => {
	assert.equal(connectionState({ online: false, last_heartbeat_at: ago(-5_000) }, NOW), 'online');
});

test('an unparseable heartbeat time does not flag the device', () => {
	assert.equal(connectionState({ online: true, last_heartbeat_at: 'garbage' }, NOW), 'online');
});

test('without any heartbeat the connect flag decides', () => {
	assert.equal(connectionState({ online: true }, NOW), 'online');
	assert.equal(connectionState({ online: false }, NOW), 'offline');
	assert.equal(connectionState({}, NOW), 'offline');
});

test('apply is blocked for unmanaged, MAC-less and offline devices, with a reason', () => {
	assert.match(applyBlockedReason({ online: true }, NOW), /hardware model/);
	assert.match(applyBlockedReason({ model: 'm', online: true }, NOW), /MAC address/);
	assert.equal(applyBlockedReason({ model: 'm', mac_address: 'aa:bb:cc:dd:ee:ff', online: false }, NOW), 'Device is offline');
	assert.equal(applyBlockedReason({ model: 'm', mac_address: 'aa:bb:cc:dd:ee:ff', online: true }, NOW), '');
	assert.equal(applyBlockedReason({ model: 'm', mac_address: 'aa:bb:cc:dd:ee:ff' }, NOW), 'Device is offline');
});

test('an unmanaged device is reported as such even while offline', () => {
	assert.match(applyBlockedReason({ online: false }, NOW), /hardware model/);
});

test('reboot is blocked only while the device is offline', () => {
	assert.equal(rebootBlockedReason({ online: true }, NOW), '');
	assert.notEqual(rebootBlockedReason({ online: false }, NOW), '');
	assert.notEqual(rebootBlockedReason({}, NOW), '');
});

test('upgrade is blocked for unmanaged and offline devices, with a reason', () => {
	assert.match(upgradeBlockedReason({ online: true }, NOW), /hardware model/);
	assert.match(upgradeBlockedReason({ online: false }, NOW), /hardware model/);
	assert.equal(upgradeBlockedReason({ model: 'm', online: false }, NOW), 'Device is offline');
	assert.equal(upgradeBlockedReason({ model: 'm', online: true }, NOW), '');
});

test('an active reboot/upgrade/package-upgrade task locks every action, whatever the connection state', () => {
	assert.equal(actionLockReason({}), '');
	assert.match(actionLockReason({ active_task: 'reboot' }), /Reboot in progress/);
	assert.match(actionLockReason({ active_task: 'upgrade' }), /upgrade in progress/);
	assert.match(actionLockReason({ active_task: 'package-upgrade' }), /Package upgrade in progress/);

	const managed = { model: 'm', mac_address: 'aa:bb:cc:dd:ee:ff' };
	for (const active of [{ active_task: 'reboot' }, { active_task: 'upgrade' }, { active_task: 'package-upgrade' }] as const) {
		// even an online device is locked, and the lock reason wins over "offline"
		assert.equal(rebootBlockedReason({ ...active, online: true }, NOW), actionLockReason(active), 'reboot');
		assert.equal(applyBlockedReason({ ...managed, ...active, online: true }, NOW), actionLockReason(active), 'apply');
		assert.equal(upgradeBlockedReason({ ...managed, ...active, online: true }, NOW), actionLockReason(active), 'upgrade');
		assert.equal(packageUpgradeBlockedReason({ ...active, online: true }, NOW), actionLockReason(active), 'package upgrade');
	}
});

test('package upgrades are blocked only by an in-flight task or a lost connection (no model gate)', () => {
	assert.equal(packageUpgradeBlockedReason({ online: true }, NOW), '');
	assert.equal(packageUpgradeBlockedReason({ online: false }, NOW), 'Device is offline');
	assert.equal(packageUpgradeBlockedReason({ active_task: 'reboot', online: true }, NOW), actionLockReason({ active_task: 'reboot' }));
});

test('an agent upgrade is blocked without a reported version, when up-to-date or unsupported, and offline', () => {
	assert.match(agentUpgradeBlockedReason({ online: true }, NOW), /No agent version/);
	assert.equal(
		agentUpgradeBlockedReason({ agent_version: '1.3.6', agent_status: 'up-to-date', online: true }, NOW),
		'Agent is up-to-date'
	);
	assert.match(agentUpgradeBlockedReason({ agent_version: '1.2.0', agent_status: 'unsupported', online: true }, NOW), /not supported/);
	assert.match(agentUpgradeBlockedReason({ agent_version: '1.3.4', online: true }, NOW), /status unknown/);
	assert.equal(
		agentUpgradeBlockedReason({ agent_version: '1.3.4', agent_status: 'update-available', online: true }, NOW),
		''
	);
	assert.equal(
		agentUpgradeBlockedReason({ agent_version: '1.3.4', agent_status: 'outdated', online: false }, NOW),
		'Device is offline'
	);
	assert.equal(
		agentUpgradeBlockedReason({ agent_version: '1.3.6', agent_status: 'up-to-date', active_task: 'reboot', online: true }, NOW),
		actionLockReason({ active_task: 'reboot' })
	);
});

test('a core update is blocked only when up-to-date, status unknown, or offline', () => {
	// no reported version (initial migration) is not a blocker - online means allowed
	assert.equal(bootstrapUpgradeBlockedReason({ online: true }, NOW), '');
	assert.equal(
		bootstrapUpgradeBlockedReason({ bootstrap_version: '1.3.6', bootstrap_status: 'up-to-date', online: true }, NOW),
		'Core is up-to-date'
	);
	assert.match(bootstrapUpgradeBlockedReason({ bootstrap_version: '1.3.4', online: true }, NOW), /status unknown/);
	assert.equal(
		bootstrapUpgradeBlockedReason({ bootstrap_version: '1.3.4', bootstrap_status: 'update-available', online: true }, NOW),
		''
	);
	assert.equal(
		bootstrapUpgradeBlockedReason({ bootstrap_version: '1.3.4', bootstrap_status: 'update-available', online: false }, NOW),
		'Device is offline'
	);
	// offline still blocks even without a reported version
	assert.equal(bootstrapUpgradeBlockedReason({ online: false }, NOW), 'Device is offline');
});

// The badge (connectionState), the uptime display (isOnline) and the action
// buttons (applyBlockedReason/rebootBlockedReason) must never disagree about
// whether a device is online - the regression that prompted this is a device
// whose broker `online` flag was stuck false while its heartbeats were still
// recent: the badge showed Online, but the uptime was '-' and the buttons were
// greyed out. Every snapshot here asserts the three agree.
test('badge, uptime and buttons agree on the device state for every snapshot', () => {
	const managed = { model: 'm', mac_address: 'aa:bb:cc:dd:ee:ff' };
	const snapshots: { label: string; d: { online?: boolean; last_heartbeat_at?: string } }[] = [
		{ label: 'connected, no heartbeat yet', d: { online: true } },
		{ label: 'never connected', d: { online: false } },
		{ label: 'recent heartbeat but flag stuck false', d: { online: false, last_heartbeat_at: ago(2_000) } },
		{ label: 'contact lost, flag true', d: { online: true, last_heartbeat_at: ago(CONTACT_LOST_AFTER_MS + 1) } },
		{ label: 'contact lost, flag false', d: { online: false, last_heartbeat_at: ago(CONTACT_LOST_AFTER_MS + 1) } },
		{ label: 'offline, stale heartbeat', d: { online: true, last_heartbeat_at: ago(OFFLINE_AFTER_MS + 1) } },
		{ label: 'offline, nothing reported', d: {} }
	];

	for (const { label, d } of snapshots) {
		const state = connectionState(d, NOW);
		const online = state === 'online';
		assert.equal(isOnline(d, NOW), online, `${label}: isOnline`);
		assert.equal(rebootBlockedReason(d, NOW) === '', online, `${label}: reboot button`);
		assert.equal(applyBlockedReason({ ...managed, ...d }, NOW) === '', online, `${label}: apply button`);
		if (!online) {
			assert.equal(rebootBlockedReason(d, NOW), connectionBlockedReason(d, NOW), `${label}: reboot reason matches state`);
		}
	}
});

test('rebootVerdict compares the uptime of the first later heartbeat with the time since the request', async () => {
	const { rebootVerdict } = await import('./device.ts');
	const req = NOW;
	const hb = (afterMs: number, uptime: number) => ({
		last_heartbeat_at: new Date(req + afterMs).toISOString(),
		last_heartbeat_uptime: uptime
	});
	assert.equal(rebootVerdict(req, {}), 'pending');
	assert.equal(rebootVerdict(req, hb(-5_000, 90_000)), 'pending'); // heartbeat from before the request
	assert.equal(rebootVerdict(req, hb(60_000, 25)), 'confirmed');
	assert.equal(rebootVerdict(req, hb(60_000, 90_000)), 'not_rebooted');
});

test('primaryIp prefers IPv4, then a non-VLAN interface, and is empty without addresses', async () => {
	const { primaryIp, describeIps } = await import('./device.ts');
	const v4 = (address: string, iface: string) => ({ address, interface: iface, family: 'ipv4' as const });
	const v6 = { address: '2001:db8::1', interface: 'br-lan', family: 'ipv6' as const };
	assert.equal(primaryIp({}), '');
	assert.equal(primaryIp({ ip_addresses: [] }), '');
	assert.equal(primaryIp({ ip_addresses: [v6] }), '2001:db8::1');
	assert.equal(primaryIp({ ip_addresses: [v6, v4('10.0.0.2', 'br-lan')] }), '10.0.0.2');
	assert.equal(primaryIp({ ip_addresses: [v4('10.9.0.2', 'br-vlan_ab12cd'), v4('10.0.0.2', 'br-lan')] }), '10.0.0.2');
	assert.equal(primaryIp({ ip_addresses: [v4('10.9.0.2', 'br-vlan_ab12cd')] }), '10.9.0.2');
	assert.deepEqual(describeIps({ ip_addresses: [v4('10.0.0.2', 'br-lan')] }), ['10.0.0.2 (br-lan)']);

	// a configured static address wins, and is one entry with the reported one
	const both = { ip_addresses: [v4('10.0.0.9', 'br-lan'), v4('10.0.0.2', 'br-lan')], static_ips: ['10.0.0.2'] };
	assert.equal(primaryIp(both), '10.0.0.2');
	assert.deepEqual(describeIps(both), ['10.0.0.2 (br-lan, static)', '10.0.0.9 (br-lan)']);
	// configured but not reported (yet)
	assert.deepEqual(describeIps({ static_ips: ['10.0.0.2'] }), ['10.0.0.2 (static, inactive)']);
	assert.equal(primaryIp({ static_ips: ['10.0.0.2'] }), '10.0.0.2');
});

test('sortDevicesByName orders by name case-insensitively without mutating the input', async () => {
	const { sortDevicesByName } = await import('./device.ts');
	const rows = [{ name: 'zeta' }, { name: 'Alpha' }, { name: 'mike' }];
	assert.deepEqual(sortDevicesByName(rows).map((r) => r.name), ['Alpha', 'mike', 'zeta']);
	assert.deepEqual(rows.map((r) => r.name), ['zeta', 'Alpha', 'mike'], 'the input is not modified');
});
