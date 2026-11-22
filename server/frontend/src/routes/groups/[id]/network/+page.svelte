<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import * as Card from '$shadcn/components/ui/card';
	import { Input } from '$shadcn/components/ui/input';
	import { Label } from '$shadcn/components/ui/label';
	import { Button } from '$shadcn/components/ui/button';
	import GroupTabs from '$lib/components/GroupTabs.svelte';
	import BackLink from '$lib/components/BackLink.svelte';
	import { api, ApiError } from '$lib/api';
	import { authState } from '$lib/auth.svelte';
	import type { EffectiveNetworkSettings, Group, NetworkSettings, VLAN } from '$lib/types';

	const groupId = Number(page.params.id);

	let group = $state<Group | null>(null);
	let effective = $state<EffectiveNetworkSettings | null>(null);
	let loadError = $state('');

	// 'inherit' | 'dhcp' | 'none'
	let untagged = $state('inherit');
	let overrideVlans = $state(false);
	let vlans = $state<VLAN[]>([]);

	let saving = $state(false);
	let saveError = $state('');
	let saveOk = $state(false);

	function newUid(): string {
		const b = new Uint8Array(3);
		crypto.getRandomValues(b);
		return Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');
	}

	async function load() {
		loadError = '';
		try {
			let raw: NetworkSettings;
			[group, raw, effective] = await Promise.all([
				api.get<Group>(`/api/groups/${groupId}`),
				api.get<NetworkSettings>(`/api/groups/${groupId}/settings/device_network`),
				api.get<EffectiveNetworkSettings>(`/api/settings/network/group/${groupId}`)
			]);
			untagged = raw.untagged_dhcp === null || raw.untagged_dhcp === undefined ? 'inherit' : raw.untagged_dhcp ? 'dhcp' : 'none';
			overrideVlans = raw.vlans != null;
			vlans = (raw.vlans ?? effective.vlans).map((v) => ({ ...v }));
		} catch {
			loadError = 'Failed to load settings - is the controller reachable?';
		}
	}

	function addVlan() {
		vlans.push({ uid: newUid(), vid: 0, ip_dhcp: false, name: '', description: '' });
	}

	function removeVlan(i: number) {
		vlans.splice(i, 1);
	}

	function validate(): string {
		if (!overrideVlans) return '';
		const seen = new Set<number>();
		for (const v of vlans) {
			if (!Number.isInteger(v.vid) || v.vid < 2 || v.vid > 4096) return 'VLAN IDs must be whole numbers from 2 to 4096.';
			if (seen.has(v.vid)) return `VLAN ID ${v.vid} is used twice.`;
			seen.add(v.vid);
		}
		return '';
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		saveOk = false;
		saveError = validate();
		if (saveError) return;
		saving = true;
		try {
			await api.put(`/api/groups/${groupId}/settings/device_network`, {
				untagged_dhcp: untagged === 'inherit' ? null : untagged === 'dhcp',
				vlans: overrideVlans
					? vlans.map((v) => ({
							uid: v.uid,
							vid: Number(v.vid),
							ip_dhcp: v.ip_dhcp,
							name: v.name?.trim() ?? '',
							description: v.description?.trim() ?? ''
						}))
					: null
			});
			saveOk = true;
			await load();
		} catch (err) {
			saveError = err instanceof ApiError ? err.body || 'Failed to save settings' : 'Failed to save settings';
		} finally {
			saving = false;
		}
	}

	onMount(load);
</script>

<svelte:head>
	<title>{group ? `Network settings - ${group.pretty_name} - OpenWRT Controller` : 'Network settings - OpenWRT Controller'}</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<BackLink href="/groups" label="Groups Overview" />
	<GroupTabs {groupId} active="network" />

	{#if loadError}
		<p class="text-sm text-destructive">{loadError}</p>
	{/if}

	<Card.Root>
		<Card.Header>
			<Card.Title>{group ? `Network settings - ${group.pretty_name}` : 'Network settings'}</Card.Title>
			<Card.Description>
				Every network is a bridge to the access point's uplink. Only the network the access point itself uses
				to reach the controller needs an address. Choose DHCP as the group default here; a single device can
				still override it with its own static IP on the device page. All other networks stay forwarding bridges.
			</Card.Description>
		</Card.Header>
		<Card.Content>
			<form onsubmit={save} class="flex flex-col gap-6">
				<div class="flex flex-col gap-1.5">
					<Label for="untagged">Untagged network</Label>
					<select
						id="untagged"
						bind:value={untagged}
						class="h-9 w-full max-w-sm rounded-md border border-input bg-transparent px-3 text-sm"
					>
						<option value="inherit">Inherit</option>
						<option value="dhcp">DHCP - dynamicalls assign Device-IP</option>
						<option value="none">No Device-IP</option>
					</select>
					{#if effective}
						<p class="text-xs text-muted-foreground">
							Resolved: {effective.untagged_dhcp ? 'DHCP' : 'no group-level address'}
						</p>
					{/if}
				</div>

				<div class="flex flex-col gap-3">
					<div class="flex items-center gap-2">
						<input id="override" type="checkbox" bind:checked={overrideVlans} />
						<Label for="override">Override the VLAN list (otherwise inherited)</Label>
					</div>

					{#if overrideVlans}
						{#if vlans.length === 0}
							<p class="text-sm text-muted-foreground">No VLANs - only the untagged network.</p>
						{/if}
						{#each vlans as v, i (v.uid)}
							<div class="flex flex-col gap-3 rounded-md border border-border p-3">
								<div class="flex flex-wrap items-end gap-3">
									<div class="flex flex-col gap-1.5">
										<Label for="vid-{v.uid}">VLAN ID (2-4096)</Label>
										<Input id="vid-{v.uid}" type="number" min="2" max="4096" bind:value={v.vid} class="w-32" />
									</div>
									<div class="flex flex-col gap-1.5">
										<Label for="vname-{v.uid}">Name (optional)</Label>
										<Input id="vname-{v.uid}" bind:value={v.name} placeholder="e.g. Office" class="w-48" />
									</div>
									<div class="flex items-center gap-2 pb-2">
										<input id="dhcp-{v.uid}" type="checkbox" bind:checked={v.ip_dhcp} />
										<Label for="dhcp-{v.uid}">DHCP (a device's static IP overrides it)</Label>
									</div>
									<div class="ml-auto">
										<Button type="button" variant="ghost" size="sm" onclick={() => removeVlan(i)}>Remove</Button>
									</div>
								</div>
								<div class="flex flex-col gap-1.5">
									<Label for="vdesc-{v.uid}">Description (optional)</Label>
									<Input id="vdesc-{v.uid}" bind:value={v.description} placeholder="What this network is for" />
								</div>
							</div>
						{/each}
						<div>
							<Button type="button" variant="outline" size="sm" onclick={addVlan}>Add VLAN</Button>
						</div>
					{:else if effective}
						<p class="text-sm text-muted-foreground">
							Inherited: {effective.vlans.length === 0
								? 'no VLANs'
								: effective.vlans.map((v) => `${v.name ? `${v.name} (VLAN ${v.vid})` : `VLAN ${v.vid}`}${v.ip_dhcp ? ' (DHCP)' : ''}`).join(', ')}
						</p>
					{/if}
				</div>

				{#if saveError}
					<p class="text-sm text-destructive">{saveError}</p>
				{/if}
				{#if saveOk}
					<p class="text-sm text-green-700 dark:text-green-400">Saved.</p>
				{/if}
				<div>
					<Button type="submit" disabled={saving || !authState.canWrite}>{saving ? 'Saving…' : 'Save'}</Button>
				</div>
			</form>
		</Card.Content>
	</Card.Root>
</div>
