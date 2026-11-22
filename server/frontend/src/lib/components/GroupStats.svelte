<script lang="ts">
	import { onMount } from 'svelte';
	import { Button } from '$shadcn/components/ui/button';
	import LineChart from '$lib/components/LineChart.svelte';
	import { api } from '$lib/api';
	import { startPolling } from '$lib/poll';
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

	// Stats arrive once a minute by default; the open bucket is the only thing that moves.
	const REFRESH_MS = 30_000;

	let rangeId = $state<RangeId>('24h');
	const range = $derived(GROUP_RANGES.find((r) => r.id === rangeId) ?? GROUP_RANGES[1]);

	let domain = $state<[number, number]>([Date.now() - 24 * 3600_000, Date.now()]);
	let loading = $state(false);
	let error = $state('');

	let cpuPoints = $state<RollupPoint[]>([]);
	let memoryPoints = $state<RollupPoint[]>([]);
	let agentMemoryPoints = $state<RollupPoint[]>([]);
	let rootPoints = $state<RollupPoint[]>([]);
	let tmpPoints = $state<RollupPoint[]>([]);
	let wifiBuckets = $state<WifiSSIDBucket[]>([]);
	let wifiSSIDs = $state<Series[]>([]);

	let requestSeq = 0; // only the newest request may update the charts

	const rollup = async (task: string, granularity: string, from: number, to: number): Promise<RollupPoint[]> => {
		const query = `granularity=${granularity}&from=${encodeURIComponent(new Date(from).toISOString())}&to=${encodeURIComponent(new Date(to).toISOString())}`;
		return (await api.get<{ points: RollupPoint[] }>(`/api/stats_group/${groupId}/timeseries/${task}?${query}`)).points;
	};

	const wifiSSID = async (granularity: string, from: number, to: number): Promise<WifiSSIDBucket[]> => {
		const query = `granularity=${granularity}&from=${encodeURIComponent(new Date(from).toISOString())}&to=${encodeURIComponent(new Date(to).toISOString())}`;
		return (await api.get<{ points: WifiSSIDBucket[] }>(`/api/stats_group/${groupId}/wifi_ssid?${query}`)).points;
	};

	async function load() {
		const mine = ++requestSeq;
		const r = range;
		const g = r.granularity ?? '5m';
		const to = Date.now();
		const from = to - r.ms;
		loading = true;

		// One failing request must not blank the other charts.
		let failed = 0;
		const safe = (task: string) =>
			rollup(task, g, from, to).catch((): RollupPoint[] => {
				failed++;
				return [];
			});

		try {
			const [cpu, memory, agentMemory, root, tmp, ssid] = await Promise.all([
				safe('cpu-load'),
				safe('ram-usage'),
				safe('agent-memory'),
				safe('diskspace-usage-main'),
				safe('diskspace-usage-tmp'),
				wifiSSID(g, from, to).catch((): WifiSSIDBucket[] => {
					failed++;
					return [];
				})
			]);
			if (mine !== requestSeq) return;
			domain = [from, to];
			cpuPoints = cpu;
			memoryPoints = memory;
			agentMemoryPoints = agentMemory;
			rootPoints = root;
			tmpPoints = tmp;
			wifiBuckets = ssid;
			wifiSSIDs = wifiSSIDSeries(ssid);
			error = failed > 0 ? 'Some statistics could not be loaded.' : '';
		} finally {
			if (mine === requestSeq) loading = false;
		}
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

	// The group's client count: average/maximum per device, plus the total
	// across all devices.
	const wifiClientsSeries: Series[] = $derived(wifiGroupClientsSeries(wifiBuckets));

	// The group's agent memory: the average RSS and Lua heap across devices.
	const agentMemorySeries: Series[] = $derived([
		{ id: 'rss', label: 'RSS (anon)', slot: 1, points: rollupSeries(agentMemoryPoints, 'rss_anon_kb', 'avg') },
		{ id: 'lua', label: 'Lua heap', slot: 2, points: rollupSeries(agentMemoryPoints, 'lua_kb', 'avg') }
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

	{#if error}
		<p class="text-sm text-destructive">{error}</p>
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
				{loading}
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
				{loading}
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Agent memory (average)"
				series={agentMemorySeries}
				{domain}
				formatValue={formatKb}
				formatTick={formatAgentMemoryTick}
				{loading}
				emptyText="No agent memory samples in this range yet."
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Flash used (/)"
				series={aggregateSeries(rootPoints, 'used_percent')}
				{domain}
				yMax={100}
				formatValue={formatPercent}
				formatTick={formatPercentTick}
				{loading}
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="RAM disk used (/tmp)"
				series={aggregateSeries(tmpPoints, 'used_percent')}
				{domain}
				yMax={100}
				formatValue={formatPercent}
				formatTick={formatPercentTick}
				{loading}
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Wireless-Clients"
				series={wifiClientsSeries}
				{domain}
				formatValue={(v) => String(Math.round(v))}
				{loading}
				emptyText="No connected Wi-Fi clients were reported in this range."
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
				{loading}
				emptyText="No connected Wi-Fi clients were reported in this range."
			/>
		</div>
		<div class="rounded-lg border border-border p-4">
			<LineChart
				title="Wireless-Clients per SSID"
				series={wifiSSIDs}
				{domain}
				formatValue={(v) => String(Math.round(v))}
				{loading}
				emptyText="No per-SSID client data in this range yet."
			/>
		</div>
	</div>

	<p class="text-xs text-muted-foreground">
		Average, maximum and sum over all devices of this group and its sub-groups. Network throughput is not available per group yet.
	</p>
</div>
