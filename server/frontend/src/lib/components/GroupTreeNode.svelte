<script lang="ts">
	import { Settings } from '@lucide/svelte';
	import { Button } from '$shadcn/components/ui/button';
	import GroupTreeNode from './GroupTreeNode.svelte';
	import type { Group } from '$lib/types';
	import { authState } from '$lib/auth.svelte';

	let {
		group,
		childrenOf,
		onRename,
		onDelete
	}: {
		group: Group;
		childrenOf: (parentId: number) => Group[];
		onRename: (g: Group) => void;
		onDelete: (g: Group) => void;
	} = $props();

	const kids = $derived(childrenOf(group.id));

	const OVERRIDE_LABELS: Record<string, string> = {
		general: 'General',
		network: 'Network',
		system: 'System',
		ssh: 'SSH',
		wireless: 'Wireless'
	};
	const overrideTitle = $derived(
		group.overrides?.length
			? `Overrides: ${group.overrides.map((k) => OVERRIDE_LABELS[k] ?? k).join(', ')}`
			: ''
	);
</script>

<li>
	<div class="flex items-center gap-2 py-1">
		<a href="/groups/{group.id}/settings" class="text-sm font-medium text-foreground hover:underline">
			{group.pretty_name}
		</a>
		{#if group.is_default || group.parent_id === null}
			<span class="text-xs text-muted-foreground">(protected)</span>
		{/if}
		{#if group.overrides?.length}
			<span title={overrideTitle} class="inline-flex text-muted-foreground" aria-hidden="true">
				<Settings class="h-3.5 w-3.5" />
			</span>
		{/if}
		{#if !group.is_default && group.parent_id !== null && authState.canWrite}
			<Button variant="ghost" size="sm" onclick={() => onRename(group)}>Rename</Button>
			<Button variant="ghost" size="sm" onclick={() => onDelete(group)}>Delete</Button>
		{/if}
	</div>
	{#if kids.length > 0}
		<ul class="ml-5 border-l border-border pl-4">
			{#each kids as kid (kid.id)}
				<GroupTreeNode group={kid} {childrenOf} {onRename} {onDelete} />
			{/each}
		</ul>
	{/if}
</li>
