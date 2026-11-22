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
	import type { EffectiveGeneralSettings, GeneralSettings, Group } from '$lib/types';

	const groupId = Number(page.params.id);

	let group = $state<Group | null>(null);
	let raw = $state<GeneralSettings | null>(null);
	let effective = $state<EffectiveGeneralSettings | null>(null);
	let loadError = $state('');

	let monitorInterval = $state('');
	let statsRetention = $state('');
	let saving = $state(false);
	let saveError = $state('');
	let saveOk = $state(false);

	async function load() {
		loadError = '';
		try {
			[group, raw, effective] = await Promise.all([
				api.get<Group>(`/api/groups/${groupId}`),
				api.get<GeneralSettings>(`/api/groups/${groupId}/settings/general`),
				api.get<EffectiveGeneralSettings>(`/api/settings/general/group/${groupId}`)
			]);
			monitorInterval = raw?.monitor_interval_seconds != null ? String(raw.monitor_interval_seconds) : '';
			statsRetention = raw?.stats_retention_hours != null ? String(raw.stats_retention_hours) : '';
		} catch {
			loadError = 'Failed to load settings - is the controller reachable?';
		}
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		saveError = '';
		saveOk = false;
		saving = true;
		try {
			await api.put(`/api/groups/${groupId}/settings/general`, {
				monitor_interval_seconds: monitorInterval ? Number(monitorInterval) : null,
				stats_retention_hours: statsRetention ? Number(statsRetention) : null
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
	<title>{group ? `General settings - ${group.pretty_name} - OpenWRT Controller` : 'General settings - OpenWRT Controller'}</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<BackLink href="/groups" label="Groups Overview" />
	<GroupTabs {groupId} active="general" />

	{#if loadError}
		<p class="text-sm text-destructive">{loadError}</p>
	{/if}

	<Card.Root>
		<Card.Header>
			<Card.Title>{group ? `General settings - ${group.pretty_name}` : 'General settings'}</Card.Title>
			<Card.Description>
				Leave a field blank to inherit it from the nearest ancestor group that sets it.
			</Card.Description>
		</Card.Header>
		<Card.Content>
			<form onsubmit={save} class="flex flex-col gap-4">
				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<div class="flex flex-col gap-1.5">
						<Label for="mi">Monitor interval (seconds)</Label>
						<Input id="mi" type="number" bind:value={monitorInterval} placeholder="inherit" />
						{#if effective}
							<p class="text-xs text-muted-foreground">Resolved: {effective.monitor_interval_seconds}s</p>
						{/if}
					</div>
					<div class="flex flex-col gap-1.5">
						<Label for="sr">Stats retention (hours)</Label>
						<Input id="sr" type="number" bind:value={statsRetention} placeholder="inherit" />
						{#if effective}
							<p class="text-xs text-muted-foreground">Resolved: {effective.stats_retention_hours}h</p>
						{/if}
					</div>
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
