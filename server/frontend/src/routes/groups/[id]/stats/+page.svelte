<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import * as Card from '$shadcn/components/ui/card';
	import GroupStats from '$lib/components/GroupStats.svelte';
	import GroupDevices from '$lib/components/GroupDevices.svelte';
	import GroupTabs from '$lib/components/GroupTabs.svelte';
	import BackLink from '$lib/components/BackLink.svelte';
	import { api } from '$lib/api';
	import type { Group } from '$lib/types';

	const groupId = Number(page.params.id);

	let group = $state<Group | null>(null);
	let loadError = $state('');

	onMount(async () => {
		try {
			group = await api.get<Group>(`/api/groups/${groupId}`);
		} catch {
			loadError = 'Failed to load the group - is the controller reachable?';
		}
	});
</script>

<svelte:head>
	<title>{group ? `Statistics - ${group.pretty_name} - OpenWRT Controller` : 'Statistics - OpenWRT Controller'}</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<BackLink href="/groups" label=" Overview" />
	<GroupTabs {groupId} active="stats" />

	{#if loadError}
		<p class="text-sm text-destructive">{loadError}</p>
	{/if}

	<Card.Root>
		<Card.Header>
			<Card.Title>{group ? `Statistics - ${group.pretty_name}` : 'Statistics'}</Card.Title>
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
</div>
