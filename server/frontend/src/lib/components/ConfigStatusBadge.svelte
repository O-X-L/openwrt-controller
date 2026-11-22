<script lang="ts">
	import { Badge } from '$shadcn/components/ui/badge';
	import type { ConfigStatus } from '$lib/types';

	let { status }: { status?: ConfigStatus } = $props();

	const LABELS: Record<ConfigStatus, { text: string; title: string; class: string }> = {
		up_to_date: {
			text: 'Up to date',
			title: 'The effective config is what was last applied successfully',
			class: 'text-green-700 dark:text-green-400'
		},
		outdated: {
			text: 'Outdated',
			title: 'The effective config changed since the last successful apply - apply it to the device',
			class: 'text-amber-700 dark:text-amber-400'
		},
		unknown: {
			text: 'Unknown',
			title: 'Applied before changes were tracked, or the config could not be rendered - apply once to track it',
			class: 'text-muted-foreground'
		},
		unmanaged: {
			text: 'Unmanaged',
			title: 'No supported hardware model linked - no config can be applied',
			class: 'text-muted-foreground'
		}
	};

	const label = $derived(status ? LABELS[status] : undefined);
</script>

{#if label}
	<Badge variant="outline" class={label.class} title={label.title}>{label.text}</Badge>
{:else}
	-
{/if}
