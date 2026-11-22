<script lang="ts">
	import { Button } from '$shadcn/components/ui/button';

	let {
		label,
		options,
		selected = $bindable([])
	}: {
		label: string;
		options: { value: string; label: string }[];
		selected?: string[];
	} = $props();

	let open = $state(false);
	let root: HTMLDivElement | undefined = $state();

	function toggle(value: string) {
		selected = selected.includes(value) ? selected.filter((v) => v !== value) : [...selected, value];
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
		class="cursor-pointer"
		aria-haspopup="listbox"
		aria-expanded={open}
		onclick={() => (open = !open)}
	>
		{label}{selected.length > 0 ? ` (${selected.length})` : ''}
		<span aria-hidden="true">▾</span>
	</Button>
	{#if open}
		<div
			class="absolute left-0 z-20 mt-1 flex max-h-64 min-w-48 flex-col gap-1 overflow-auto rounded-md border border-border bg-popover p-2 text-popover-foreground shadow-md"
			role="listbox"
			aria-multiselectable="true"
			aria-label={label}
		>
			{#if options.length === 0}
				<span class="px-1 text-xs text-muted-foreground">Nothing to choose from</span>
			{/if}
			{#each options as o (o.value)}
				<label class="flex cursor-pointer items-center gap-2 rounded px-1 py-0.5 text-sm hover:bg-muted">
					<input type="checkbox" checked={selected.includes(o.value)} onchange={() => toggle(o.value)} />
					{o.label}
				</label>
			{/each}
			{#if selected.length > 0}
				<button
					type="button"
					class="mt-1 cursor-pointer border-t border-border px-1 pt-1.5 text-left text-xs text-muted-foreground hover:text-foreground"
					onclick={() => (selected = [])}
				>
					Clear
				</button>
			{/if}
		</div>
	{/if}
</div>
