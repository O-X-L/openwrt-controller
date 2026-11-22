<script lang="ts">
	import type { Snippet } from 'svelte';

	// Text that copies `value` to the clipboard on click and says so for a moment.
	let { value, children }: { value: string; children?: Snippet } = $props();

	let copied = $state(false);
	let timer: ReturnType<typeof setTimeout> | undefined;

	async function copy() {
		try {
			await navigator.clipboard.writeText(value);
		} catch {
			return;
		}
		copied = true;
		clearTimeout(timer);
		timer = setTimeout(() => (copied = false), 750);
	}
</script>

<button
	type="button"
	class="cursor-pointer rounded px-1 hover:bg-muted hover:text-foreground"
	title="Click to copy"
	onclick={copy}
>
	{#if copied}Copied to Clipboard{:else if children}{@render children()}{:else}{value}{/if}
</button>
