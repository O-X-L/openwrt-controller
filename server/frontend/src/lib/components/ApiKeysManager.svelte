<script lang="ts">
	import { onMount } from 'svelte';
	import * as Table from '$shadcn/components/ui/table';
	import { Button } from '$shadcn/components/ui/button';
	import { Input } from '$shadcn/components/ui/input';
	import { Label } from '$shadcn/components/ui/label';
	import { api, ApiError } from '$lib/api';
	import { formatDateTime } from '$lib/format';
	import CopyText from '$lib/components/CopyText.svelte';
	import type { APIToken } from '$lib/types';

	let tokens = $state<APIToken[]>([]);
	let error = $state('');
	let newLabel = $state('');
	let creating = $state(false);
	// The raw token is returned exactly once, on creation - shown here until
	// the user copies it, never persisted client-side.
	let freshToken = $state('');

	async function load() {
		try {
			tokens = await api.get<APIToken[]>('/a/token');
			error = '';
		} catch {
			error = 'Failed to load API keys';
		}
	}

	async function createToken() {
		error = '';
		freshToken = '';
		creating = true;
		try {
			const resp = await api.post<APIToken & { token: string }>('/a/token', { label: newLabel.trim() });
			newLabel = '';
			freshToken = resp.token;
			await load();
		} catch (err) {
			error = err instanceof ApiError ? err.body || 'Failed to create API key' : 'Failed to create API key';
		} finally {
			creating = false;
		}
	}

	async function revoke(tok: APIToken) {
		if (!confirm(`Revoke API key "${tok.label}"?`)) return;
		error = '';
		try {
			await api.delete(`/a/token/${tok.id}`);
			await load();
		} catch (err) {
			error = err instanceof ApiError ? err.body || 'Failed to revoke API key' : 'Failed to revoke API key';
		}
	}

	onMount(load);
</script>

<div class="flex flex-col gap-4">
	{#if freshToken}
		<div class="rounded-md border border-amber-500/50 bg-amber-500/10 p-3">
			<p class="text-sm font-medium text-amber-700 dark:text-amber-400">
				Click the key to copy it - it won't be shown again.
			</p>
			<CopyText value={freshToken}>
				<code class="break-all font-mono text-xs">{freshToken}</code>
			</CopyText>
		</div>
	{/if}

	<div class="flex flex-col gap-1.5">
		<Label for="key-label">New API key</Label>
		<div class="flex gap-2">
			<Input id="key-label" bind:value={newLabel} placeholder="e.g. CI runner" />
			<Button onclick={createToken} disabled={creating || !newLabel.trim()}>Create</Button>
		</div>
		<p class="text-xs text-muted-foreground">
			An API key authenticates scripts/CI against the API as an
			<code>Authorization: Bearer &lt;key&gt;</code> header, with your role.
		</p>
	</div>

	{#if error}
		<p class="text-sm text-destructive">{error}</p>
	{/if}

	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>Label</Table.Head>
				<Table.Head>Created</Table.Head>
				<Table.Head>Last used</Table.Head>
				<Table.Head class="text-right">Actions</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each tokens as tok (tok.id)}
				<Table.Row>
					<Table.Cell>{tok.label}</Table.Cell>
					<Table.Cell class="text-xs text-muted-foreground">{formatDateTime(tok.created_at)}</Table.Cell>
					<Table.Cell class="text-xs text-muted-foreground">
						{tok.last_used_at ? formatDateTime(tok.last_used_at) : '-'}
					</Table.Cell>
					<Table.Cell class="text-right">
						<Button variant="destructive" size="sm" onclick={() => revoke(tok)}>Revoke</Button>
					</Table.Cell>
				</Table.Row>
			{:else}
				<Table.Row>
					<Table.Cell colspan={4} class="text-center text-muted-foreground">
						No API keys yet.
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>
