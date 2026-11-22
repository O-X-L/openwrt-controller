<script lang="ts">
	import { onMount } from 'svelte';
	import { Button } from '$shadcn/components/ui/button';
	import LineChart from '$lib/components/LineChart.svelte';
	import { api } from '$lib/api';
	import { startPolling } from '$lib/poll';
	import { formatUptime } from '$lib/format';
	import type { SawtoothResponse } from '$lib/types';
	import {
		RANGES,
		RAW_SAMPLE_LIMIT,
		MIN_CPU_LOAD_SCALE,
		MIN_NETWORK_SCALE_BPS,
		axisTop,
		bytesToBits,
		formatBitRate,
		formatBitRateTick,
		formatKb,
		formatKbTick,
		formatLoad,
		formatPercent,
		formatPercentTick,
		loadToPercent,
		parseSamples,
		rollupSeries,
		sampleSeries,
		wifiSSIDSeries,
		wifiTotalCountSeries,
		wifiTotalSignalPoints,
		type Point,
		type RangeId,
		type RawStat,
		type RollupPoint,
		type Sample,
		type Series,
		type WifiSSIDBucket
	} from '$lib/stats';

	let { deviceId, cpuCores }: { deviceId: number; cpuCores?: number } = $props();

	// Data older than the monitor interval is no use to refresh: stats arrive once a minute by default.
	const REFRESH_MS = 30_000;

	let rangeId = $state<RangeId>('6h');
	const range = $derived(RANGES.find((r) => r.id === rangeId) ?? RANGES[1]);

	let domain = $state<[number, number]>([Date.now() - 6 * 3600_000, Date.now()]);
	let loading = $state(false);
	let error = $state('');

	let cpu = $state<Series[]>([]);
	let memory = $state<Series[]>([]);
	let agentMemory = $state<Series[]>([]);
	let disk = $state<Series[]>([]);
	let network = $state<Series[]>([]);
	let uptime = $state<Series[]>([]);
	let wifiCount = $state<Series[]>([]);
	let wifiQuality = $state<Series[]>([]);
	let wifiSSIDs = $state<Series[]>([]);

	let requestSeq = 0; // only the newest request may update the charts

	const rawTask = async (task: string, since: number): Promise<Sample[]> =>
		parseSamples(await api.get<RawStat[]>(`/api/stats_device/${deviceId}/last/${task}?n=${RAW_SAMPLE_LIMIT}`), since);

	const rollupTask = async (task: string, granularity: string, from: number, to: number): Promise<RollupPoint[]> => {
		const query = `granularity=${granularity}&from=${encodeURIComponent(new Date(from).toISOString())}&to=${encodeURIComponent(new Date(to).toISOString())}`;
		const res = await api.get<{ points: RollupPoint[] }>(`/api/stats_device/${deviceId}/timeseries/${task}?${query}`);
		return res.points;
	};

	// Per-SSID×band client counts come from the wifi_ssid rollup (5m/1h/1d),
	// so even the "raw" ranges (1h/6h) use the finest 5m tier.
	const wifiSSIDTask = async (granularity: string, from: number, to: number): Promise<WifiSSIDBucket[]> => {
		const query = `granularity=${granularity}&from=${encodeURIComponent(new Date(from).toISOString())}&to=${encodeURIComponent(new Date(to).toISOString())}`;
		const res = await api.get<{ points: WifiSSIDBucket[] }>(`/api/stats_device/${deviceId}/wifi_ssid?${query}`);
		return res.points;
	};

	// Uptime is a compressed sawtooth series (types.StatSawtooth), not a
	// regular stat - the endpoint always returns the whole turning-point
	// history, so the points still have to be narrowed to the selected window
	// like every other chart (otherwise the oldest turning point is plotted
	// off the left edge, into the axis legend).
	const sawtoothUptime = async (from: number, to: number): Promise<Point[]> => {
		const res = await api.get<SawtoothResponse>(`/api/stats_device/${deviceId}/sawtooth/uptime`);
		return res.points
			.map((p) => ({ t: new Date(p.recorded_at).getTime(), v: p.value }))
			.filter((p) => !Number.isNaN(p.t) && p.t >= from && p.t <= to);
	};

	async function load() {
		const mine = ++requestSeq;
		const r = range;
		const to = Date.now();
		const from = to - r.ms;
		loading = true;

		// One failing request must not blank the other charts.
		let failed = 0;
		const safe = <T,>(p: Promise<T>, fallback: T): Promise<T> =>
			p.catch(() => {
				failed++;
				return fallback;
			});

		try {
			let nextCpu: Series[];
			let nextMemory: Series[];
			let nextAgentMemory: Series[] = [];
			let nextDisk: Series[];
			let nextNetwork: Series[] = [];
			let nextUptime: Series[] = [];
			let nextWifiCount: Series[] = [];
			let nextWifiQuality: Series[] = [];
			let nextWifiSSIDs: Series[] = [];

			if (!r.granularity) {
				const [cpuS, ramS, rootS, tmpS, netS, agentS] = await Promise.all([
					safe(rawTask('cpu-load', from), []),
					safe(rawTask('ram-usage', from), []),
					safe(rawTask('diskspace-usage-main', from), []),
					safe(rawTask('diskspace-usage-tmp', from), []),
					safe(rawTask('network-load', from), []),
					safe(rawTask('agent-memory', from), [])
				]);
				nextCpu = cpuSeries((f) => sampleSeries(cpuS, f));
				nextMemory = [memorySeries(sampleSeries(ramS, 'used_percent'))];
				nextAgentMemory = agentMemorySeries(sampleSeries(agentS, 'rss_anon_kb'), sampleSeries(agentS, 'lua_kb'));
				nextDisk = diskSeries(sampleSeries(rootS, 'used_percent'), sampleSeries(tmpS, 'used_percent'));
				nextNetwork = networkSeries(sampleSeries(netS, 'rx_bytes_per_sec'), sampleSeries(netS, 'tx_bytes_per_sec'));
			} else {
				const g = r.granularity;
				const [cpuR, ramR, rootR, tmpR, netR, agentR] = await Promise.all([
					safe(rollupTask('cpu-load', g, from, to), []),
					safe(rollupTask('ram-usage', g, from, to), []),
					safe(rollupTask('diskspace-usage-main', g, from, to), []),
					safe(rollupTask('diskspace-usage-tmp', g, from, to), []),
					safe(rollupTask('network-load', g, from, to), []),
					safe(rollupTask('agent-memory', g, from, to), [])
				]);
				nextCpu = cpuSeries((f) => rollupSeries(cpuR, f));
				nextMemory = [memorySeries(rollupSeries(ramR, 'used_percent'))];
				nextAgentMemory = agentMemorySeries(rollupSeries(agentR, 'rss_anon_kb'), rollupSeries(agentR, 'lua_kb'));
				nextDisk = diskSeries(rollupSeries(rootR, 'used_percent'), rollupSeries(tmpR, 'used_percent'));
				nextNetwork = networkSeries(rollupSeries(netR, 'rx_bytes_per_sec'), rollupSeries(netR, 'tx_bytes_per_sec'));
			}

			// The uptime sawtooth covers the same window as the other charts.
			nextUptime = uptimeSeries(await safe(sawtoothUptime(from, to), [] as Point[]));

			// All Wi-Fi client stats (total + per-SSID + signal) come from the
			// same wifi_ssid rollup (5m/1h/1d), so the "raw" ranges still use
			// the finest tier.
			const wifiBuckets = await safe(wifiSSIDTask(r.granularity ?? '5m', from, to), [] as WifiSSIDBucket[]);
			nextWifiSSIDs = wifiSSIDSeries(wifiBuckets);
			nextWifiCount = wifiTotalCountSeries(wifiBuckets);
			{
				const sig = wifiTotalSignalPoints(wifiBuckets);
				nextWifiQuality = wifiQualitySeries(sig.avg, sig.max, sig.min);
			}

			if (mine !== requestSeq) return;
			domain = [from, to];
			cpu = nextCpu;
			memory = nextMemory;
			agentMemory = nextAgentMemory;
			disk = nextDisk;
			network = nextNetwork;
			uptime = nextUptime;
			wifiCount = nextWifiCount;
			wifiQuality = nextWifiQuality;
			wifiSSIDs = nextWifiSSIDs;
			error = failed > 0 ? 'Some statistics could not be loaded.' : '';
		} finally {
			if (mine === requestSeq) loading = false;
		}
	}

	// Colour follows the entity: each series keeps its slot whatever else is shown.
	const cpuSeries = (points: (field: string) => Point[]): Series[] => [
		{ id: 'load1', label: '1 min avg', slot: 1, points: points('load1') },
		{ id: 'load5', label: '5 min avg', slot: 2, points: points('load5') },
		{ id: 'load15', label: '15 min avg', slot: 3, points: points('load15') }
	];
	const memorySeries = (points: Point[]): Series => ({ id: 'mem', label: 'Memory used', slot: 1, points });
	const agentMemorySeries = (rss: Point[], lua: Point[]): Series[] => [
		{ id: 'rss', label: 'RSS (anon)', slot: 1, points: rss },
		{ id: 'lua', label: 'Lua heap', slot: 2, points: lua }
	];
	const diskSeries = (root: Point[], tmp: Point[]): Series[] => [
		{ id: 'root', label: '/ (Flash)', slot: 1, points: root },
		{ id: 'tmp', label: '/tmp (RAM disk)', slot: 2, points: tmp }
	];
	const uptimeSeries = (points: Point[]): Series[] => [{ id: 'uptime', label: 'Uptime', slot: 1, points }];
	const networkSeries = (rx: Point[], tx: Point[]): Series[] => [
		{ id: 'rx', label: 'Received', slot: 1, points: bytesToBits(rx) },
		{ id: 'tx', label: 'Sent', slot: 2, points: bytesToBits(tx) }
	];

	// Signal strength is negative dBm (-100 .. -30): shifted into a positive
	// plot range so the axis maths still works, and shifted back for display -
	// "higher" on the chart = better (less negative) signal.
	const DBM_OFFSET = 100;
	const dbmPlot = (points: Point[]): Point[] => points.map((p) => ({ t: p.t, v: p.v + DBM_OFFSET }));
	const formatDbm = (v: number) => `${Math.round(v - DBM_OFFSET)} dBm`;
	const wifiQualitySeries = (avg: Point[], max: Point[], min: Point[]): Series[] => [
		{ id: 'avg', label: 'Average signal', slot: 1, points: dbmPlot(avg) },
		{ id: 'max', label: 'Best signal', slot: 3, points: dbmPlot(max) },
		{ id: 'min', label: 'Worst signal', slot: 2, points: dbmPlot(min) }
	];

	// With the device's core count the load average becomes a percentage of its capacity; without it, the raw load average.
	const cpuShown = $derived(cpuCores ? cpu.map((s) => ({ ...s, points: loadToPercent(s.points, cpuCores) })) : cpu);
	const cpuTitle = $derived(
		cpuCores ? `CPU load (${cpuCores} ${cpuCores === 1 ? 'core' : 'cores'})` : 'CPU load (avg)'
	);

	// The axis tops out at 100 Mbit/s at least; its labels use the unit of that top (Mbit/s, or Gbit/s once exceeded).
	const networkTop = $derived(
		axisTop(Math.max(0, ...network.flatMap((s) => s.points.map((p) => p.v))), { minTop: MIN_NETWORK_SCALE_BPS })
	);
	const formatNetworkTick = (v: number) => formatBitRateTick(v, networkTop);

	// The agent-memory axis labels share one unit, picked from the axis top.
	const agentMemoryTop = $derived(axisTop(Math.max(0, ...agentMemory.flatMap((s) => s.points.map((p) => p.v)))));
	const formatAgentMemoryTick = (v: number) => formatKbTick(v, agentMemoryTop);

	function selectRange(id: RangeId) {
		rangeId = id;
		load();
	}

	onMount(() => {
		load();
		return startPolling(load, REFRESH_MS);
	});
</script>

<div class="flex flex-col gap-4">
	<!-- One filter row above everything it scopes. -->
	<div class="flex flex-wrap items-end gap-4">
		<div class="flex flex-col gap-1.5">
			<span class="text-xs text-muted-foreground" id="stats-range-label">Time range</span>
			<div class="flex gap-1" role="group" aria-labelledby="stats-range-label">
				{#each RANGES as r (r.id)}
					<Button
						variant={r.id === rangeId ? 'default' : 'outline'}
						size="sm"
						class="cursor-pointer"
						aria-pressed={r.id === rangeId}
						onclick={() => selectRange(r.id)}
					>
						{r.label}
					</Button>
				{/each}
			</div>
		</div>
	</div>

	{#if error}
		<p class="text-sm text-destructive">{error}</p>
	{/if}

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title={cpuTitle}
				series={cpuShown}
				{domain}
				yMax={cpuCores ? 100 : undefined}
				minTop={cpuCores ? undefined : MIN_CPU_LOAD_SCALE}
				formatValue={cpuCores ? formatPercent : formatLoad}
				formatTick={cpuCores ? formatPercentTick : undefined}
				{loading}
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart title="Memory" series={memory} {domain} yMax={100} formatValue={formatPercent} formatTick={formatPercentTick} {loading} />
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Agent memory"
				series={agentMemory}
				{domain}
				formatValue={formatKb}
				formatTick={formatAgentMemoryTick}
				{loading}
				emptyText="No agent memory samples in this range yet."
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart title="Disk usage" series={disk} {domain} yMax={100} formatValue={formatPercent} formatTick={formatPercentTick} {loading} />
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Network throughput"
				series={network}
				{domain}
				minTop={MIN_NETWORK_SCALE_BPS}
				formatValue={formatBitRate}
				formatTick={formatNetworkTick}
				{loading}
				emptyText="No data in this range yet."
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Wireless-Clients"
				series={wifiCount}
				{domain}
				formatValue={(v) => String(Math.round(v))}
				{loading}
				emptyText="No connected Wi-Fi clients were reported in this range."
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Wireless signal quality"
				series={wifiQuality}
				{domain}
				minTop={0}
				formatValue={formatDbm}
				formatTick={formatDbm}
				{loading}
				emptyText="No connected Wi-Fi clients were reported in this range."
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Wirelesss-Clients per SSID"
				series={wifiSSIDs}
				{domain}
				formatValue={(v) => String(Math.round(v))}
				{loading}
				emptyText="No per-SSID client data in this range yet."
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Uptime"
				series={uptime}
				{domain}
				formatValue={formatUptime}
				splitGaps={false}
				{loading}
				emptyText="No uptime samples in this range yet."
			/>
		</div>
	</div>
</div>
