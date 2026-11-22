import { test } from 'node:test';
import assert from 'node:assert/strict';
import { deviceCsv, DEVICE_CSV_HEADER } from './deviceCsv.ts';
import type { Device } from './types.ts';

const NOW = Date.parse('2026-10-31T18:00:00Z');
const dev = (o: Partial<Device>): Device => ({ id: 1, name: 'ap-1', connect_id: 'c1', group_id: 2, created_at: '2026-01-01T00:00:00Z', ...o });
const lines = (csv: string) => csv.split('\r\n').map((l) => l.split(','));

test('every row has as many fields as the header', () => {
	const csv = deviceCsv([dev({}), dev({ id: 2, online: true, cpu_cores: 2, model: 'x' })], () => 'G', new Map(), NOW);
	const rows = lines(csv);
	assert.equal(rows.length, 3);
	for (const r of rows) assert.equal(r.length, DEVICE_CSV_HEADER.length);
});

test('monitoring values are filled in, derived load percent uses the core count', () => {
	const stats = new Map([
		[
			1,
			{
				'cpu-load': { recorded_at: '2026-10-31T17:59:00Z', value: { load1: 0.5, load5: 1, load15: 0.25 } },
				'ram-usage': { recorded_at: '2026-10-31T17:59:30Z', value: { used_percent: 40, used_kb: 100, total_kb: 250 } }
			}
		]
	]);
	const csv = deviceCsv([dev({ online: true, cpu_cores: 4, last_heartbeat_at: '2026-10-31T17:59:55Z', last_heartbeat_uptime: 90 })], () => 'G', stats, NOW);
	const [head, row] = lines(csv);
	const get = (k: string) => row[head.indexOf(k)];
	assert.equal(get('cpu_load5'), '1');
	assert.equal(get('cpu_load5_percent'), '25');
	assert.equal(get('ram_used_percent'), '40');
	assert.equal(get('ram_total_kb'), '250');
	assert.equal(get('flash_used_percent'), '');
	assert.equal(get('stats_recorded_at'), '2026-10-31T17:59:30.000Z');
	assert.equal(get('uptime_seconds'), '90');
	assert.equal(get('status'), 'online');
	assert.equal(get('group_id'), '2');
});

test('without core count there is no load percent; offline devices have no uptime', () => {
	const stats = new Map([[1, { 'cpu-load': { recorded_at: '2026-10-31T17:00:00Z', value: { load5: 1 } } }]]);
	const [head, row] = lines(deviceCsv([dev({ online: false, last_heartbeat_uptime: 500 })], () => 'G', stats, NOW));
	assert.equal(row[head.indexOf('cpu_load5_percent')], '');
	assert.equal(row[head.indexOf('uptime_seconds')], '');
	assert.equal(row[head.indexOf('status')], 'offline');
});

test('the IP column holds every address with its interface', () => {
	const ips = [
		{ interface: 'br-lan', address: '10.0.0.2', family: 'ipv4' as const },
		{ interface: 'br-lan', address: '2001:db8::1', family: 'ipv6' as const }
	];
	const [head, row] = lines(deviceCsv([dev({ ip_addresses: ips })], () => 'G', new Map(), NOW));
	assert.equal(row[head.indexOf('ip_addresses')], '10.0.0.2 (br-lan); 2001:db8::1 (br-lan)');
});

test('the agent and firmware versions are exported', () => {
	const [head, row] = lines(deviceCsv([dev({ firmware_version: '25.12.6', agent_version: '1.1.1' })], () => 'G', new Map(), NOW));
	assert.equal(row[head.indexOf('firmware_version')], '25.12.6');
	assert.equal(row[head.indexOf('agent_version')], '1.1.1');
});

test('the firmware status is exported', () => {
	const [head, row] = lines(deviceCsv([dev({ firmware_version: '24.10.8', firmware_status: 'outdated' })], () => 'G', new Map(), NOW));
	assert.equal(row[head.indexOf('firmware_status')], 'outdated');
});

test('the agent status is exported', () => {
	const [head, row] = lines(deviceCsv([dev({ agent_version: '1.1.1', agent_status: 'outdated' })], () => 'G', new Map(), NOW));
	assert.equal(row[head.indexOf('agent_status')], 'outdated');
});

test('the Wi-Fi client count is exported', () => {
	const [head, row] = lines(deviceCsv([dev({ wifi_client_count: 12 })], () => 'G', new Map(), NOW));
	assert.equal(row[head.indexOf('wifi_clients')], '12');
});
