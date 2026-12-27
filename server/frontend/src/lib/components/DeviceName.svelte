<script lang="ts">
	import * as Dialog from '$shadcn/components/ui/dialog';
	import { Button } from '$shadcn/components/ui/button';
	import { Input } from '$shadcn/components/ui/input';
	import { Label } from '$shadcn/components/ui/label';
	import { api, ApiError } from '$lib/api';
	import type { Device } from '$lib/types';

	const MAX_LENGTH = 255; // the server's limit

	let { device, onSaved }: { device: Device; onSaved?: (d: Device) => void } = $props();

	let open = $state(false);
	let draft = $state('');
	let saving = $state(false);
	let error = $state('');

	function startRename() {
		draft = device.name;
		error = '';
		open = true;
	}

	const dirty = $derived(draft.trim() !== '' && draft.trim() !== device.name);

	async function save() {
		saving = true;
		error = '';
		try {
			const d = await api.put<Device>(`/api/devices/${device.id}/name`, { name: draft.trim() });
			open = false;
			onSaved?.(d);
		} catch (err) {
			error = err instanceof ApiError ? err.body.trim() || 'Failed to rename the device' : 'Failed to rename the device';
		} finally {
			saving = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Trigger>
		{#snippet child({ props })}
			<Button {...props} variant="outline" size="sm" onclick={startRename}>Rename Device</Button>
		{/snippet}
	</Dialog.Trigger>
	<Dialog.Content class="sm:max-w-sm">
		<Dialog.Header>
			<Dialog.Title>Rename device</Dialog.Title>
			<Dialog.Description>This is the label shown in the device list.</Dialog.Description>
		</Dialog.Header>
		<form
			class="flex flex-col gap-2"
			onsubmit={(e) => {
				e.preventDefault();
				if (dirty && !saving) save();
			}}
		>
			<div class="flex flex-col gap-1.5">
				<Label for="device-name">Name</Label>
				<Input id="device-name" bind:value={draft} maxlength={MAX_LENGTH} autocomplete="off" />
			</div>
			{#if error}
				<p class="text-xs text-destructive">{error}</p>
			{/if}
			<Dialog.Footer>
				<Dialog.Close>
					{#snippet child({ props })}
						<Button {...props} variant="outline" disabled={saving}>Cancel</Button>
					{/snippet}
				</Dialog.Close>
				<Button id="device-name-save" type="submit" disabled={!dirty || saving}>{saving ? 'Saving…' : 'Save'}</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
