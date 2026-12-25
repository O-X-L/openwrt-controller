<script lang="ts">
	import { Button } from '$shadcn/components/ui/button';

	let {
		label,
		options,
		value = $bindable(''),
		placeholder = 'Select…',
		disabled = false,
		onchange = undefined as ((v: string) => void) | undefined
	}: {
		label: string;
		options: { value: string; label: string; disabled?: boolean }[];
		value?: string;
		placeholder?: string;
		disabled?: boolean;
		onchange?: (v: string) => void;
	} = $props();

	let open = $state(false);
	let root: HTMLDivElement | undefined = $state();

	const selectedLabel = $derived(options.find((o) => o.value === value)?.label ?? '');

	function choose(v: string) {
		open = false;
		if (v === value) return;
		value = v;
		onchange?.(v);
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
		class="w-full cursor-pointer justify-between"
		aria-haspopup="listbox"
		aria-expanded={open}
		aria-label={label}
		{disabled}
		onclick={() => (open = !open)}
	>
		<span class="truncate">{selectedLabel || placeholder}</span>
		<span aria-hidden="true">▾</span>
	</Button>
	{#if open}
		<div
			class="absolute left-0 z-20 mt-1 flex max-h-64 min-w-full flex-col gap-0.5 overflow-auto rounded-md border border-border bg-popover p-1 text-popover-foreground shadow-md"
			role="listbox"
			aria-label={label}
		>
			{#if options.length === 0}
				<span class="px-1 text-xs text-muted-foreground">Nothing to choose from</span>
			{/if}
			{#each options as o (o.value)}
				<button
					type="button"
					role="option"
					aria-selected={o.value === value}
					disabled={o.disabled}
					class="rounded px-2 py-1 text-left text-sm {o.disabled
						? 'cursor-not-allowed text-muted-foreground/50'
						: o.value === value
							? 'bg-muted'
							: 'hover:bg-muted'}"
					onclick={() => choose(o.value)}
				>
					{o.label}
				</button>
			{/each}
		</div>
	{/if}
</div>
