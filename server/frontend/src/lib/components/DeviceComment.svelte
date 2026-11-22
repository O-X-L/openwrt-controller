<script lang="ts">
	import * as Card from '$shadcn/components/ui/card';
	import { Button } from '$shadcn/components/ui/button';
	import { api, ApiError } from '$lib/api';
	import type { Device } from '$lib/types';

	const MAX_LENGTH = 4000; // the server's limit

	let { deviceId, value, onSaved }: { deviceId: number; value: string; onSaved?: (d: Device) => void } = $props();

	// The page re-reads the device every second: what is being typed must not be overwritten, so the
	// draft only follows the server's value while it has not been edited.
	let draft = $state('');
	let baseline = $state<string | null>(null);
	let saving = $state(false);
	let error = $state('');
	let saved = $state(false);

	$effect(() => {
		if (baseline === null || draft === baseline) {
			draft = value;
		}
		baseline = value;
	});

	const dirty = $derived(draft !== value);

	async function save() {
		saving = true;
		error = '';
		saved = false;
		try {
			const d = await api.put<Device>(`/api/devices/${deviceId}/comment`, { comment: draft });
			saved = true;
			onSaved?.(d);
		} catch (err) {
			error = err instanceof ApiError ? err.body.trim() || 'Failed to save the comment' : 'Failed to save the comment';
		} finally {
			saving = false;
		}
	}
</script>

<Card.Root>
	<Card.Header>
		<Card.Title>Comment</Card.Title>
		<Card.Description>Free text about this device - location, owner, anything worth remembering.</Card.Description>
	</Card.Header>
	<Card.Content class="flex flex-col gap-2">
		<textarea
			bind:value={draft}
			oninput={() => (saved = false)}
			rows="4"
			maxlength={MAX_LENGTH}
			aria-label="Device comment"
			class="w-full rounded-md border border-input bg-transparent px-3 py-2 text-sm"
		></textarea>
		<div class="flex items-center gap-3">
			<Button size="sm" onclick={save} disabled={!dirty || saving}>{saving ? 'Saving…' : 'Save'}</Button>
			{#if dirty && !saving}
				<Button size="sm" variant="ghost" onclick={() => (draft = value)}>Discard</Button>
			{/if}
			{#if error}
				<span class="text-xs text-destructive">{error}</span>
			{:else if saved && !dirty}
				<span class="text-xs text-green-700 dark:text-green-400">Saved.</span>
			{/if}
			<span class="ml-auto text-xs text-muted-foreground">{draft.length} / {MAX_LENGTH}</span>
		</div>
	</Card.Content>
</Card.Root>
