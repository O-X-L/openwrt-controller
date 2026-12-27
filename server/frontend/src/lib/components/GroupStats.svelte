<script lang="ts">
	import { onMount } from 'svelte';
	import { Button } from '$shadcn/components/ui/button';
	import LineChart from '$lib/components/LineChart.svelte';
	import { startPolling } from '$lib/poll';
	import { dashboard, loadDashboard } from '$lib/dashboard.svelte';
	import {
		GROUP_RANGES,
		MIN_CPU_LOAD_SCALE,
		aggregateSeries,
		axisTop,
		formatKb,
		formatKbTick,
		formatLoad,
		formatPercent,
		formatPercentTick,
		hasField,
		rollupSeries,
		wifiGroupClientsSeries,
		wifiSSIDSeries,
		wifiTotalSignalPoints,
		type Point,
		type RangeId,
		type RollupPoint,
		type Series,
		type WifiSSIDBucket
	} from '$lib/stats';

	let { groupId }: { groupId: number } = $props();

	// Stats arrive once a minute; the open bucket is the only thing that moves.
	const REFRESH_MS = 60_000;

	let rangeId = $state<RangeId>('1h');
	const range = $derived(GROUP_RANGES.find((r) => r.id === rangeId) ?? GROUP_RANGES[0]);

	let domain = $state<[number, number]>([Date.now() - 3600_000, Date.now()]);

	// Use the shared dashboard data only if it belongs to this group - the store
	// lingers across group switches.
	const data = $derived(dashboard.data?.group_id === groupId ? dashboard.data : null);
	const series = $derived(data?.series ?? {});
	const cpuPoints = $derived<RollupPoint[]>(series['cpu-load']?.points ?? []);
	const memoryPoints = $derived<RollupPoint[]>(series['ram-usage']?.points ?? []);
	const agentMemoryPoints = $derived<RollupPoint[]>(series['agent-memory']?.points ?? []);
	const rootPoints = $derived<RollupPoint[]>(series['diskspace-usage-main']?.points ?? []);
	const tmpPoints = $derived<RollupPoint[]>(series['diskspace-usage-tmp']?.points ?? []);
	const wifiBuckets = $derived<WifiSSIDBucket[]>(data?.wifi_ssid?.points ?? []);
	const wifiSSIDs = $derived<Series[]>(wifiSSIDSeries(wifiBuckets));

	async function load() {
		const r = range;
		const g = r.granularity ?? '5m';
		const to = Date.now();
		const from = to - r.ms;
		domain = [from, to];
		await loadDashboard(groupId, g, from, to);
	}

	// The CPU percentage needs the core count of the devices; until some report it, the raw load average is shown.
	const cpuIsPercent = $derived(hasField(cpuPoints, 'load5_percent'));
	const cpuSeries = $derived(aggregateSeries(cpuPoints, cpuIsPercent ? 'load5_percent' : 'load5'));

	// Signal strength is negative dBm, shifted positive for plotting and back for display.
	const DBM_OFFSET = 100;
	const dbmPlot = (points: Point[]) => points.map((p) => ({ t: p.t, v: p.v + DBM_OFFSET }));
	const formatDbm = (v: number) => `${Math.round(v - DBM_OFFSET)} dBm`;
	const wifiQualitySeries: Series[] = $derived(
		(() => {
			const sig = wifiTotalSignalPoints(wifiBuckets);
			return [
				{ id: 'avg', label: 'Average signal', slot: 1, points: dbmPlot(sig.avg) },
				{ id: 'max', label: 'Best signal', slot: 3, points: dbmPlot(sig.max) },
				{ id: 'min', label: 'Worst signal', slot: 2, points: dbmPlot(sig.min) }
			];
		})()
	);

	// Client count: average/maximum per device, plus the total across devices.
	const wifiClientsSeries: Series[] = $derived(wifiGroupClientsSeries(wifiBuckets));

	// The group's disk usage: the two mounts, each as average and maximum
	// used percentage across devices (labelled like the device-details chart).
	const diskSeries: Series[] = $derived([
		{ id: 'root-avg', label: '/ (Flash) avg', slot: 1, points: rollupSeries(rootPoints, 'used_percent', 'avg') },
		{ id: 'root-max', label: '/ (Flash) max', slot: 2, points: rollupSeries(rootPoints, 'used_percent', 'max') },
		{ id: 'tmp-avg', label: '/tmp (RAM disk) avg', slot: 3, points: rollupSeries(tmpPoints, 'used_percent', 'avg') },
		{ id: 'tmp-max', label: '/tmp (RAM disk) max', slot: 4, points: rollupSeries(tmpPoints, 'used_percent', 'max') }
	]);

	// The group's agent memory: RSS and Lua heap, each as average and maximum across devices.
	const agentMemorySeries: Series[] = $derived([
		{ id: 'rss-avg', label: 'RSS (anon) avg', slot: 1, points: rollupSeries(agentMemoryPoints, 'rss_anon_kb', 'avg') },
		{ id: 'rss-max', label: 'RSS (anon) max', slot: 2, points: rollupSeries(agentMemoryPoints, 'rss_anon_kb', 'max') },
		{ id: 'lua-avg', label: 'Lua heap avg', slot: 3, points: rollupSeries(agentMemoryPoints, 'lua_kb', 'avg') },
		{ id: 'lua-max', label: 'Lua heap max', slot: 4, points: rollupSeries(agentMemoryPoints, 'lua_kb', 'max') }
	]);
	const agentMemoryTop = $derived(axisTop(Math.max(0, ...agentMemorySeries.flatMap((s) => s.points.map((p) => p.v)))));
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
	<div class="flex flex-col gap-1.5">
		<span class="text-xs text-muted-foreground" id="group-stats-range-label">Time range</span>
		<div class="flex gap-1" role="group" aria-labelledby="group-stats-range-label">
			{#each GROUP_RANGES as r (r.id)}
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

	{#if dashboard.error}
		<p class="text-sm text-destructive">{dashboard.error}</p>
	{/if}

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title={cpuIsPercent ? 'CPU load, 5 min (% of capacity)' : 'CPU load, 5 min (load average)'}
				series={cpuSeries}
				{domain}
				minTop={cpuIsPercent ? undefined : MIN_CPU_LOAD_SCALE}
				yMax={cpuIsPercent ? 100 : undefined}
				formatValue={cpuIsPercent ? formatPercent : formatLoad}
				formatTick={cpuIsPercent ? formatPercentTick : undefined}
				loading={dashboard.loading}
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Memory used"
				series={aggregateSeries(memoryPoints, 'used_percent')}
				{domain}
				yMax={100}
				formatValue={formatPercent}
				formatTick={formatPercentTick}
				loading={dashboard.loading}
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Wireless-Clients"
				series={wifiClientsSeries}
				{domain}
				formatValue={(v) => String(Math.round(v))}
				loading={dashboard.loading}
				emptyText="No connected Wi-Fi clients were reported in this range."
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Wireless-Clients per SSID"
				series={wifiSSIDs}
				{domain}
				formatValue={(v) => String(Math.round(v))}
				loading={dashboard.loading}
				emptyText="No per-SSID client data in this range yet."
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Wireless signal quality"
				series={wifiQualitySeries}
				{domain}
				minTop={0}
				formatValue={formatDbm}
				formatTick={formatDbm}
				loading={dashboard.loading}
				emptyText="No connected Wi-Fi clients were reported in this range."
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Disk usage"
				series={diskSeries}
				{domain}
				yMax={100}
				formatValue={formatPercent}
				formatTick={formatPercentTick}
				loading={dashboard.loading}
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Agent memory"
				series={agentMemorySeries}
				{domain}
				formatValue={formatKb}
				formatTick={formatAgentMemoryTick}
				loading={dashboard.loading}
				emptyText="No agent memory samples in this range yet."
			/>
		</div>
	</div>

	<p class="text-xs text-muted-foreground">
		Average, maximum and sum over all devices of this group and its sub-groups. Network throughput is not available per group yet.
	</p>
</div>
