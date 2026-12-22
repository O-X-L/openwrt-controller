<script lang="ts">
	import { onMount } from 'svelte';
	import * as Card from '$shadcn/components/ui/card';
	import { Label } from '$shadcn/components/ui/label';
	import GroupStats from '$lib/components/GroupStats.svelte';
	import GroupDevices from '$lib/components/GroupDevices.svelte';
	import SingleSelect from '$lib/components/SingleSelect.svelte';
	import { api } from '$lib/api';
	import type { Group } from '$lib/types';

	let groups = $state<Group[]>([]);
	let selectedGroupId = $state('');
	let loadError = $state('');

	// The group whose statistics are shown. The dropdown pre-selects the "Global"
	// root group (the one with no parent) - nothing is rendered until the list
	// arrives so we know which group that is.
	const groupId = $derived(Number(selectedGroupId));

	const sortedGroups = $derived(
		[...groups].sort((a, b) => {
			if (a.is_default !== b.is_default) return a.is_default ? -1 : 1;
			return a.pretty_name.localeCompare(b.pretty_name);
		})
	);
	const groupOptions = $derived(sortedGroups.map((g) => ({ value: String(g.id), label: g.pretty_name })));
	const selectedGroup = $derived(sortedGroups.find((g) => g.id === groupId) ?? null);

	onMount(async () => {
		try {
			groups = await api.get<Group[]>('/api/groups');
			const global = groups.find((g) => g.parent_id === null);
			if (global) selectedGroupId = String(global.id);
		} catch {
			loadError = 'Failed to load groups - is the controller reachable?';
		}
	});
</script>

<svelte:head>
	<title>Dashboard - OpenWRT Controller</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-end gap-3">
		<div class="flex min-w-48 flex-col gap-1.5">
			<Label>Group</Label>
			<SingleSelect label="Group" options={groupOptions} bind:value={selectedGroupId} />
		</div>
	</div>

	{#if loadError}
		<p class="text-sm text-destructive">{loadError}</p>
	{/if}

	{#if selectedGroup}
		{#key groupId}
			<Card.Root>
				<Card.Header>
					<Card.Title>Statistics - {selectedGroup.pretty_name}</Card.Title>
				</Card.Header>
				<Card.Content>
					<GroupStats {groupId} />
				</Card.Content>
			</Card.Root>

			<Card.Root>
				<Card.Header>
					<Card.Title>Devices</Card.Title>
					<Card.Description>Every device of this group and its sub-groups.</Card.Description>
				</Card.Header>
				<Card.Content>
					<GroupDevices {groupId} />
				</Card.Content>
			</Card.Root>
		{/key}
	{/if}
</div>
