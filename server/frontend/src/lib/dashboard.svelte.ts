// Shared group-dashboard data: GroupStats fetches the whole dashboard once, and
// both the charts and GroupDevices read from here (module-level rune, like clock).
import { api } from '$lib/api';
import type { RollupPoint, WifiSSIDBucket } from '$lib/stats';
import type { GroupDeviceRow } from '$lib/groupDevices';

export interface DashboardSeries {
	points: RollupPoint[];
}

export interface DashboardData {
	group_id: number;
	granularity: string;
	series: Record<string, DashboardSeries>;
	wifi_ssid: { points: WifiSSIDBucket[] };
	devices: GroupDeviceRow[];
}

export const dashboard = $state({
	loading: false,
	error: '',
	data: null as DashboardData | null
});

let seq = 0;

export async function loadDashboard(groupId: number, granularity: string, from: number, to: number): Promise<void> {
	const mine = ++seq;
	dashboard.loading = true;
	try {
		const query = `granularity=${granularity}&from=${encodeURIComponent(
			new Date(from).toISOString()
		)}&to=${encodeURIComponent(new Date(to).toISOString())}`;
		const data = await api.get<DashboardData>(`/api/stats_group/${groupId}/dashboard?${query}`);
		if (mine !== seq) return;
		dashboard.data = data;
		dashboard.error = '';
	} catch {
		if (mine !== seq) return;
		dashboard.error = 'Failed to load the dashboard statistics.';
		dashboard.data = null;
	} finally {
		if (mine === seq) dashboard.loading = false;
	}
}
