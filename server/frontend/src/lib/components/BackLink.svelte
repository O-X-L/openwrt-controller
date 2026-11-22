<script lang="ts">
	import { ArrowLeft } from '@lucide/svelte';

	let { href, label }: { href: string; label: string } = $props();
</script>

<a
	{href}
	class="-ml-2 inline-flex w-fit items-center gap-2 rounded-md px-3 py-1.5 text-sm font-medium text-foreground hover:bg-muted"
>
	<ArrowLeft class="size-5" aria-hidden="true" />
	{label}
</a>
