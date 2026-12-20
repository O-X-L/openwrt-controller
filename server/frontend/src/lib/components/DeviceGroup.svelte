<script lang="ts">
	import { onMount } from 'svelte';
	import { Button } from '$shadcn/components/ui/button';
	import { api, ApiError } from '$lib/api';
	import type { Device, Group } from '$lib/types';

	let { device, onChanged }: { device: Device; onChanged?: (d: Device) => void } = $props();

	let groups = $state<Group[]>([]);
	let editing = $state(false);
	let selected = $state('');
	let saving = $state(false);
	let error = $state('');

	onMount(async () => {
		try {
			groups = await api.get<Group[]>('/api/groups');
		} catch {
			// the id is shown instead of the name; changing needs the list, retried on "Change"
		}
	});

	const name = $derived(groups.find((g) => g.id === device.group_id)?.pretty_name ?? `#${device.group_id}`);

	// "Default" (is_default) first, then alphabetical - same order as the
	// device-list view's group dropdown.
	const sortedGroups = $derived(
		[...groups].sort((a, b) => {
			if (a.is_default !== b.is_default) return a.is_default ? -1 : 1;
			return a.pretty_name.localeCompare(b.pretty_name);
		})
	);

	async function startEditing() {
		error = '';
		if (groups.length === 0) {
			try {
				groups = await api.get<Group[]>('/api/groups');
			} catch {
				error = 'Failed to load the groups';
				return;
			}
		}
		selected = String(device.group_id);
		editing = true;
	}

	async function save() {
		const target = groups.find((g) => g.id === Number(selected));
		if (!target || target.id === device.group_id) {
			editing = false;
			return;
		}
		if (!confirm(`Move "${device.name}" to the group "${target.pretty_name}"?\n\nThe device gets that group's settings with its next Apply. Static IPs and MAC overrides on networks the new group doesn't have are kept but unused - they show up as "Deleted VLAN" below and can be removed there.`)) return;
		saving = true;
		error = '';
		try {
			const d = await api.put<Device>(`/api/devices/${device.id}/group`, { group_id: target.id });
			editing = false;
			onChanged?.(d);
		} catch (err) {
			error = err instanceof ApiError ? err.body.trim() || 'Failed to change the group' : 'Failed to change the group';
		} finally {
			saving = false;
		}
	}
</script>

{#if editing}
	<div class="flex flex-wrap items-center gap-2">
		<select
			bind:value={selected}
			aria-label="Group"
			class="h-8 rounded-md border border-input bg-transparent px-2 py-1 text-sm shadow-xs outline-none"
		>
			{#each sortedGroups as g (g.id)}
				<option value={String(g.id)}>{g.pretty_name}</option>
			{/each}
		</select>
		<Button size="sm" onclick={save} disabled={saving}>{saving ? 'Saving…' : 'Save'}</Button>
		<Button size="sm" variant="ghost" onclick={() => (editing = false)} disabled={saving}>Cancel</Button>
	</div>
{:else}
	<span class="inline-flex items-center gap-2">
		<a href="/groups/{device.group_id}/settings" class="underline-offset-4 hover:underline">{name}</a>
		<Button size="sm" variant="outline" class="h-6 px-2 text-xs" onclick={startEditing}>Change</Button>
	</span>
{/if}
{#if error}
	<p class="text-xs text-destructive">{error}</p>
{/if}
