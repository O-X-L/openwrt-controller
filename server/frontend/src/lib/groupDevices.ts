// Logic of the per-device overview in a group's statistics: reading each
// device's latest values out of GET /api/stats_group/{id}/devices, judging how
// busy they are, and sorting. Pure - unit-tested.

import { connectionState, type ConnectionState } from './device.ts';

export interface DeviceStatValue {
	recorded_at: string;
	value: Record<string, number>;
}

export interface GroupDeviceRow {
	id: number;
	name: string;
	group_id: number;
	model?: string;
	online: boolean;
	last_heartbeat_at?: string;
	cpu_cores?: number;
	stats: Record<string, DeviceStatValue>;
}

export type MetricKey = 'cpu' | 'memory' | 'flash' | 'tmp';

// Which monitoring task and field each column reads.
const SOURCES: Record<MetricKey, { task: string; field: string }> = {
	cpu: { task: 'cpu-load', field: 'load5' },
	memory: { task: 'ram-usage', field: 'used_percent' },
	flash: { task: 'diskspace-usage-main', field: 'used_percent' },
	tmp: { task: 'diskspace-usage-tmp', field: 'used_percent' }
};

/** A value reported this long ago is shown as stale: the device has gone quiet. */
export const STALE_AFTER_MS = 5 * 60_000;

export interface Metric {
	value: number;
	// 'percent' fills a meter; a CPU load without the device's core count can only be a raw load average.
	kind: 'percent' | 'load';
	recordedAt: number;
	stale: boolean;
}

export function deviceMetric(row: GroupDeviceRow, key: MetricKey, now: number): Metric | undefined {
	const source = SOURCES[key];
	const stat = row.stats?.[source.task];
	const raw = stat?.value?.[source.field];
	if (typeof raw !== 'number' || !Number.isFinite(raw)) return undefined;
	const recordedAt = new Date(stat.recorded_at).getTime();
	const stale = Number.isNaN(recordedAt) || now - recordedAt > STALE_AFTER_MS;

	if (key === 'cpu') {
		// a load average is only a percentage of the device's capacity once its core count is known
		const cores = row.cpu_cores ?? 0;
		return cores > 0
			? { value: (raw / cores) * 100, kind: 'percent', recordedAt, stale }
			: { value: raw, kind: 'load', recordedAt, stale };
	}
	return { value: raw, kind: 'percent', recordedAt, stale };
}

export type Severity = 'ok' | 'warning' | 'critical';

/** How worried to be about a percentage: it fills a meter in the matching colour. */
export function severity(percent: number): Severity {
	if (percent >= 90) return 'critical';
	if (percent >= 75) return 'warning';
	return 'ok';
}

export type SortKey = 'name' | 'status' | MetricKey;
export type SortDir = 'asc' | 'desc';

const STATE_ORDER: Record<ConnectionState, number> = { online: 0, contact_lost: 1, offline: 2 };

/**
 * Rows sorted by a column. A device without a value for the sorted metric
 * always goes last, whichever way it is sorted. The input is not modified and
 * ties keep their order.
 */
export function sortRows(rows: GroupDeviceRow[], key: SortKey, dir: SortDir, now: number): GroupDeviceRow[] {
	const sign = dir === 'asc' ? 1 : -1;
	const keyed = rows.map((row, index) => {
		let value: number | string | undefined;
		if (key === 'name') value = row.name.toLowerCase();
		else if (key === 'status') value = STATE_ORDER[connectionState(row, now)];
		else value = deviceMetric(row, key, now)?.value;
		return { row, index, value };
	});
	keyed.sort((a, b) => {
		if (a.value === undefined && b.value === undefined) return a.index - b.index;
		if (a.value === undefined) return 1;
		if (b.value === undefined) return -1;
		const cmp = typeof a.value === 'string' ? a.value.localeCompare(b.value as string) : (a.value as number) - (b.value as number);
		return cmp !== 0 ? sign * cmp : a.index - b.index;
	});
	return keyed.map((k) => k.row);
}
