<script lang="ts">
	import { Button } from '$shadcn/components/ui/button';
	import { api, ApiError } from '$lib/api';
	import type { Task } from '$lib/types';

	let {
		deviceId,
		disabled = false,
		disabledReason = '',
		highlight = false,
		size = 'sm',
		onApplied
	}: {
		deviceId: number;
		disabled?: boolean;
		// Shown as a tooltip while disabled.
		disabledReason?: string;
		// The device's config is outdated / never applied: make Apply the primary action.
		highlight?: boolean;
		size?: 'xs' | 'sm';
		onApplied?: (task: Task) => void;
	} = $props();

	let applying = $state(false);
	let message = $state('');
	let failed = $state(false);

	async function apply() {
		if (!confirm('Apply the group settings to this device now? A faulty network config is rolled back automatically if the controller becomes unreachable.')) return;
		applying = true;
		message = '';
		failed = false;
		try {
			const task = await api.post<Task>(`/api/devices/${deviceId}/apply_config`);
			if (task.status === 'failed') {
				failed = true;
				message = 'Dispatch failed.';
			} else {
				message = 'Config sent.';
				onApplied?.(task);
			}
		} catch (err) {
			failed = true;
			message = err instanceof ApiError ? err.body.trim() || 'Failed to apply config' : 'Failed to apply config';
		} finally {
			applying = false;
		}
	}
</script>

<div class="inline-flex flex-col items-end gap-1" title={disabled ? disabledReason : undefined}>
	<Button variant={highlight ? 'default' : 'outline'} {size} onclick={apply} disabled={disabled || applying}>
		{applying ? 'Updating Config…' : 'Push Config'}
	</Button>
	{#if message}
		<span class="max-w-64 text-right text-xs {failed ? 'text-destructive' : 'text-green-700 dark:text-green-400'}">{message}</span>
	{/if}
</div>
