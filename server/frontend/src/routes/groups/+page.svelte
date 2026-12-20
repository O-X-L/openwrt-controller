<script lang="ts">
	import { onMount } from 'svelte';
	import * as Card from '$shadcn/components/ui/card';
	import { Input } from '$shadcn/components/ui/input';
	import { Label } from '$shadcn/components/ui/label';
	import { Button } from '$shadcn/components/ui/button';
	import GroupTreeNode from '$lib/components/GroupTreeNode.svelte';
	import SingleSelect from '$lib/components/SingleSelect.svelte';
	import { api, ApiError } from '$lib/api';
	import type { Group } from '$lib/types';
	import { authState } from '$lib/auth.svelte';

	let groups = $state<Group[]>([]);
	let loadError = $state('');

	let newName = $state('');
	let newParentId = $state('');
	let creating = $state(false);
	let createError = $state('');

	async function load() {
		loadError = '';
		try {
			groups = await api.get<Group[]>('/api/groups');
			if (!newParentId) {
				const def = groups.find((g) => g.is_default);
				if (def) newParentId = String(def.id);
			}
		} catch {
			loadError = 'Failed to load groups - is the controller reachable?';
		}
	}

	function childrenOf(parentId: number): Group[] {
		return groups.filter((g) => g.parent_id === parentId);
	}

	const roots = $derived(groups.filter((g) => g.parent_id === null));

	// "Default" (is_default) first, then alphabetical - same order as the
	// device-list view's group dropdown.
	const parentOptions = $derived(
		[...groups]
			.sort((a, b) => {
				if (a.is_default !== b.is_default) return a.is_default ? -1 : 1;
				return a.pretty_name.localeCompare(b.pretty_name);
			})
			.map((g) => ({ value: String(g.id), label: g.pretty_name }))
	);

	async function createGroup(e: SubmitEvent) {
		e.preventDefault();
		createError = '';
		creating = true;
		try {
			await api.post('/api/groups', { parent_id: Number(newParentId), pretty_name: newName });
			newName = '';
			await load();
		} catch (err) {
			createError = err instanceof ApiError ? err.body || 'Failed to create group' : 'Failed to create group';
		} finally {
			creating = false;
		}
	}

	async function renameGroup(g: Group) {
		const name = prompt('New name', g.pretty_name);
		if (!name || name === g.pretty_name) return;
		try {
			await api.patch(`/api/groups/${g.id}`, { pretty_name: name });
			await load();
		} catch {
			loadError = 'Failed to rename group';
		}
	}

	async function deleteGroup(g: Group) {
		if (!confirm(`Delete group "${g.pretty_name}"?`)) return;
		try {
			await api.delete(`/api/groups/${g.id}`);
			await load();
		} catch (err) {
			loadError = err instanceof ApiError ? err.body || 'Failed to delete group' : 'Failed to delete group';
		}
	}

	onMount(load);
</script>

<svelte:head>
	<title>Groups - OpenWRT Controller</title>
</svelte:head>

<div class="flex flex-col gap-6">
	{#if authState.canWrite}
		<Card.Root class="overflow-visible">
			<Card.Header>
				<Card.Title>Add group</Card.Title>
			</Card.Header>
			<Card.Content>
				<form onsubmit={createGroup} class="flex flex-wrap items-end gap-3">
					<div class="flex min-w-48 flex-col gap-1.5">
						<Label for="name">Name</Label>
						<Input id="name" bind:value={newName} placeholder="office-aps" required />
					</div>
					<div class="flex min-w-48 flex-col gap-1.5">
						<Label>Parent</Label>
						<SingleSelect label="Parent" options={parentOptions} bind:value={newParentId} />
					</div>
					<Button type="submit" disabled={creating}>{creating ? 'Creating…' : 'Create'}</Button>
				</form>
				{#if createError}
					<p class="mt-2 text-sm text-destructive">{createError}</p>
				{/if}
			</Card.Content>
		</Card.Root>
	{/if}

	<Card.Root>
		<Card.Header>
			<Card.Title>Groups</Card.Title>
		</Card.Header>
		<Card.Content>
			{#if loadError}
				<p class="text-sm text-destructive">{loadError}</p>
			{:else}
				<ul>
					{#each roots as root (root.id)}
						<GroupTreeNode group={root} {childrenOf} onRename={renameGroup} onDelete={deleteGroup} />
					{/each}
				</ul>
			{/if}
		</Card.Content>
	</Card.Root>
</div>
