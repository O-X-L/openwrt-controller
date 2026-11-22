<script lang="ts">
	import { Button } from '$shadcn/components/ui/button';
	import type { UserRole } from '$lib/types';

	const ROLES: UserRole[] = ['admin', 'read-write', 'read-only'];

	let {
		value,
		disabled = false,
		title = undefined as string | undefined,
		onChange
	}: {
		value: UserRole;
		disabled?: boolean;
		title?: string;
		onChange?: (role: UserRole) => void;
	} = $props();

	let open = $state(false);
	let root: HTMLDivElement | undefined = $state();

	function choose(role: UserRole) {
		open = false;
		if (role === value) return;
		onChange?.(role);
	}

	function onWindowClick(e: MouseEvent) {
		if (open && root && !root.contains(e.target as Node)) open = false;
	}

	function onKeydown(e: KeyboardEvent) {
		if (e.key === 'Escape') open = false;
	}
</script>

<svelte:window onclick={onWindowClick} onkeydown={onKeydown} />

<div class="relative" bind:this={root}>
	<Button
		type="button"
		variant="outline"
		size="sm"
		class="w-32 cursor-pointer justify-between"
		aria-haspopup="listbox"
		aria-expanded={open}
		{disabled}
		{title}
		onclick={() => (open = !open)}
	>
		<span>{value}</span>
		<span aria-hidden="true">▾</span>
	</Button>
	{#if open}
		<div
			class="absolute left-0 z-20 mt-1 flex min-w-32 flex-col gap-0.5 rounded-md border border-border bg-popover p-1 text-popover-foreground shadow-md"
			role="listbox"
		>
			{#each ROLES as role (role)}
				<button
					type="button"
					role="option"
					aria-selected={role === value}
					class="cursor-pointer rounded px-2 py-1 text-left text-sm hover:bg-muted"
					onclick={() => choose(role)}
				>
					{role}
				</button>
			{/each}
		</div>
	{/if}
</div>
