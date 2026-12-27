<script lang="ts">
	import { CircleArrowUp, CircleCheck, CircleX, TriangleAlert } from '@lucide/svelte';
	import type { AgentStatus } from '$lib/types';
	import { agentStatusText } from '$lib/agent';

	let { status, expectedVersion = '', latestVersion = '' }: { status?: AgentStatus; expectedVersion?: string; latestVersion?: string } = $props();

	const text = $derived(agentStatusText(status, expectedVersion, latestVersion));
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
		{:else if status === 'unsupported'}
			<CircleX class="size-4 text-slate-500 dark:text-slate-400" aria-label={text} />
		{/if}
	</span>
{/if}
