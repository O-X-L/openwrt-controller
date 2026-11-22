import { test } from 'node:test';
import assert from 'node:assert/strict';
import { STALE_AFTER_MS, deviceMetric, severity, sortRows, type GroupDeviceRow } from './groupDevices.ts';

const NOW = Date.parse('2026-10-31T18:00:00Z');
const ago = (ms: number) => new Date(NOW - ms).toISOString();

function row(id: number, name: string, over: Partial<GroupDeviceRow> = {}, stats: GroupDeviceRow['stats'] = {}): GroupDeviceRow {
	return { id, name, group_id: 1, online: true, last_heartbeat_at: ago(5_000), stats, ...over };
}
const cpu = (load5: number, age = 10_000) => ({ 'cpu-load': { recorded_at: ago(age), value: { load1: load5, load5, load15: load5 } } });
const ram = (used: number, age = 10_000) => ({ 'ram-usage': { recorded_at: ago(age), value: { used_percent: used } } });

test('CPU load becomes a percentage of the device capacity once its cores are known', () => {
	const m = deviceMetric(row(1, 'a', { cpu_cores: 4 }, cpu(2)), 'cpu', NOW);
	assert.deepEqual(m && [m.value, m.kind], [50, 'percent']);
});

test('without the core count the CPU stays a raw load average and has no meter', () => {
	for (const cores of [undefined, 0]) {
		const m = deviceMetric(row(1, 'a', { cpu_cores: cores }, cpu(0.42)), 'cpu', NOW);
		assert.deepEqual(m && [m.value, m.kind], [0.42, 'load']);
	}
});

test('memory and disks read their used percentage', () => {
	const stats = {
		...ram(41.5),
		'diskspace-usage-main': { recorded_at: ago(1000), value: { used_percent: 7 } },
		'diskspace-usage-tmp': { recorded_at: ago(1000), value: { used_percent: 3 } }
	};
	const r = row(1, 'a', {}, stats);
	assert.equal(deviceMetric(r, 'memory', NOW)?.value, 41.5);
	assert.equal(deviceMetric(r, 'flash', NOW)?.value, 7);
	assert.equal(deviceMetric(r, 'tmp', NOW)?.value, 3);
});

test('a metric the device has not reported (or reported as junk) is missing', () => {
	assert.equal(deviceMetric(row(1, 'a'), 'memory', NOW), undefined);
	assert.equal(deviceMetric(row(1, 'a', {}, { 'ram-usage': { recorded_at: ago(0), value: {} } }), 'memory', NOW), undefined);
	assert.equal(deviceMetric(row(1, 'a', {}, { 'ram-usage': { recorded_at: ago(0), value: { used_percent: NaN } } }), 'memory', NOW), undefined);
});

test('a value that is too old is flagged stale, a fresh one is not', () => {
	assert.equal(deviceMetric(row(1, 'a', {}, ram(10, STALE_AFTER_MS)), 'memory', NOW)?.stale, false);
	assert.equal(deviceMetric(row(1, 'a', {}, ram(10, STALE_AFTER_MS + 1)), 'memory', NOW)?.stale, true);
	assert.equal(deviceMetric(row(1, 'a', {}, { 'ram-usage': { recorded_at: 'nope', value: { used_percent: 1 } } }), 'memory', NOW)?.stale, true);
});

test('severity thresholds', () => {
	assert.deepEqual([0, 74.9, 75, 89.9, 90, 100, 250].map(severity), ['ok', 'ok', 'warning', 'warning', 'critical', 'critical', 'critical']);
});

test('rows sort by name regardless of case, in both directions', () => {
	const rows = [row(1, 'zeta'), row(2, 'Alpha'), row(3, 'mike')];
	assert.deepEqual(sortRows(rows, 'name', 'asc', NOW).map((r) => r.name), ['Alpha', 'mike', 'zeta']);
	assert.deepEqual(sortRows(rows, 'name', 'desc', NOW).map((r) => r.name), ['zeta', 'mike', 'Alpha']);
	assert.deepEqual(rows.map((r) => r.name), ['zeta', 'Alpha', 'mike'], 'the input is not modified');
});

test('rows sort by a metric, devices without a value always last', () => {
	const rows = [row(1, 'a', {}, ram(30)), row(2, 'b'), row(3, 'c', {}, ram(80)), row(4, 'd', {}, ram(55))];
	assert.deepEqual(sortRows(rows, 'memory', 'asc', NOW).map((r) => r.name), ['a', 'd', 'c', 'b']);
	assert.deepEqual(sortRows(rows, 'memory', 'desc', NOW).map((r) => r.name), ['c', 'd', 'a', 'b']);
});

test('rows sort by CPU percentage across devices with different core counts', () => {
	const rows = [
		row(1, 'two-cores', { cpu_cores: 2 }, cpu(1)), // 50%
		row(2, 'eight-cores', { cpu_cores: 8 }, cpu(2)), // 25%
		row(3, 'one-core', { cpu_cores: 1 }, cpu(0.9)) // 90%
	];
	assert.deepEqual(sortRows(rows, 'cpu', 'desc', NOW).map((r) => r.name), ['one-core', 'two-cores', 'eight-cores']);
});

test('rows sort by connection state: online first, then contact lost, then offline', () => {
	const rows = [
		row(1, 'gone', { online: false, last_heartbeat_at: ago(10 * 60_000) }),
		row(2, 'fine', { last_heartbeat_at: ago(2_000) }),
		row(3, 'flaky', { last_heartbeat_at: ago(60_000) })
	];
	assert.deepEqual(sortRows(rows, 'status', 'asc', NOW).map((r) => r.name), ['fine', 'flaky', 'gone']);
	assert.deepEqual(sortRows(rows, 'status', 'desc', NOW).map((r) => r.name), ['gone', 'flaky', 'fine']);
});

test('equal values keep the order they came in', () => {
	const rows = [row(1, 'a', {}, ram(50)), row(2, 'b', {}, ram(50)), row(3, 'c', {}, ram(50))];
	assert.deepEqual(sortRows(rows, 'memory', 'asc', NOW).map((r) => r.name), ['a', 'b', 'c']);
	assert.deepEqual(sortRows(rows, 'memory', 'desc', NOW).map((r) => r.name), ['a', 'b', 'c']);
});
