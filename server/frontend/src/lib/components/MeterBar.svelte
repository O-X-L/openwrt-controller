<script lang="ts">
	import { severity } from '$lib/groupDevices';

	let { percent, label }: { percent: number; label: string } = $props();

	const level = $derived(severity(percent));
	const width = $derived(Math.max(0, Math.min(percent, 100)));
</script>

<!-- The fill carries severity (accent -> warning -> critical); the track is the same colour, lightened. The value is always printed beside it. -->
<div
	class="meter {level}"
	role="meter"
	aria-label={label}
	aria-valuemin="0"
	aria-valuemax="100"
	aria-valuenow={Math.round(percent)}
>
	<div class="fill" style="width: {width}%"></div>
</div>

<style>
	.meter {
		--c: var(--meter-accent, #2a78d6);
		width: 4rem;
		height: 6px;
		border-radius: 3px;
		overflow: hidden;
		background: color-mix(in oklab, var(--c) 22%, transparent);
	}
	:global(.dark) .meter {
		--meter-accent: #3987e5;
	}
	/* the reserved status colours (same in both modes) */
	.meter.warning {
		--c: #fab219;
	}
	.meter.critical {
		--c: #d03b3b;
	}
	.fill {
		height: 100%;
		border-radius: 3px;
		background: var(--c);
	}
</style>
