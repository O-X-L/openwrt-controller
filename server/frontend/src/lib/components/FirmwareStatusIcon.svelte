<script lang="ts">
	import { CircleArrowUp, CircleCheck, TriangleAlert } from '@lucide/svelte';
	import type { FirmwareStatus } from '$lib/types';
	import { firmwareStatusText } from '$lib/firmware';

	let { status, latestStable = '' }: { status?: FirmwareStatus; latestStable?: string } = $props();

	const text = $derived(firmwareStatusText(status, latestStable));
</script>

{#if status}
	<span class="inline-flex" title={text}>
		{#if status === 'up-to-date'}
			<CircleCheck class="size-4 text-green-700 dark:text-green-400" aria-label={text} />
		{:else if status === 'update-available'}
			<CircleArrowUp class="size-4 text-blue-700 dark:text-blue-400" aria-label={text} />
		{:else if status === 'outdated'}
			<TriangleAlert class="size-4 text-amber-700 dark:text-amber-400" aria-label={text} />
		{:else if status === 'very-old'}
			<TriangleAlert class="size-4 text-red-700 dark:text-red-400" aria-label={text} />
		{/if}
	</span>
{/if}
