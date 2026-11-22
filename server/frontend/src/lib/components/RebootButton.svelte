<script lang="ts">
	import { Button } from '$shadcn/components/ui/button';
	import { api, ApiError } from '$lib/api';
	import { rebootVerdict, type RebootVerdict } from '$lib/device';
	import type { Device, Task } from '$lib/types';

	let {
		device,
		disabled = false,
		disabledReason = '',
		onRebooted
	}: {
		device: Device;
		disabled?: boolean;
		// Shown as a tooltip while disabled.
		disabledReason?: string;
		onRebooted?: (task: Task) => void;
	} = $props();

	let sending = $state(false);
	let requestedAt = $state<number | null>(null);
	let error = $state('');

	// Judged from the device's uptime in its heartbeats (polled by the page).
	const verdict = $derived<RebootVerdict | null>(requestedAt === null ? null : rebootVerdict(requestedAt, device));

	async function reboot() {
		if (!confirm('Reboot this device now? It will be unreachable until it has started again.')) return;
		sending = true;
		error = '';
		requestedAt = null;
		try {
			const task = await api.post<Task>(`/api/devices/${device.id}/reboot`);
			if (task.status === 'failed') {
				error = 'Dispatch failed.';
			} else {
				requestedAt = Date.now();
				onRebooted?.(task);
			}
		} catch (err) {
			error = err instanceof ApiError ? err.body.trim() || 'Failed to reboot' : 'Failed to reboot';
		} finally {
			sending = false;
		}
	}
</script>

<div class="inline-flex flex-col items-end gap-1" title={disabled ? disabledReason : undefined}>
	<Button variant="outline" size="sm" onclick={reboot} disabled={disabled || sending}>
		{sending ? 'Sending…' : 'Reboot'}
	</Button>
	{#if error}
		<span class="max-w-64 text-right text-xs text-destructive">{error}</span>
	{:else if verdict === 'pending'}
		<span class="max-w-64 text-right text-xs text-muted-foreground">Reboot sent - waiting…</span>
	{:else if verdict === 'confirmed'}
		<span class="max-w-64 text-right text-xs text-green-700 dark:text-green-400">Reboot succeeded.</span>
	{:else if verdict === 'not_rebooted'}
		<span class="max-w-64 text-right text-xs text-destructive">Reboot failed.</span>
	{/if}
</div>
