<script lang="ts">
	import { Badge } from '$shadcn/components/ui/badge';
	import { clock } from '$lib/clock.svelte';
	import { connectionState, type ConnectionState } from '$lib/device';
	import { formatFull, formatTimestamp } from '$lib/format';
	import type { Device } from '$lib/types';

	let { device }: { device: Pick<Device, 'online' | 'last_heartbeat_at'> } = $props();

	const STYLES: Record<ConnectionState, { text: string; class: string }> = {
		online: { text: 'Online', class: 'border-green-600/40 bg-green-500/15 text-green-700 dark:text-green-400' },
		contact_lost: {
			text: 'Contact lost',
			class: 'border-amber-600/40 bg-amber-500/15 text-amber-700 dark:text-amber-400'
		},
		offline: { text: 'Offline', class: 'border-red-600/40 bg-red-500/15 text-red-700 dark:text-red-400' }
	};

	const state = $derived(connectionState(device, clock.now));
	const seen = $derived(device.last_heartbeat_at);
	const title = $derived(
		seen ? `Seen: ${formatTimestamp(seen, clock.now)} (${formatFull(seen)})` : 'Never seen'
	);
</script>

<Badge variant="outline" class={STYLES[state].class} {title}>{STYLES[state].text}</Badge>
