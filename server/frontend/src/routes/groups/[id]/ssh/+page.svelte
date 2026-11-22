<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import * as Card from '$shadcn/components/ui/card';
	import { Input } from '$shadcn/components/ui/input';
	import { Button } from '$shadcn/components/ui/button';
	import GroupTabs from '$lib/components/GroupTabs.svelte';
	import BackLink from '$lib/components/BackLink.svelte';
	import OverrideField from '$lib/components/OverrideField.svelte';
	import { api, ApiError } from '$lib/api';
	import { authState } from '$lib/auth.svelte';
	import { parseKeys, relyingOnUnmanagedKeys, sshFormFrom, sshPayload, validateSSH, type SSHForm } from '$lib/sshForm';
	import type { EffectiveSSHSettings, Group, SSHSettings } from '$lib/types';

	const groupId = Number(page.params.id);

	let group = $state<Group | null>(null);
	let form = $state<SSHForm | null>(null);
	// the key list this group inherits while it does not override it (null = file not managed)
	let inheritedKeys = $state<string[] | null>(null);
	let loadError = $state('');
	let saving = $state(false);
	let errors = $state<string[]>([]);
	let saveOk = $state(false);

	async function load() {
		loadError = '';
		try {
			const [g, raw, eff] = await Promise.all([
				api.get<Group>(`/api/groups/${groupId}`),
				api.get<SSHSettings>(`/api/groups/${groupId}/settings/device_ssh`),
				api.get<EffectiveSSHSettings>(`/api/settings/ssh/group/${groupId}`)
			]);
			group = g;
			form = sshFormFrom(raw, eff);
			// the effective list is this group's own while it overrides it; what it
			// would inherit is then unknown here, so treat it as not managed
			inheritedKeys = raw.authorized_keys === null ? eff.authorized_keys : null;
		} catch {
			loadError = 'Failed to load settings - is the controller reachable?';
		}
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!form) return;
		saveOk = false;
		errors = validateSSH(form, inheritedKeys);
		if (errors.length) return;
		saving = true;
		try {
			await api.put(`/api/groups/${groupId}/settings/device_ssh`, sshPayload(form));
			saveOk = true;
			await load();
		} catch (err) {
			errors = [err instanceof ApiError ? err.body.trim() || 'Failed to save settings' : 'Failed to save settings'];
		} finally {
			saving = false;
		}
	}

	const onOff = (b: boolean) => (b ? 'allowed' : 'not allowed');

	onMount(load);
</script>

<svelte:head>
	<title>{group ? `SSH settings - ${group.pretty_name} - OpenWRT Controller` : 'SSH settings - OpenWRT Controller'}</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<BackLink href="/groups" label="Groups" />
	<GroupTabs {groupId} active="ssh" />

	{#if loadError}
		<p class="text-sm text-destructive">{loadError}</p>
	{/if}

	{#if form}
		{@const f = form}
		{@const keyCount = f.authorizedKeys.on ? parseKeys(f.authorizedKeys.value).length : (inheritedKeys?.length ?? 0)}
		<form onsubmit={save} class="flex flex-col gap-6">
			<Card.Root>
				<Card.Header>
					<Card.Title>{group ? `SSH settings - ${group.pretty_name}` : 'SSH settings'}</Card.Title>
					<Card.Description>
						The SSH server (dropbear) of every access point of this group and its sub-groups. A setting is inherited from
						the nearest ancestor group unless you override it here. Saved settings reach a device with Apply on its page.
						The controller itself never uses SSH - a device stays managed whatever is set here.
					</Card.Description>
				</Card.Header>
				<Card.Content class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<OverrideField id="sshon" label="SSH server" bind:on={f.enabled.on} resolved={f.enabled.value ? 'on' : 'off'}>
						<label class="flex h-9 items-center gap-2 text-sm">
							<input id="sshon" type="checkbox" bind:checked={f.enabled.value} />
							Run the SSH server
						</label>
					</OverrideField>

					<OverrideField id="sshport" label="Port" bind:on={f.port.on} resolved={String(f.port.value)}>
						<Input id="sshport" type="number" min="1" max="65535" bind:value={f.port.value} />
					</OverrideField>

					<OverrideField id="sshpw" label="Password logins" bind:on={f.passwordAuth.on} resolved={onOff(f.passwordAuth.value)}>
						<label class="flex h-9 items-center gap-2 text-sm">
							<input id="sshpw" type="checkbox" bind:checked={f.passwordAuth.value} />
							Allow logging in with a password
						</label>
					</OverrideField>

					<OverrideField
						id="sshrootpw"
						label="Root password logins"
						bind:on={f.rootPasswordAuth.on}
						resolved={onOff(f.rootPasswordAuth.value)}
						hint="Only matters while password logins are allowed."
					>
						<label class="flex h-9 items-center gap-2 text-sm">
							<input id="sshrootpw" type="checkbox" bind:checked={f.rootPasswordAuth.value} />
							Allow root to log in with a password
						</label>
					</OverrideField>
				</Card.Content>
			</Card.Root>

			<Card.Root>
				<Card.Header>
					<Card.Title>Authorized keys</Card.Title>
					<Card.Description>
						The public keys that may log in as root (<code>/etc/dropbear/authorized_keys</code>). Dropbear has no switch
						for key logins: they work whenever a key is listed, so an empty list switches them off. While no group sets
						a list, the controller leaves the file on the device as it is.
					</Card.Description>
				</Card.Header>
				<Card.Content class="flex flex-col gap-4">
					<OverrideField
						id="sshkeys"
						label="Keys"
						bind:on={f.authorizedKeys.on}
						resolved={inheritedKeys === null ? 'not managed - the device keeps its own file' : `${inheritedKeys.length} key(s): ${inheritedKeys.map((k) => k.split(' ')[2] ?? k.split(' ')[0]).join(', ') || 'none'}`}
						hint="One public key per line, e.g. ssh-ed25519 AAAA… user@host. Leave it empty to allow no key logins."
					>
						<textarea
							id="sshkeys"
							bind:value={f.authorizedKeys.value}
							rows="6"
							spellcheck="false"
							class="w-full rounded-md border border-input bg-transparent px-3 py-2 font-mono text-xs"
						></textarea>
					</OverrideField>
					{#if relyingOnUnmanagedKeys(f, inheritedKeys)}
						<p class="text-sm text-amber-700 dark:text-amber-400">
							Password logins are off and no key list is set here: only keys already on the device can log in.
						</p>
					{:else if f.enabled.value && !f.passwordAuth.value && keyCount > 0}
						<p class="text-sm text-muted-foreground">Only the {keyCount} listed key(s) can log in.</p>
					{/if}
				</Card.Content>
			</Card.Root>

			{#if errors.length}
				<ul class="list-disc pl-5 text-sm text-destructive">
					{#each errors as e (e)}
						<li>{e}</li>
					{/each}
				</ul>
			{/if}
			{#if saveOk}
				<p class="text-sm text-green-700 dark:text-green-400">Saved. Use Apply on a device to send it.</p>
			{/if}
			<div>
				<Button type="submit" disabled={saving || !authState.canWrite}>{saving ? 'Saving…' : 'Save'}</Button>
			</div>
		</form>
	{/if}
</div>
