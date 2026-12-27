<script lang="ts">
	import { CircleArrowUp, CircleCheck } from '@lucide/svelte';
	import type { BootstrapStatus } from '$lib/types';
	import { bootstrapStatusText } from '$lib/bootstrap';

	let { status, latestVersion = '' }: { status?: BootstrapStatus; latestVersion?: string } = $props();

	const text = $derived(bootstrapStatusText(status, latestVersion));
</script>

{#if status}
	<span class="inline-flex" title={text}>
		{#if status === 'up-to-date'}
			<CircleCheck class="size-4 text-green-700 dark:text-green-400" aria-label={text} />
		{:else if status === 'update-available'}
			<CircleArrowUp class="size-4 text-blue-700 dark:text-blue-400" aria-label={text} />
		{/if}
	</span>
{/if}
