<script lang="ts">
	import { onMount } from 'svelte';
	import * as Card from '$shadcn/components/ui/card';
	import * as Table from '$shadcn/components/ui/table';
	import { Input } from '$shadcn/components/ui/input';
	import { Label } from '$shadcn/components/ui/label';
	import { Button } from '$shadcn/components/ui/button';
	import { Badge } from '$shadcn/components/ui/badge';
	import ApplyConfigButton from '$lib/components/ApplyConfigButton.svelte';
	import FirmwareUpgradeButton from '$lib/components/FirmwareUpgradeButton.svelte';
	import PackageUpgradeButton from '$lib/components/PackageUpgradeButton.svelte';
	import CopyText from '$lib/components/CopyText.svelte';
	import Timestamp from '$lib/components/Timestamp.svelte';
	import OnlineBadge from '$lib/components/OnlineBadge.svelte';
	import { clock } from '$lib/clock.svelte';
	import { connectionState } from '$lib/device';
	import { describeSsid } from '$lib/ssid';
	import { formatUptime } from '$lib/format';
	import { downloadText } from '$lib/csv';
	import { deviceCsv } from '$lib/deviceCsv';
	import type { GroupDeviceRow } from '$lib/groupDevices';
	import { actionLockReason, applyBlockedReason, agentUpgradeBlockedReason, describeIps, deviceAddresses, isOnline, primaryIp, sortDevicesByName, upgradeBlockedReason } from '$lib/device';
	import ConfigStatusBadge from '$lib/components/ConfigStatusBadge.svelte';
	import FirmwareStatusIcon from '$lib/components/FirmwareStatusIcon.svelte';
	import AgentStatusIcon from '$lib/components/AgentStatusIcon.svelte';
	import MultiSelect from '$lib/components/MultiSelect.svelte';
	import SingleSelect from '$lib/components/SingleSelect.svelte';
	import { startPolling } from '$lib/poll';
	import { matchesSearch, matchesSelection } from '$lib/filter';
	import { api, ApiError } from '$lib/api';
	import type { Device, DeviceOnboarding, Group } from '$lib/types';
	import { authState } from '$lib/auth.svelte';

	let devices = $state<Device[]>([]);
	let groups = $state<Group[]>([]);
	let loadError = $state('');
	let latestStable = $state('');
	let expectedAgentVersion = $state('');
	let latestAgentVersion = $state('');

	let newName = $state('');
	let newGroupId = $state('');
	let creating = $state(false);
	let createError = $state('');
	let justOnboarded = $state<DeviceOnboarding | null>(null);

	async function load() {
		loadError = '';
		try {
			[devices, groups] = await Promise.all([api.get<Device[]>('/api/devices'), api.get<Group[]>('/api/groups')]);
		} catch {
			loadError = 'Failed to load devices - is the controller reachable?';
		}
	}

	// Latest stable OpenWrt release, for the firmware-status tooltip (fetched once).
	async function loadFirmware() {
		try {
			latestStable = (await api.get<{ latest_stable: string }>('/api/firmware')).latest_stable;
		} catch {
			latestStable = '';
		}
	}

	// Agent version this controller expects, for the agent-status tooltip
	// (fetched once). latest_version = newest patch confirmed in the apk repo.
	async function loadAgent() {
		try {
			const info = await api.get<{ expected_version: string; latest_version: string }>('/api/agent');
			expectedAgentVersion = info.expected_version;
			latestAgentVersion = info.latest_version;
		} catch {
			expectedAgentVersion = '';
			latestAgentVersion = '';
		}
	}

	// Polled every second (no push yet, Roadmap.md C10): devices only - groups are reloaded by load().
	async function refresh() {
		try {
			devices = await api.get<Device[]>('/api/devices');
			loadError = '';
		} catch {
			loadError = 'Failed to load devices - is the controller reachable?';
		}
	}

	const STATE_LABELS = { online: 'online', contact_lost: 'contact lost', offline: 'offline' };
	const UNMANAGED = '__unmanaged__';
	let search = $state('');
	let groupFilter = $state<string[]>([]);
	let modelFilter = $state<string[]>([]);

	// Display order: the "Default" group first, then alphabetical.
	const sortedGroups = $derived(
		[...groups].sort((a, b) => {
			if (a.is_default !== b.is_default) return a.is_default ? -1 : 1;
			return a.pretty_name.localeCompare(b.pretty_name);
		})
	);
	const groupOptions = $derived(sortedGroups.map((g) => ({ value: String(g.id), label: g.pretty_name })));
	const modelOptions = $derived.by(() => {
		const models = [...new Set(devices.map((d) => d.model).filter((m): m is string => !!m))].sort();
		return [...models.map((m) => ({ value: m, label: m })), { value: UNMANAGED, label: 'unmanaged' }];
	});
	const filteredDevices = $derived(
		sortDevicesByName(
			devices.filter(
				(d) =>
					matchesSearch(search, [d.name, d.connect_id, d.mac_address, ...deviceAddresses(d).map((a) => a.address), ...(d.ssids ?? []).map((s) => s.ssid), d.comment, d.model ?? 'unmanaged', groupName(d.group_id), STATE_LABELS[connectionState(d, clock.now)]]) &&
					matchesSelection(groupFilter, String(d.group_id)) &&
					matchesSelection(modelFilter, d.model ?? UNMANAGED)
			)
		)
	);
	const filtersActive = $derived(search !== '' || groupFilter.length > 0 || modelFilter.length > 0);

	function clearFilters() {
		search = '';
		groupFilter = [];
		modelFilter = [];
	}

	function groupName(id: number): string {
		return groups.find((g) => g.id === id)?.pretty_name ?? `#${id}`;
	}

	async function createDevice(e: SubmitEvent) {
		e.preventDefault();
		createError = '';
		creating = true;
		justOnboarded = null;
		try {
			const body: { name: string; group_id?: number } = { name: newName };
			if (newGroupId) body.group_id = Number(newGroupId);
			const created = await api.post<DeviceOnboarding>('/api/devices', body);
			justOnboarded = created;
			copyStatus = 'idle';
			newName = '';
			newGroupId = '';
			await load();
		} catch (err) {
			createError = err instanceof ApiError ? err.body || 'Failed to create device' : 'Failed to create device';
		} finally {
			creating = false;
		}
	}

	async function deleteDevice(id: number) {
		if (!confirm('Delete this device? Its client certificate will be revoked.')) return;
		try {
			await api.delete(`/api/devices/${id}`);
			await load();
		} catch {
			loadError = 'Failed to delete device';
		}
	}

	let copyStatus = $state<'idle' | 'copied' | 'error'>('idle');
	let copyTimer: ReturnType<typeof setTimeout> | undefined;

	async function copyToClipboard(text: string) {
		clearTimeout(copyTimer);
		try {
			await navigator.clipboard.writeText(text);
			copyStatus = 'copied';
		} catch {
			copyStatus = 'error';
		}
		copyTimer = setTimeout(() => (copyStatus = 'idle'), 2000);
	}

	async function copyCommand() {
		if (!justOnboarded) return;
		await copyToClipboard(justOnboarded.onboarding_command);
	}

	async function copyBlob() {
		if (!justOnboarded) return;
		await copyToClipboard(justOnboarded.onboarding_blob);
	}

	const copyLabel = $derived(copyStatus === 'copied' ? 'Copied!' : copyStatus === 'error' ? 'Copy failed' : 'Copy');

	let exporting = $state(false);

	// Flat export of the currently shown (filtered) list: device fields plus their
	// latest monitoring values, read per group (a group's answer includes sub-groups).
	async function downloadCsv() {
		exporting = true;
		try {
			const stats = new Map<number, GroupDeviceRow['stats']>();
			const groupIds = [...new Set(filteredDevices.map((d) => d.group_id))];
			await Promise.all(
				groupIds.map(async (gid) => {
					try {
						const res = await api.get<{ devices: GroupDeviceRow[] }>(`/api/stats_group/${gid}/devices`);
						for (const row of res.devices) stats.set(row.id, row.stats ?? {});
					} catch {
						// the device columns are still worth exporting without the monitoring values
					}
				})
			);
			downloadText(
				`devices-${new Date().toISOString().slice(0, 10)}.csv`,
				deviceCsv(filteredDevices, groupName, stats, Date.now())
			);
		} finally {
			exporting = false;
		}
	}

	onMount(() => {
		load();
		loadFirmware();
		loadAgent();
		return startPolling(refresh, 1000);
	});
</script>

<svelte:head>
	<title>Devices - OpenWRT Controller</title>
</svelte:head>

<div class="flex flex-col gap-6">
	{#if authState.canWrite}
		<Card.Root class="overflow-visible">
			<Card.Header>
				<Card.Title>Add device</Card.Title>
			</Card.Header>
		<Card.Content>
			<form onsubmit={createDevice} class="flex flex-wrap items-end gap-3">
				<div class="flex min-w-48 flex-col gap-1.5">
					<Label for="name">Name</Label>
					<Input id="name" bind:value={newName} placeholder="ap-office-1" required />
				</div>
				<div class="flex min-w-48 flex-col gap-1.5">
					<Label>Group (optional)</Label>
					<SingleSelect label="Group" options={groupOptions} bind:value={newGroupId} placeholder="Default group" />
				</div>
				<Button type="submit" disabled={creating}>{creating ? 'Creating…' : 'Create'}</Button>
			</form>
			{#if createError}
				<p class="mt-2 text-sm text-destructive">{createError}</p>
			{/if}

			{#if justOnboarded}
				<div class="mt-4 rounded-md border border-border bg-muted p-3">
					<p class="mb-2 font-medium text-foreground">
						Onboarding information for device "{justOnboarded.name}":
					</p>
					<p class="mb-2 text-sm font-medium text-foreground">
						Run this on the device:
					</p>
					<div class="flex items-start gap-2">
						<pre class="max-h-60 flex-1 overflow-auto rounded bg-neutral-900 p-2 text-xs text-neutral-100">{justOnboarded.onboarding_command}</pre>
						<Button variant="outline" onclick={copyCommand}>{copyLabel}</Button>
					</div>
					<details class="mt-2 text-sm">
						<summary class="cursor-pointer text-foreground">
							Manual / offline onboarding payload
						</summary>
						<div class="mt-2 flex items-start gap-2">
							<pre class="max-h-40 flex-1 overflow-auto rounded bg-neutral-900 p-2 text-xs break-all text-neutral-100">{justOnboarded.onboarding_blob}</pre>
							<Button variant="outline" onclick={copyBlob}>{copyLabel}</Button>
						</div>
					</details>
					<p class="mb-2 text-xs font-medium text-foreground">
						(only shown once - copy it now)
					</p>
				</div>
			{/if}
			</Card.Content>
		</Card.Root>
	{/if}

	<Card.Root>
		<Card.Header>
			<Card.Title>Devices</Card.Title>
		</Card.Header>
		<Card.Content>
			<div class="mb-3 flex flex-wrap items-center gap-2">
				<Input class="w-64" type="search" bind:value={search} placeholder="Search name, ID, MAC, IP, SSID, model, group, comment…" aria-label="Search devices" />
				<MultiSelect label="Group" options={groupOptions} bind:selected={groupFilter} />
				<MultiSelect label="Model" options={modelOptions} bind:selected={modelFilter} />
				{#if filtersActive}
					<Button variant="ghost" size="sm" onclick={clearFilters}>Reset</Button>
					<span class="text-xs text-muted-foreground">{filteredDevices.length} of {devices.length}</span>
				{/if}
				<Button variant="outline" size="sm" class="ml-auto" onclick={downloadCsv} disabled={filteredDevices.length === 0 || exporting} title="Download the {filteredDevices.length} listed device(s) as CSV">Download CSV</Button>
			</div>
			{#if loadError}
				<p class="text-sm text-destructive">{loadError}</p>
			{:else if devices.length === 0}
				<p class="text-sm text-muted-foreground">No devices yet.</p>
			{:else if filteredDevices.length === 0}
				<p class="text-sm text-muted-foreground">No devices match the filters.</p>
			{:else}
				<Table.Root>
					<Table.Header>
						<Table.Row>
							<Table.Head>Name</Table.Head>
							<Table.Head>Group</Table.Head>
							<Table.Head>Model</Table.Head>
							<Table.Head>Status</Table.Head>
							<Table.Head>Config</Table.Head>
							<Table.Head>Addresses</Table.Head>
							<Table.Head>Wi-Fi</Table.Head>
							<Table.Head>Clients</Table.Head>
							<Table.Head>Version</Table.Head>
							<Table.Head>Uptime</Table.Head>
							<Table.Head></Table.Head>
						</Table.Row>
					</Table.Header>
					<Table.Body>
						{#each filteredDevices as d (d.id)}
							<Table.Row>
								<Table.Cell>
									<Button href="/devices/{d.id}" variant="outline" size="sm" class="font-medium" title="Click for details">{d.name}</Button>
								</Table.Cell>
								<Table.Cell class="text-muted-foreground">{groupName(d.group_id)}</Table.Cell>
								<Table.Cell>
									{#if d.model}
										<Badge variant="secondary">{d.model}</Badge>
									{:else}
										<Badge variant="outline" class="text-amber-700 dark:text-amber-400">unmanaged</Badge>
									{/if}
								</Table.Cell>
								<Table.Cell><OnlineBadge device={d} /></Table.Cell>
								<Table.Cell><ConfigStatusBadge status={d.config_status} /></Table.Cell>
								<Table.Cell class="font-mono text-xs text-muted-foreground">
									<div class="flex flex-col items-start gap-1">
										{#if d.mac_address}<CopyText value={d.mac_address} />{:else}<span>-</span>{/if}
										<div title={describeIps(d).join('\n')}>
											{#if primaryIp(d)}<CopyText value={primaryIp(d)} />{:else}-{/if}
										</div>
									</div>
								</Table.Cell>
								<Table.Cell class="text-xs whitespace-normal text-muted-foreground">
									{#each d.ssids ?? [] as s (s.ssid)}
										<div title={describeSsid(s)}>{s.ssid}</div>
									{:else}
										-
									{/each}
								</Table.Cell>
								<Table.Cell class="text-muted-foreground">
									{#if d.wifi_client_count !== undefined && d.wifi_client_count !== null}{d.wifi_client_count}{:else}-{/if}
								</Table.Cell>
								<Table.Cell class="font-mono text-xs text-muted-foreground">
									<div class="flex items-center gap-1.5">
										<span>FW: {d.firmware_version || '?'}</span>
										<FirmwareStatusIcon status={d.firmware_status} {latestStable} />
									</div>
									<div class="flex items-center gap-1.5">
										<span>PKG: {d.agent_version || '?'}</span>
										<AgentStatusIcon status={d.agent_status} expectedVersion={expectedAgentVersion} latestVersion={latestAgentVersion} />
									</div>
								</Table.Cell>
								<Table.Cell class="text-muted-foreground">{isOnline(d, clock.now) ? formatUptime(d.last_heartbeat_uptime) : '-'}</Table.Cell>
								<Table.Cell class="text-right">
									{#if authState.canWrite}
										<div class="flex flex-wrap items-start justify-end gap-2">
											<ApplyConfigButton
												deviceId={d.id}
												disabled={!!applyBlockedReason(d, clock.now)}
												disabledReason={applyBlockedReason(d, clock.now)}
												highlight={d.config_status === 'outdated'}
												size="xs"
											/>
											<FirmwareUpgradeButton
												device={d}
												disabled={!!upgradeBlockedReason(d, clock.now)}
												disabledReason={upgradeBlockedReason(d, clock.now)}
												size="xs"
											/>
											<PackageUpgradeButton
												device={d}
												package="controller-agent"
												label="Agent Upgrade"
												confirmText={`Upgrade ${d.name}'s agent to the latest version?\n\nThe device will be briefly unreachable while its agent restarts.`}
												disabled={!!agentUpgradeBlockedReason(d, clock.now)}
												disabledReason={agentUpgradeBlockedReason(d, clock.now)}
												size="xs"
											/>
											<Button
												variant="destructive"
												size="xs"
												onclick={() => deleteDevice(d.id)}
												disabled={!!actionLockReason(d)}
												title={actionLockReason(d) || undefined}
											>
												Delete
											</Button>
										</div>
									{/if}
								</Table.Cell>
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
			{/if}
		</Card.Content>
	</Card.Root>
</div>
