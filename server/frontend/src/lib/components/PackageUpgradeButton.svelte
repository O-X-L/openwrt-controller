<script lang="ts">
	import { Button } from '$shadcn/components/ui/button';
	import { api, ApiError } from '$lib/api';
	import type { Device, Task } from '$lib/types';

	let {
		device,
		package: pkg,
		label,
		confirmText,
		disabled = false,
		disabledReason = '',
		size = 'sm',
		onUpgraded
	}: {
		device: Device;
		package: string;
		label: string;
		confirmText: string;
		disabled?: boolean;
		disabledReason?: string;
		size?: 'xs' | 'sm';
		onUpgraded?: (task: Task) => void;
	} = $props();

	let sending = $state(false);
	let error = $state('');

	async function upgrade() {
		if (!confirm(confirmText)) return;
		sending = true;
		error = '';
		try {
			const task = await api.post<Task>(`/api/devices/${device.id}/package_upgrade`, { package: pkg });
			if (task.status === 'failed') {
				error = 'Dispatch failed.';
			} else {
				onUpgraded?.(task);
			}
		} catch (err) {
			error = err instanceof ApiError ? err.body.trim() || 'Failed to dispatch package upgrade' : 'Failed to dispatch package upgrade';
		} finally {
			sending = false;
		}
	}
</script>

<div class="inline-flex flex-col items-end gap-1" title={disabled ? disabledReason : undefined}>
	<Button variant="outline" {size} onclick={upgrade} disabled={disabled || sending}>
		{sending ? 'Sending…' : label}
	</Button>
	{#if error}
		<span class="max-w-64 text-right text-xs text-destructive">{error}</span>
	{/if}
</div>
