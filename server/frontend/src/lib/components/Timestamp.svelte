<script lang="ts">
	import { clock } from '$lib/clock.svelte';
	import { formatFull, formatTimestamp } from '$lib/format';

	let { value, fallback = 'never' }: { value?: string | null; fallback?: string } = $props();
</script>

{#if value}
	<time datetime={value} title={formatFull(value)}>{formatTimestamp(value, clock.now)}</time>
{:else}
	{fallback}
{/if}
