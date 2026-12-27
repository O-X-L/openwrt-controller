<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { page } from '$app/state';
	import * as Card from '$shadcn/components/ui/card';
	import * as Table from '$shadcn/components/ui/table';
	import { Input } from '$shadcn/components/ui/input';
	import { Label } from '$shadcn/components/ui/label';
	import { Button } from '$shadcn/components/ui/button';
	import { Badge, type BadgeVariant } from '$shadcn/components/ui/badge';
	import ApplyConfigButton from '$lib/components/ApplyConfigButton.svelte';
	import Timestamp from '$lib/components/Timestamp.svelte';
	import { applyBlockedReason, agentUpgradeBlockedReason, bootstrapUpgradeBlockedReason, deviceAddresses, isOnline, packageUpgradeBlockedReason, rebootBlockedReason, upgradeBlockedReason } from '$lib/device';
	import { formatUptime } from '$lib/format';
	import { firmwareStatusText } from '$lib/firmware';
	import { agentStatusText } from '$lib/agent';
	import { bandsLabel, vlanLabel } from '$lib/ssid';
	import CopyText from '$lib/components/CopyText.svelte';
	import DeviceComment from '$lib/components/DeviceComment.svelte';
	import DeviceGroup from '$lib/components/DeviceGroup.svelte';
	import DeviceName from '$lib/components/DeviceName.svelte';
	import RebootButton from '$lib/components/RebootButton.svelte';
	import FirmwareUpgradeButton from '$lib/components/FirmwareUpgradeButton.svelte';
	import PackageUpgradeButton from '$lib/components/PackageUpgradeButton.svelte';
	import ConfigStatusBadge from '$lib/components/ConfigStatusBadge.svelte';
	import FirmwareStatusIcon from '$lib/components/FirmwareStatusIcon.svelte';
	import AgentStatusIcon from '$lib/components/AgentStatusIcon.svelte';
	import BootstrapStatusIcon from '$lib/components/BootstrapStatusIcon.svelte';
	import OnlineBadge from '$lib/components/OnlineBadge.svelte';
	import { clock } from '$lib/clock.svelte';
	import DeviceStats from '$lib/components/DeviceStats.svelte';
	import BackLink from '$lib/components/BackLink.svelte';
	import MultiSelect from '$lib/components/MultiSelect.svelte';
	import { startPolling } from '$lib/poll';
	import { describeFailure, describeConfigDetails, describeUpgradeDetails, isFailedStatus } from '$lib/taskFailure';
	import { SvelteSet } from 'svelte/reactivity';
	import { describeFailure as describeRequestFailure } from '$lib/http';
	import {
		DEFAULT_TASK_CATEGORY,
		TASK_CATEGORIES,
		TASK_PAGE_SIZE,
		currentBefore,
		newerPage,
		olderPage,
		pageNumber,
		taskListQuery,
		type TaskCategory
	} from '$lib/taskList';
	import { api, ApiError } from '$lib/api';
	import type { Device, DevicePackage, EffectiveNetworkSettings, NetworkMAC, StaticIP, TaskListItem, TaskPage } from '$lib/types';
	import { ALL_TASK_STATUSES, UNTAGGED_VLAN_UID } from '$lib/types';
	import { authState } from '$lib/auth.svelte';

	const deviceId = Number(page.params.id);

	let device = $state<Device | null>(null);
	let latestStable = $state('');
	let expectedAgentVersion = $state('');
	let latestAgentVersion = $state('');
	let latestBootstrapVersion = $state('');
	let packages = $state<DevicePackage[]>([]);
	let packagesError = $state('');
	let taskPage = $state<TaskPage | null>(null);
	let loadError = $state('');
	let deviceError = $state('');
	let tasksError = $state('');
	let statsOpen = $state(false);
	let networkOpen = $state(false);
	let packagesOpen = $state(false);

	// The task history: one tab per category, filters, and the cursors of the pages walked so far.
	let category = $state<TaskCategory>(DEFAULT_TASK_CATEGORY);
	let taskSearch = $state('');
	let searchText = $state(''); // taskSearch once typing paused - every change reloads from the server
	let typeFilter = $state<string[]>([]);
	let statusFilter = $state<string[]>([]);
	let taskCursors = $state<number[]>([]);
	let taskRequestSeq = 0; // only the newest request may update the list

	let taskCmd = $state('');
	let dispatching = $state(false);
	let dispatchError = $state('');

	// One row per network: untagged + every effective VLAN, plus orphaned
	// static IPs whose VLAN is gone (so they can still be removed).
	interface IpRow {
		uid: string; // the VLAN's uid, or UNTAGGED_VLAN_UID
		label: string;
		dhcp: boolean;
		orphan: boolean;
		enabled: boolean;
		address: string;
		gateway: string;
		dns: string;
		mac: string;
	}
	let ipRows = $state<IpRow[]>([]);
	let ipSaving = $state(false);
	let ipError = $state('');
	let ipOk = $state(false);

	async function loadNetworkSettings() {
		try {
			const [eff, saved, macs] = await Promise.all([
				api.get<EffectiveNetworkSettings>(`/api/settings/network/device/${deviceId}`),
				api.get<{ static_ips: StaticIP[] }>(`/api/devices/${deviceId}/settings/network_static_ips`),
				api.get<{ macs: NetworkMAC[] }>(`/api/devices/${deviceId}/settings/network_macs`)
			]);
			const byUid = new Map(saved.static_ips.map((e) => [e.vlan_uid, e]));
			const byMac = new Map(macs.macs.map((e) => [e.vlan_uid, e.mac]));
			const row = (uid: string, label: string, dhcp: boolean, orphan: boolean): IpRow => {
				const e = byUid.get(uid);
				return {
					uid,
					label,
					dhcp,
					orphan,
					enabled: !!e,
					address: e?.address ?? '',
					gateway: e?.gateway ?? '',
					dns: (e?.dns ?? []).join(', '),
					mac: byMac.get(uid) ?? ''
				};
			};
			const rows = [row(UNTAGGED_VLAN_UID, 'Untagged', eff.untagged_dhcp, false)];
			for (const v of eff.vlans) rows.push(row(v.uid, v.name || `VLAN ${v.vid}`, v.ip_dhcp, false));
			const ensure = (uid: string) => {
				if (!rows.some((r) => r.uid === uid)) rows.push(row(uid, 'Deleted VLAN', false, true));
			};
			for (const e of saved.static_ips) ensure(e.vlan_uid);
			for (const m of macs.macs) ensure(m.vlan_uid);
			ipRows = rows;
		} catch {
			loadError = 'Failed to load network settings';
		}
	}

	async function saveNetwork(e: SubmitEvent) {
		e.preventDefault();
		ipOk = false;
		ipError = '';
		ipSaving = true;
		try {
			const static_ips = ipRows
				.filter((r) => r.enabled && !r.orphan)
				.map((r) => ({
					vlan_uid: r.uid,
					address: r.address.trim(),
					gateway: r.gateway.trim(),
					dns: r.dns
						.split(/[\s,]+/)
						.map((d) => d.trim())
						.filter(Boolean)
				}));
			const macs = ipRows
				.filter((r) => !r.orphan && r.mac.trim() !== '')
				.map((r) => ({ vlan_uid: r.uid, mac: r.mac.trim() }));
			await Promise.all([
				api.put(`/api/devices/${deviceId}/settings/network_static_ips`, { static_ips }),
				api.put(`/api/devices/${deviceId}/settings/network_macs`, { macs })
			]);
			ipOk = true;
			await loadNetworkSettings();
		} catch (err) {
			ipError = err instanceof ApiError ? err.body || 'Failed to save' : 'Failed to save';
		} finally {
			ipSaving = false;
		}
	}

	function statusVariant(status: string): BadgeVariant {
		if (status === 'finished') return 'secondary';
		if (isFailedStatus(status)) return 'destructive';
		return 'default';
	}

	// Which failed tasks have their details (command output) expanded.
	const expandedTasks = new SvelteSet<number>();
	function toggleDetails(id: number) {
		if (expandedTasks.has(id)) expandedTasks.delete(id);
		else expandedTasks.add(id);
	}

	// Display type: monitor_type for scheduled monitoring, else the task kind.
	function taskType(t: TaskListItem): string {
		if (t.monitor_type) return t.monitor_type;
		return t.kind;
	}

	async function loadDevice() {
		try {
			device = await api.get<Device>(`/api/devices/${deviceId}`);
			deviceError = '';
		} catch {
			deviceError = 'Failed to load device';
		}
	}

	// Latest stable OpenWrt release (fetched once; used only for the "should-be" version).
	async function loadFirmware() {
		try {
			latestStable = (await api.get<{ latest_stable: string }>('/api/firmware')).latest_stable;
		} catch {
			latestStable = '';
		}
	}

	// Agent version this controller expects (fetched once; "should-be" text).
	// latest_version = newest patch confirmed in the apk repo (empty until first
	// discovery); latest_bootstrap_version likewise for the installer package.
	async function loadAgent() {
		try {
			const info = await api.get<{ expected_version: string; latest_version: string; latest_bootstrap_version: string }>('/api/agent');
			expectedAgentVersion = info.expected_version;
			latestAgentVersion = info.latest_version;
			latestBootstrapVersion = info.latest_bootstrap_version;
		} catch {
			expectedAgentVersion = '';
			latestAgentVersion = '';
			latestBootstrapVersion = '';
		}
	}

	// The device's installed apk packages (recorded hourly by the backend's
	// installed-packages monitor task), for the per-package upgrade list.
	async function loadPackages() {
		try {
			packages = (await api.get<{ packages: DevicePackage[] }>(`/api/devices/${deviceId}/packages`)).packages;
			packagesError = '';
		} catch {
			packagesError = 'Failed to load installed packages';
		}
	}

	// Why a package's "Upgrade" button is disabled: the two controller packages
	// use their status-aware gates (an up-to-date agent/core must not offer an
	// upgrade the server will only 409), everything else just the shared
	// lock + connection gate.
	function packageRowBlockedReason(p: DevicePackage, d: Device, now: number): string {
		if (p.name === 'controller-agent') return agentUpgradeBlockedReason(d, now);
		if (p.name === 'controller-agent-bootstrap') return bootstrapUpgradeBlockedReason(d, now);
		return packageUpgradeBlockedReason(d, now);
	}

	// One page of the history for the current tab/filters/cursor. The server
	// filters and pages (50/page), so each poll reads a page, not the whole history.
	async function loadTasks() {
		const mine = ++taskRequestSeq;
		const query = taskListQuery({
			category,
			types: typeFilter,
			statuses: statusFilter,
			q: searchText,
			before: currentBefore(taskCursors)
		});
		try {
			const result = await api.get<TaskPage>(`/api/devices/${deviceId}/tasks?${query}`);
			if (mine !== taskRequestSeq) return;
			if (result.tasks.length === 0 && taskCursors.length > 0) {
				// the older tasks this page showed were purged meanwhile: back to the newest
				taskCursors = [];
				return loadTasks();
			}
			taskPage = result;
			tasksError = '';
		} catch (err) {
			if (mine === taskRequestSeq) tasksError = `Failed to load the task history: ${describeRequestFailure(err)}`;
		}
	}

	// A new tab or filter starts again from the newest page.
	$effect(() => {
		category;
		searchText;
		typeFilter;
		statusFilter;
		untrack(() => {
			taskCursors = [];
			loadTasks();
		});
	});

	// Searching asks the server, so wait for a pause in the typing.
	$effect(() => {
		const typed = taskSearch;
		const handle = setTimeout(() => (searchText = typed.trim()), 300);
		return () => clearTimeout(handle);
	});

	function selectCategory(next: TaskCategory) {
		if (next === category) return;
		category = next;
		typeFilter = []; // the two tabs have different types
	}

	function olderTasks() {
		if (!taskPage?.has_more || !taskPage.next_before) return;
		taskCursors = olderPage(taskCursors, taskPage.next_before);
		loadTasks();
	}

	function newerTasks() {
		taskCursors = newerPage(taskCursors);
		loadTasks();
	}

	const typeOptions = $derived((taskPage?.types ?? []).map((v) => ({ value: v, label: v })));
	const statusOptions = ALL_TASK_STATUSES.map((v) => ({ value: v, label: v }));
	const taskFiltersActive = $derived(taskSearch !== '' || typeFilter.length > 0 || statusFilter.length > 0);
	const taskRows = $derived(taskPage?.tasks ?? []);
	const firstShown = $derived((pageNumber(taskCursors) - 1) * TASK_PAGE_SIZE + 1);

	function clearTaskFilters() {
		taskSearch = '';
		typeFilter = [];
		statusFilter = [];
	}

	onMount(() => {
		loadDevice();
		loadFirmware();
		loadAgent();
		loadPackages();
		loadNetworkSettings();
		// No push mechanism yet (Roadmap.md C10) - poll every second. The static-IP
		// form is excluded: reloading it would clobber what's being typed.
		return startPolling(() => Promise.all([loadDevice(), loadTasks()]), 1000);
	});
</script>

<svelte:head>
	<title>{device ? `${device.name} - OpenWRT Controller` : 'Device - OpenWRT Controller'}</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<BackLink href="/devices" label="Device List" />

	{#each [loadError, deviceError] as err}
		{#if err}
			<p class="text-sm text-destructive">{err}</p>
		{/if}
	{/each}

	{#if device}
		<Card.Root>
			<Card.Header>
				<div class="flex items-start justify-between gap-3">
					<div class="flex items-center gap-2">
						<Card.Title>{device.name}</Card.Title>
						{#if authState.canWrite}
							<DeviceName {device} onSaved={(d) => (device = d)} />
						{/if}
					</div>
					<div class="flex items-start gap-2">
						{#if authState.canWrite}
							<RebootButton
								{device}
								disabled={!!rebootBlockedReason(device, clock.now)}
								disabledReason={rebootBlockedReason(device, clock.now)}
								onRebooted={loadTasks}
							/>
							<ApplyConfigButton
								deviceId={device.id}
								disabled={!!applyBlockedReason(device, clock.now)}
								disabledReason={applyBlockedReason(device, clock.now)}
								highlight={device.config_status === 'outdated'}
								onApplied={loadTasks}
							/>
							<FirmwareUpgradeButton
								{device}
								disabled={!!upgradeBlockedReason(device, clock.now)}
								disabledReason={upgradeBlockedReason(device, clock.now)}
								onUpgraded={loadTasks}
							/>
							<PackageUpgradeButton
								device={device}
								package="controller-agent"
								label="Agent Upgrade"
								confirmText={`Upgrade ${device.name}'s agent to the latest version?\n\nThe device will be briefly unreachable while its agent restarts.`}
								disabled={!!agentUpgradeBlockedReason(device, clock.now)}
								disabledReason={agentUpgradeBlockedReason(device, clock.now)}
								onUpgraded={loadTasks}
							/>
						{/if}
					</div>
				</div>
			</Card.Header>
			<Card.Content>
				<dl class="grid grid-cols-2 gap-y-2 text-sm sm:grid-cols-4">
					<dt class="text-muted-foreground">Connect ID</dt>
					<dd class="col-span-1 font-mono text-xs">{device.connect_id}</dd>

					<dt class="text-muted-foreground">Group</dt>
					<dd>
						{#if authState.canWrite}
							<DeviceGroup
								{device}
								onChanged={(d) => {
									device = d;
									loadNetworkSettings(); // the networks come from the group
								}}
							/>
						{:else}
							#{device.group_id}
						{/if}
					</dd>

					<dt class="text-muted-foreground">Model</dt>
					<dd>{device.model ?? 'unmanaged'}</dd>

					<dt class="text-muted-foreground">Firmware Version</dt>
					<dd class="font-mono text-xs">
						{device.firmware_version || '-'}
						<FirmwareStatusIcon status={device.firmware_status} {latestStable} />
					</dd>

					<dt class="text-muted-foreground">Status</dt>
					<dd><OnlineBadge {device} /></dd>

					<dt class="text-muted-foreground">Agent Version</dt>
					<dd class="flex flex-wrap items-center gap-x-2 gap-y-1 font-mono text-xs">
						<span class="flex items-center gap-1">
							{device.agent_version || '-'}
							<AgentStatusIcon status={device.agent_status} expectedVersion={expectedAgentVersion} latestVersion={latestAgentVersion} />
						</span>
						{#if device.bootstrap_version}
							<span class="text-muted-foreground">|</span>
							<span class="flex items-center gap-1">
								{device.bootstrap_version}
								<BootstrapStatusIcon status={device.bootstrap_status} latestVersion={latestBootstrapVersion} />
							</span>
						{/if}
					</dd>

					<dt class="text-muted-foreground">Config</dt>
					<dd><ConfigStatusBadge status={device.config_status} /></dd>

					<dt class="text-muted-foreground">Last heartbeat</dt>
					<dd><Timestamp value={device.last_heartbeat_at} /></dd>

					<dt class="text-muted-foreground">Wireless clients</dt>
					<dd>{device.wifi_client_count ?? '-'}</dd>

					<dt class="text-muted-foreground">Last config update</dt>
					<dd><Timestamp value={device.last_config_update_at} /></dd>

					<dt class="text-muted-foreground">MAC</dt>
					<dd>{#if device.mac_address}<CopyText value={device.mac_address} />{:else}-{/if}</dd>

					<dt class="text-muted-foreground">IP addresses</dt>
					<dd class="font-mono text-xs">
						{#each deviceAddresses(device) as ip (ip.address)}
							<div><CopyText value={ip.address}>{ip.address}</CopyText> ({ip.label})</div>
						{:else}
							-
						{/each}
					</dd>

					<dt class="text-muted-foreground">Wireless</dt>
					<dd class="font-mono text-xs">
						<ul class="flex flex-col gap-1">
							{#each device.ssids ?? [] as s (s.ssid)}
								<li class="flex flex-wrap items-center gap-x-3 gap-y-1">
									<span class="font-medium">SSID: {s.ssid}</span>
									<Badge variant="secondary">{bandsLabel(s.bands)}</Badge>
									<Badge variant="outline">{vlanLabel(s)}</Badge>
									{#if s.hidden}<Badge variant="outline">hidden</Badge>{/if}
								</li>
							{/each}
						</ul>
					</dd>

					<dt class="text-muted-foreground">Uptime</dt>
					<dd>{isOnline(device, clock.now) ? formatUptime(device.last_heartbeat_uptime) : '-'}</dd>

				</dl>
			</Card.Content>
		</Card.Root>
		{#if authState.canWrite}
			<DeviceComment deviceId={device.id} value={device.comment ?? ''} onSaved={(d) => (device = d)} />
		{/if}
	{/if}

	<Card.Root>
		<Card.Header>
			<div class="flex items-center justify-between gap-3">
				<Card.Title>Network</Card.Title>
				<Button variant="outline" size="sm" onclick={() => (networkOpen = !networkOpen)}>
					{networkOpen ? 'Hide' : 'Show'}
				</Button>
			</div>
			<Card.Description>
				Device-specific Network settings.
			</Card.Description>
		</Card.Header>
		{#if networkOpen}
			<Card.Content>
				<form onsubmit={saveNetwork} class="flex flex-col gap-4">
					{#each ipRows as r (r.uid)}
						<div class="flex flex-col gap-2 rounded-md border border-border p-3">
							<div class="flex flex-wrap items-center gap-3">
								<span class="font-medium">{r.label}</span>
								{#if r.dhcp}
									<span class="text-xs text-muted-foreground">DHCP is enabled for this network{r.enabled ? ' - this static IP overrides it' : ''}</span>
								{:else if r.orphan}
									<span class="text-xs text-destructive">this VLAN no longer exists - saving removes this entry</span>
								{:else if !r.enabled}
									<span class="text-xs text-muted-foreground">no address (forwarding bridge)</span>
								{/if}
							</div>
							<div class="flex flex-wrap items-center gap-x-6 gap-y-3">
								<div class="flex flex-col gap-1.5">
									<Label for="ip-m-{r.uid}">MAC address</Label>
									<Input
										id="ip-m-{r.uid}"
										class="w-56"
										bind:value={r.mac}
										placeholder={device?.mac_address ?? 'aa:bb:cc:dd:ee:ff'}
										disabled={r.orphan}
									/>
									{#if !r.orphan}
										<p class="text-xs text-muted-foreground">Leave empty to use the device's base MAC.</p>
									{/if}
								</div>
								<div class="flex flex-col gap-1.5">
									<div class="flex items-center gap-2">
										<input id="ip-en-{r.uid}" type="checkbox" bind:checked={r.enabled} disabled={r.orphan} />
										<Label for="ip-en-{r.uid}">Static IP</Label>
									</div>
									{#if !r.orphan}
										<p class="text-xs text-muted-foreground">Tick to configure a static IP.</p>
									{/if}
								</div>
							</div>
							{#if r.enabled || r.orphan}
								<div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
									<div class="flex flex-col gap-1.5">
										<Label for="ip-a-{r.uid}">Address (CIDR)</Label>
										<Input id="ip-a-{r.uid}" bind:value={r.address} placeholder="192.168.1.5/24" disabled={r.orphan} />
									</div>
									<div class="flex flex-col gap-1.5">
										<Label for="ip-g-{r.uid}">Gateway</Label>
										<Input id="ip-g-{r.uid}" bind:value={r.gateway} placeholder="192.168.1.1" disabled={r.orphan} />
									</div>
									<div class="flex flex-col gap-1.5">
										<Label for="ip-d-{r.uid}">DNS servers</Label>
										<Input id="ip-d-{r.uid}" bind:value={r.dns} placeholder="1.1.1.1, 9.9.9.9" disabled={r.orphan} />
									</div>
								</div>
							{/if}
						</div>
					{/each}
					{#if ipError}
						<p class="text-sm text-destructive">{ipError}</p>
					{/if}
					{#if ipOk}
						<p class="text-sm text-green-700 dark:text-green-400">Saved.</p>
					{/if}
					<div>
						<Button type="submit" disabled={ipSaving || !authState.canWrite}>{ipSaving ? 'Saving…' : 'Save'}</Button>
					</div>
				</form>
			</Card.Content>
		{/if}
	</Card.Root>

	{#if device}
		<Card.Root>
			<Card.Header>
				<div class="flex items-center justify-between gap-3">
					<Card.Title>Packages</Card.Title>
					<Button id="packages-toggle" variant="outline" size="sm" onclick={() => (packagesOpen = !packagesOpen)}>
						{packagesOpen ? 'Hide' : 'Show'}
					</Button>
				</div>
				<Card.Description>
					Installed apk packages the device reported.
				</Card.Description>
			</Card.Header>
			{#if packagesOpen}
				<Card.Content>
					{#if packagesError}
						<p class="text-sm text-destructive">{packagesError}</p>
					{:else if packages.length === 0}
						<p class="text-sm text-muted-foreground">No installed packages reported yet.</p>
					{:else}
						<Table.Root>
							<Table.Header>
								<Table.Row>
									<Table.Head>Package</Table.Head>
									<Table.Head>Version</Table.Head>
									<Table.Head></Table.Head>
								</Table.Row>
							</Table.Header>
							<Table.Body>
								{#each packages as p (p.name)}
									<Table.Row>
										<Table.Cell class="font-mono text-xs">{p.name}</Table.Cell>
										<Table.Cell class="font-mono text-xs">{p.version}</Table.Cell>
										<Table.Cell class="text-right">
											{#if authState.canWrite}
												<PackageUpgradeButton
													device={device}
													package={p.name}
													label="Upgrade"
													confirmText={`Upgrade ${p.name} on ${device.name}?`}
													size="xs"
													disabled={!!packageRowBlockedReason(p, device, clock.now)}
													disabledReason={packageRowBlockedReason(p, device, clock.now)}
													onUpgraded={loadTasks}
												/>
											{/if}
										</Table.Cell>
									</Table.Row>
								{/each}
							</Table.Body>
						</Table.Root>
					{/if}
				</Card.Content>
			{/if}
		</Card.Root>
	{/if}

	<Card.Root>
		<Card.Header>
			<div class="flex items-center justify-between gap-3">
				<Card.Title>Statistics</Card.Title>
				<Button id="stats-toggle" variant="outline" size="sm" onclick={() => (statsOpen = !statsOpen)}>
					{statsOpen ? 'Hide' : 'Show'}
				</Button>
			</div>
		</Card.Header>
		{#if statsOpen}
			<Card.Content>
				<DeviceStats {deviceId} cpuCores={device?.cpu_cores} />
			</Card.Content>
		{/if}
	</Card.Root>

	<Card.Root>
		<Card.Header>
			<Card.Title>Task history</Card.Title>
		</Card.Header>
		<Card.Content>
			<div role="tablist" aria-label="Task category" class="mb-4 flex gap-1 border-b border-border">
				{#each TASK_CATEGORIES as c (c.id)}
					<button
						type="button"
						role="tab"
						aria-selected={c.id === category}
						title={c.hint}
						class="-mb-px flex cursor-pointer items-center gap-2 rounded-t-md border-b-4 px-4 py-2 text-sm {c.id === category
							? 'border-primary bg-primary font-semibold text-primary-foreground'
							: 'border-transparent text-muted-foreground hover:bg-muted hover:text-foreground'}"
						onclick={() => selectCategory(c.id)}
					>
						{c.label}
						{#if taskPage}
							<span class="text-xs {c.id === category ? 'opacity-80' : 'text-muted-foreground'}">{taskPage.category_totals[c.id]}</span>
						{/if}
					</button>
				{/each}
			</div>
			<div class="mb-3 flex flex-wrap items-center gap-2">
				<Input class="w-64" type="search" bind:value={taskSearch} placeholder="Search type or status…" aria-label="Search tasks" />
				<MultiSelect label="Type" options={typeOptions} bind:selected={typeFilter} />
				<MultiSelect label="Status" options={statusOptions} bind:selected={statusFilter} />
				{#if taskFiltersActive}
					<Button variant="ghost" size="sm" onclick={clearTaskFilters}>Reset</Button>
				{/if}
			</div>
			{#if tasksError}
				<p class="text-sm text-destructive">{tasksError}</p>
			{:else if !taskPage}
				<p class="text-sm text-muted-foreground">Loading…</p>
			{:else if taskRows.length === 0}
				<p class="text-sm text-muted-foreground">
					{taskFiltersActive
						? 'No tasks match the filters.'
						: category === 'management'
							? 'No management tasks yet - config updates and commands you trigger show up here.'
							: 'No monitoring tasks yet.'}
				</p>
			{:else}
				<Table.Root>
					<Table.Header>
						<Table.Row>
							<Table.Head>Type</Table.Head>
							<Table.Head>Status</Table.Head>
							<Table.Head>Updated</Table.Head>
							<Table.Head></Table.Head>
						</Table.Row>
					</Table.Header>
					<Table.Body>
						{#each taskRows as t (t.id)}
							{@const failure = describeFailure(t)}
							{@const details = failure
								? failure.sections
								: t.kind === 'system_upgrade'
									? describeUpgradeDetails(t)
									: describeConfigDetails(t)}
							<Table.Row>
								<Table.Cell>
									<div class="flex flex-col items-start gap-1">
										<Badge variant="secondary">
											{#if (t.kind === "generic" || t.kind === "package_upgrade") && t.command}
												{t.command}
											{:else}
												{taskType(t)}
												{#if t.command}
													: {t.command}
												{/if}
											{/if}
										</Badge>
										
									</div>
								</Table.Cell>
								<Table.Cell>
									<div class="flex flex-col items-start gap-1">
										<Badge variant={statusVariant(t.status)}>{t.status}</Badge>
										{#if failure}
											<span class="max-w-md text-xs whitespace-normal text-destructive">{failure.headline}</span>
										{/if}
									</div>
								</Table.Cell>
								<Table.Cell class="text-muted-foreground"><Timestamp value={t.updated_at} /></Table.Cell>
								<Table.Cell class="text-right">
									{#if details.length > 0}
										<Button
											variant="ghost"
											size="sm"
											class="cursor-pointer"
											aria-expanded={expandedTasks.has(t.id)}
											onclick={() => toggleDetails(t.id)}
										>
											{expandedTasks.has(t.id) ? 'Hide details' : 'Details'}
										</Button>
									{/if}
								</Table.Cell>
							</Table.Row>
							{#if expandedTasks.has(t.id)}
								<Table.Row>
									<Table.Cell colspan={4} class="bg-muted/40">
										<div class="flex flex-col gap-3 py-1">
											{#each details as s (s.title)}
												<div>
													<p class="mb-1 text-xs font-medium text-muted-foreground">{s.title}</p>
													<pre class="max-h-48 overflow-auto rounded bg-neutral-900 p-2 text-xs whitespace-pre-wrap text-neutral-100">{s.lines.join('\n')}</pre>
												</div>
											{/each}
										</div>
									</Table.Cell>
								</Table.Row>
							{/if}
						{/each}
					</Table.Body>
				</Table.Root>
				{#if taskPage && (taskPage.has_more || taskCursors.length > 0)}
					<div class="mt-3 flex items-center justify-between gap-3">
						<span class="text-xs text-muted-foreground">
							Tasks {firstShown}-{firstShown + taskRows.length - 1} of {taskPage.total}{taskFiltersActive ? ' matching' : ''}
						</span>
						<div class="flex gap-2">
							<Button variant="outline" size="sm" disabled={taskCursors.length === 0} onclick={newerTasks}>
								Newer
							</Button>
							<Button variant="outline" size="sm" disabled={!taskPage.has_more} onclick={olderTasks}>
								Older
							</Button>
						</div>
					</div>
				{/if}
			{/if}
		</Card.Content>
	</Card.Root>
</div>
