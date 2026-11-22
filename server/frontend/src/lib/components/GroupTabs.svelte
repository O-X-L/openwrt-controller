<script lang="ts">
	let { groupId, active }: { groupId: number; active: 'general' | 'network' | 'wireless' | 'system' | 'ssh' | 'stats' } = $props();

	const tabs = $derived([
		{ id: 'general', label: 'General', href: `/groups/${groupId}/settings` },
		{ id: 'network', label: 'Network', href: `/groups/${groupId}/network` },
		{ id: 'wireless', label: 'Wireless', href: `/groups/${groupId}/wireless` },
		{ id: 'system', label: 'System', href: `/groups/${groupId}/system` },
		{ id: 'ssh', label: 'SSH', href: `/groups/${groupId}/ssh` },
		{ id: 'stats', label: 'Statistics', href: `/groups/${groupId}/stats` }
	]);
</script>

<nav class="flex gap-1 border-b border-border" aria-label="Group settings">
	{#each tabs as tab (tab.id)}
		<a
			href={tab.href}
			aria-current={tab.id === active ? 'page' : undefined}
			class="-mb-px rounded-t-md border-b-4 px-5 py-2.5 text-sm {tab.id === active
				? 'border-primary bg-primary font-semibold text-primary-foreground'
				: 'border-transparent text-muted-foreground hover:bg-muted hover:text-foreground'}"
		>
			{tab.label}
		</a>
	{/each}
</nav>
