<script lang="ts">
	import { Button } from '$shadcn/components/ui/button';
	import { Badge } from '$shadcn/components/ui/badge';
	import { api, ApiError } from '$lib/api';
	import type { Device, FirmwareImage, Task } from '$lib/types';

	let {
		device,
		disabled = false,
		disabledReason = '',
		size = 'sm',
		onUpgraded
	}: {
		device: Device;
		disabled?: boolean;
		disabledReason?: string;
		size?: 'xs' | 'sm';
		onUpgraded?: (task: Task) => void;
	} = $props();

	let open = $state(false);
	let loading = $state(false);
	let images = $state<FirmwareImage[]>([]);
	let error = $state('');
	let sending = $state(false);
	let root: HTMLDivElement | undefined = $state();
	let popupTop = $state(0);
	let popupRight = $state(0);

	const tooltip = $derived(
		disabled
			? disabledReason
			: `Firmware upgrade - current: ${device.firmware_version ?? 'unknown'}${device.firmware_status ? ` (${device.firmware_status})` : ''}`
	);

	async function toggle() {
		if (open) {
			open = false;
			return;
		}
		error = '';
		loading = true;
		open = true;
		// Position the popup in fixed coordinates so the device table's
		// overflow-x-auto container doesn't clip it (absolute positioning would).
		const rect = root?.getBoundingClientRect();
		popupTop = rect ? rect.bottom + 4 : 0;
		popupRight = rect ? window.innerWidth - rect.right : 0;
		try {
			const res = await api.get<{ latest_stable: string; images: FirmwareImage[] }>(
				`/api/firmware-images/available/${encodeURIComponent(device.model ?? '')}`
			);
			images = res.images;
		} catch {
			error = 'Failed to load available images.';
		} finally {
			loading = false;
		}
	}

	async function upgrade(img: FirmwareImage) {
		if (
			!confirm(
				`Upgrade ${device.name} to firmware ${img.version}?\n\nA firmware upgrade can take up to 20min depending on your hardware and connection. DO NOT REBOOT OR POWEROFF the device while the upgrade is active!\n\nWhen performing upgrades to new major versions - make sure to read the official OpenWRT-documentation first (the general one and for this specific hardware-model)!\n\nThe device will reboot and reconnect once done.`
			)
		)
			return;
		open = false;
		sending = true;
		error = '';
		try {
			const task = await api.post<Task>(`/api/devices/${device.id}/upgrade`, { image_id: img.id });
			if (task.status === 'failed') {
				error = 'Dispatch failed.';
			} else {
				onUpgraded?.(task);
			}
		} catch (err) {
			error = err instanceof ApiError ? err.body.trim() || 'Failed to dispatch upgrade' : 'Failed to dispatch upgrade';
		} finally {
			sending = false;
		}
	}

	function onWindowClick(e: MouseEvent) {
		if (open && root && !root.contains(e.target as Node)) open = false;
	}

	function onKeydown(e: KeyboardEvent) {
		if (e.key === 'Escape') open = false;
	}

	function onWindowScroll() {
		if (open) open = false;
	}
</script>

<svelte:window onclick={onWindowClick} onkeydown={onKeydown} onscroll={onWindowScroll} onresize={onWindowScroll} />

<div class="relative" bind:this={root} title={tooltip}>
	<Button variant="outline" {size} onclick={toggle} disabled={disabled || sending}>
		{sending ? 'Sending…' : 'FW Upgrade'}
	</Button>
	{#if open}
		<div
			class="fixed z-20 flex max-h-64 min-w-64 flex-col gap-0.5 overflow-auto rounded-md border border-border bg-popover p-1 text-popover-foreground shadow-md"
			style="top: {popupTop}px; right: {popupRight}px"
		>
			{#if loading}
				<span class="px-1 text-xs text-muted-foreground">Loading…</span>
			{:else if error}
				<span class="px-1 text-xs text-destructive">{error}</span>
			{:else if images.length === 0}
				<span class="px-1 text-xs text-muted-foreground">
					No cached image for this model - add one under <a class="underline" href="/firmware">Firmware</a>.
				</span>
			{:else}
				{#each images as img (img.id)}
					<button
						type="button"
						class="flex cursor-pointer items-center justify-between gap-2 rounded px-2 py-1.5 text-left text-sm hover:bg-muted"
						onclick={() => upgrade(img)}
					>
						<span class="font-mono text-xs">{img.version}</span>
						<Badge variant="outline">{img.source}</Badge>
					</button>
				{/each}
			{/if}
		</div>
	{/if}
	{#if error}
		<span class="absolute -bottom-5 right-0 max-w-64 text-right text-xs text-destructive">{error}</span>
	{/if}
</div>
