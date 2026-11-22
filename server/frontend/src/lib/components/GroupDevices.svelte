<script lang="ts">
	import { onMount } from 'svelte';
	import { TriangleAlert } from '@lucide/svelte';
	import * as Table from '$shadcn/components/ui/table';
	import { Input } from '$shadcn/components/ui/input';
	import MeterBar from '$lib/components/MeterBar.svelte';
	import OnlineBadge from '$lib/components/OnlineBadge.svelte';
	import { api } from '$lib/api';
	import { describeFailure } from '$lib/http';
	import { clock } from '$lib/clock.svelte';
	import { matchesSearch } from '$lib/filter';
	import { formatTimestamp } from '$lib/format';
	import { deviceMetric, severity, sortRows, type GroupDeviceRow, type MetricKey, type SortDir, type SortKey } from '$lib/groupDevices';
	import { startPolling } from '$lib/poll';
	import { formatPercent } from '$lib/stats';
	import type { Group } from '$lib/types';

	let { groupId }: { groupId: number } = $props();

	const REFRESH_MS = 30_000;

	let rows = $state<GroupDeviceRow[]>([]);
	let groups = $state<Group[]>([]);
	let loaded = $state(false);
	let error = $state('');

	let search = $state('');
	let sortKey = $state<SortKey>('name');
	let sortDir = $state<SortDir>('asc');

	async function load() {
		try {
			const res = await api.get<{ devices: GroupDeviceRow[] }>(`/api/stats_group/${groupId}/devices`);
			rows = res.devices;
			error = '';
			if (groups.length === 0) groups = await api.get<Group[]>('/api/groups').catch(() => []);
		} catch (err) {
			error = `Failed to load the devices: ${describeFailure(err)}`;
		} finally {
			loaded = true;
		}
	}

	const groupName = (id: number) => groups.find((g) => g.id === id)?.pretty_name ?? `#${id}`;
	// the sub-groups' devices are included, so say where each one lives - but only when there is more than one group
	const showGroup = $derived(new Set(rows.map((r) => r.group_id)).size > 1);

	const visible = $derived(
		sortRows(
			rows.filter((r) => matchesSearch(search, [r.name, r.model, groupName(r.group_id)])),
			sortKey,
			sortDir,
			clock.now
		)
	);

	function sortBy(key: SortKey) {
		if (sortKey === key) sortDir = sortDir === 'asc' ? 'desc' : 'asc';
		else {
			sortKey = key;
			// the busiest first is what one looks for in a metric, A-Z for a name
			sortDir = key === 'name' || key === 'status' ? 'asc' : 'desc';
		}
	}
	const ariaSort = (key: SortKey) => (sortKey === key ? (sortDir === 'asc' ? 'ascending' : 'descending') : 'none');

	const METRICS: { key: MetricKey; label: string }[] = [
		{ key: 'cpu', label: 'CPU' },
		{ key: 'memory', label: 'Memory' },
		{ key: 'flash', label: 'Flash' },
		{ key: 'tmp', label: '/tmp' }
	];

	onMount(() => {
		load();
		return startPolling(load, REFRESH_MS);
	});
</script>

{#snippet sortHead(key: SortKey, label: string)}
	<Table.Head aria-sort={ariaSort(key)}>
		<button type="button" class="inline-flex cursor-pointer items-center gap-1 font-medium hover:text-foreground" onclick={() => sortBy(key)}>
			{label}
			<span aria-hidden="true" class="text-xs text-muted-foreground">{sortKey === key ? (sortDir === 'asc' ? '▲' : '▼') : ''}</span>
		</button>
	</Table.Head>
{/snippet}

<div class="flex flex-col gap-3">
	<Input class="w-64" type="search" bind:value={search} placeholder="Search name, model, group…" aria-label="Search devices" />

	{#if error}
		<p class="text-sm text-destructive">{error}</p>
	{:else if loaded && rows.length === 0}
		<p class="text-sm text-muted-foreground">No devices in this group yet.</p>
	{:else if loaded && visible.length === 0}
		<p class="text-sm text-muted-foreground">No devices match the search.</p>
	{:else if loaded}
		<Table.Root>
			<Table.Header>
				<Table.Row>
					{@render sortHead('name', 'Device')}
					{#if showGroup}<Table.Head>Group</Table.Head>{/if}
					{@render sortHead('status', 'Status')}
					{#each METRICS as m (m.key)}
						{@render sortHead(m.key, m.label)}
					{/each}
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each visible as row (row.id)}
					<Table.Row>
						<Table.Cell>
							<a href="/devices/{row.id}" class="font-medium text-foreground hover:underline">{row.name}</a>
							{#if row.model}<div class="text-xs text-muted-foreground">{row.model}</div>{/if}
						</Table.Cell>
						{#if showGroup}<Table.Cell class="text-muted-foreground">{groupName(row.group_id)}</Table.Cell>{/if}
						<Table.Cell><OnlineBadge device={row} /></Table.Cell>
						{#each METRICS as m (m.key)}
							{@const metric = deviceMetric(row, m.key, clock.now)}
							<Table.Cell>
								{#if !metric}
									<span class="text-muted-foreground" title="Not reported yet">–</span>
								{:else if metric.kind === 'load'}
									<span
										class="text-sm text-muted-foreground {metric.stale ? 'opacity-50' : ''}"
										title="Load average - the device has not reported its core count yet"
									>
										{metric.value.toFixed(2)} load
									</span>
								{:else}
									{@const level = severity(metric.value)}
									<div
										class="flex items-center gap-2 {metric.stale ? 'opacity-50' : ''}"
										title={metric.stale ? `Last reported ${formatTimestamp(new Date(metric.recordedAt).toISOString(), clock.now)}` : undefined}
									>
										<MeterBar percent={metric.value} label="{m.label} of {row.name}" />
										<span class="w-12 text-sm tabular-nums text-foreground">{formatPercent(metric.value)}</span>
										{#if level !== 'ok'}
											<TriangleAlert
												class="size-3.5 {level === 'critical' ? 'text-red-600 dark:text-red-400' : 'text-amber-600 dark:text-amber-400'}"
												aria-label={level === 'critical' ? 'Critical' : 'High'}
											/>
										{/if}
									</div>
								{/if}
							</Table.Cell>
						{/each}
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		<p class="text-xs text-muted-foreground">
			Latest reported values. CPU is the 5-minute load as a percentage of the device's cores. Dimmed values are older than 5 minutes.
		</p>
	{/if}
</div>
