// The device list's CSV export: one flat row per device, the device's own
// fields plus the latest monitoring values. Pure - unit-tested.

import { connectionState, describeIps } from './device.ts';
import { describeSsid } from './ssid.ts';
import { toCsv } from './csv.ts';
import type { Device } from './types.ts';
import type { GroupDeviceRow } from './groupDevices.ts';

export const DEVICE_CSV_HEADER = [
	'id',
	'name',
	'connect_id',
	'group_id',
	'group',
	'mac_address',
	'ip_addresses',
	'static_ips',
	'ssids',
	'wifi_clients',
	'model',
	'firmware_version',
	'firmware_status',
	'agent_version',
	'agent_status',
	'status',
	'connected',
	'uptime_seconds',
	'config_status',
	'cpu_cores',
	'cpu_load1',
	'cpu_load5',
	'cpu_load15',
	'cpu_load5_percent',
	'ram_used_percent',
	'ram_used_kb',
	'ram_total_kb',
	'flash_used_percent',
	'flash_used_kb',
	'flash_total_kb',
	'tmp_used_percent',
	'tmp_used_kb',
	'tmp_total_kb',
	'stats_recorded_at',
	'last_heartbeat_at',
	'last_config_update_at',
	'last_online_change_at',
	'created_at',
	'comment'
];

type Stats = GroupDeviceRow['stats'];

const field = (stats: Stats | undefined, task: string, name: string): number | undefined => {
	const v = stats?.[task]?.value?.[name];
	return typeof v === 'number' && Number.isFinite(v) ? v : undefined;
};

/** When the newest monitoring value of the device was recorded (ISO), or ''. */
function newestRecordedAt(stats: Stats | undefined): string {
	let newest = 0;
	for (const s of Object.values(stats ?? {})) {
		const t = new Date(s.recorded_at).getTime();
		if (!Number.isNaN(t) && t > newest) newest = t;
	}
	return newest ? new Date(newest).toISOString() : '';
}

export function deviceCsv(
	devices: Device[],
	groupName: (id: number) => string,
	statsById: Map<number, Stats>,
	now: number
): string {
	const rows = devices.map((d) => {
		const st = statsById.get(d.id);
		const load5 = field(st, 'cpu-load', 'load5');
		const cores = d.cpu_cores ?? 0;
		return [
			d.id,
			d.name,
			d.connect_id,
			d.group_id,
			groupName(d.group_id),
			d.mac_address ?? '',
			describeIps(d).join('; '),
			(d.static_ips ?? []).join('; '),
			(d.ssids ?? []).map(describeSsid).join('; '),
			d.wifi_client_count ?? '',
			d.model ?? 'unmanaged',
			d.firmware_version ?? '',
			d.firmware_status ?? '',
			d.agent_version ?? '',
			d.agent_status ?? '',
			connectionState(d, now).replace('_', ' '),
			d.online ?? false,
			d.online ? (d.last_heartbeat_uptime ?? '') : '',
			d.config_status ?? '',
			cores || '',
			field(st, 'cpu-load', 'load1'),
			load5,
			field(st, 'cpu-load', 'load15'),
			load5 !== undefined && cores > 0 ? Math.round((load5 / cores) * 10000) / 100 : '',
			field(st, 'ram-usage', 'used_percent'),
			field(st, 'ram-usage', 'used_kb'),
			field(st, 'ram-usage', 'total_kb'),
			field(st, 'diskspace-usage-main', 'used_percent'),
			field(st, 'diskspace-usage-main', 'used_kb'),
			field(st, 'diskspace-usage-main', 'total_kb'),
			field(st, 'diskspace-usage-tmp', 'used_percent'),
			field(st, 'diskspace-usage-tmp', 'used_kb'),
			field(st, 'diskspace-usage-tmp', 'total_kb'),
			newestRecordedAt(st),
			d.last_heartbeat_at ?? '',
			d.last_config_update_at ?? '',
			d.last_online_change_at ?? '',
			d.created_at,
			d.comment ?? ''
		];
	});
	return toCsv(DEVICE_CSV_HEADER, rows);
}
