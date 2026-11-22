<script lang="ts">
	import type { Snippet } from 'svelte';
	import { Label } from '$shadcn/components/ui/label';

	// One inheritable setting: not overridden it shows what it resolves to,
	// overridden it shows the editor (the children).
	let {
		id,
		label,
		on = $bindable(false),
		resolved,
		hint = '',
		locked = false,
		children
	}: {
		id: string;
		label: string;
		on: boolean;
		// what the setting resolves to while it is inherited
		resolved: string;
		hint?: string;
		// a setting that must be set here (nothing above to inherit from): stays overridden
		locked?: boolean;
		children: Snippet;
	} = $props();
</script>

<div class="flex flex-col gap-1.5">
	<div class="flex items-center justify-between gap-2">
		<Label for={id}>{label}</Label>
		<label class="flex items-center gap-1.5 text-xs text-muted-foreground">
			<input type="checkbox" bind:checked={on} disabled={locked} />
			Override
		</label>
	</div>
	{#if on}
		{@render children()}
	{:else}
		<p id={id} class="min-h-9 rounded-md border border-dashed border-border px-3 py-2 text-sm text-muted-foreground">
			Inherited: {resolved}
		</p>
	{/if}
	{#if hint}
		<p class="text-xs text-muted-foreground">{hint}</p>
	{/if}
</div>
