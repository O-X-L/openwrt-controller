<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import * as Card from '$shadcn/components/ui/card';
	import * as Alert from '$shadcn/components/ui/alert';
	import { Input } from '$shadcn/components/ui/input';
	import { Label } from '$shadcn/components/ui/label';
	import { Button } from '$shadcn/components/ui/button';
	import { Badge } from '$shadcn/components/ui/badge';
	import { TriangleAlert } from '@lucide/svelte';
	import { api, ApiError } from '$lib/api';
	import { globalSystemSettingsState } from '$lib/globalSystemSettings.svelte';
	import { authState } from '$lib/auth.svelte';
	import SettingsTabs from '$lib/components/SettingsTabs.svelte';
	import SingleSelect from '$lib/components/SingleSelect.svelte';

	const settings = $derived(globalSystemSettingsState.response);

	let loadError = $state('');

	// The repo fields follow the same "blank means fall back to the env var /
	// default" convention as the general tab's endpoint/port: an explicit
	// blank is sent as null so the backend clears any stored override.
	let mirror = $state('');
	let repoUrl = $state('');
	let repoCaFile = $state('');
	let repoSigningPubkey = $state('');

	let saving = $state(false);
	let saveError = $state('');
	let saveOk = $state(false);

	// The mirror dropdown's options come from the backend (single source of
	// truth for which public mirrors exist).
	const mirrorOptions = $derived(
		(settings?.repo_mirror_options ?? ['github', 'codeberg', 'oxl.app']).map((value) => ({ value, label: value }))
	);

	// An internal repository (a configured OWC_REPO_URL - via env var or DB
	// override) supersedes the public mirror entirely, so the mirror dropdown
	// is greyed out while one is set.
	const internalRepoConfigured = $derived(
		Boolean(settings && (settings.repo_url_env_set || (settings.repo_url != null && settings.repo_url.trim() !== '')))
	);

	// The "apk-repository" tab is admin-only; send a non-admin to the API-keys
	// tab (the one every user can access).
	$effect(() => {
		if (authState.user && !authState.isAdmin) {
			goto('/settings/api-keys');
		}
	});

	async function load() {
		loadError = '';
		await globalSystemSettingsState.refresh();
		const current = globalSystemSettingsState.response;
		if (!current) {
			loadError = 'Failed to load settings - is the controller reachable?';
			return;
		}
		// A field the operator already configured via env var is locked
		// read-only below - display its actual (effective) value instead of
		// the raw DB override, same as the general tab.
		mirror = current.repo_mirror_env_set ? current.effective_repo_mirror : (current.repo_mirror ?? current.effective_repo_mirror);
		repoUrl = current.repo_url_env_set ? current.effective_repo_url : (current.repo_url ?? '');
		repoCaFile = current.repo_ca_file_env_set ? current.effective_repo_ca_file : (current.repo_ca_file ?? '');
		repoSigningPubkey = current.repo_signing_pubkey_env_set
			? current.effective_repo_signing_pubkey
			: (current.repo_signing_pubkey ?? '');
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		saveError = '';
		saveOk = false;
		saving = true;
		try {
			const current = globalSystemSettingsState.response;
			const payload: Record<string, unknown> = {};
			// A field locked read-only by its env var is never written back
			// (see the general tab's rationale). The mirror is likewise left
			// untouched while an internal repository URL makes it irrelevant.
			// Everything else is sent as a value, or null when blank (= clear
			// the override and fall back to the env var / public-repository
			// default).
			if (!current?.repo_mirror_env_set && !internalRepoConfigured) {
				payload.repo_mirror = mirror || null;
			}
			if (!current?.repo_url_env_set) {
				payload.repo_url = repoUrl.trim() ? repoUrl.trim() : null;
			}
			if (!current?.repo_ca_file_env_set) {
				payload.repo_ca_file = repoCaFile.trim() ? repoCaFile.trim() : null;
			}
			if (!current?.repo_signing_pubkey_env_set) {
				payload.repo_signing_pubkey = repoSigningPubkey.trim() ? repoSigningPubkey.trim() : null;
			}

			await api.put('/api/settings/global_system', payload);
			saveOk = true;
			await load();
		} catch (err) {
			saveError = err instanceof ApiError ? err.body || 'Failed to save settings' : 'Failed to save settings';
		} finally {
			saving = false;
		}
	}

	onMount(load);
</script>

<svelte:head>
	<title>APK Repository - OpenWRT Controller</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<SettingsTabs active="apk-repository" />

	{#if loadError}
		<p class="text-sm text-destructive">{loadError}</p>
	{/if}

	{#if authState.isAdmin}
		<form onsubmit={save} class="flex flex-col gap-6">
			<Card.Root>
				<Card.Header>
					<Card.Title>Public Repository{internalRepoConfigured ? '' : ' (active)'}</Card.Title>
					<Card.Description>
						Which public apk-repository mirror devices onboard from when no internal repository is
						configured.
					</Card.Description>
				</Card.Header>
				<Card.Content class="flex flex-col gap-4">
					<div class="flex flex-col gap-1.5">
						<Label>
							Repository mirror
							{#if settings?.repo_mirror_env_set}
								<Badge variant="secondary">env var</Badge>
							{/if}
						</Label>
						<SingleSelect
							label="Repository mirror"
							options={mirrorOptions}
							bind:value={mirror}
							disabled={settings?.repo_mirror_env_set || internalRepoConfigured}
						/>
						{#if settings?.repo_mirror_env_set}
							<p class="text-xs text-muted-foreground">
								Set via environmental-variable: <code>OWC_REPO_MIRROR</code>
							</p>
						{:else if internalRepoConfigured}
							<p class="text-xs text-muted-foreground">
								Not used - an internal repository URL is configured.
							</p>
						{:else if settings}
							<p class="text-xs text-muted-foreground">
								Resolved: {settings.effective_repo_mirror}
							</p>
						{/if}
					</div>
				</Card.Content>
			</Card.Root>

			<Card.Root>
				<Card.Header>
					<Card.Title>Internal Repository{internalRepoConfigured ? ' (active)' : ''}</Card.Title>
					<Card.Description>
						Self-host a repository (or point at an external one) instead of the public mirror - only
						needed for offline setups or custom-built packages.
					</Card.Description>
				</Card.Header>
				<Card.Content class="flex flex-col gap-4">
					<Alert.Root
						class="border-amber-500/50 text-amber-700 dark:border-amber-400/60 dark:text-amber-400"
					>
						<TriangleAlert class="size-4" />
						<Alert.Title>Existing devices are not updated!</Alert.Title>
						<Alert.Description class="text-amber-700/90 dark:text-amber-400/90">
							Changing these values only affects newly onboarded devices - the repository configured
							on already-onboarded devices is not changed automatically.
						</Alert.Description>
					</Alert.Root>

					<div class="flex flex-col gap-1.5">
						<Label for="repo-url">
							Repository URL
							{#if settings?.repo_url_env_set}
								<Badge variant="secondary">env var</Badge>
							{/if}
						</Label>
						<Input
							id="repo-url"
							bind:value={repoUrl}
							disabled={settings?.repo_url_env_set}
							placeholder="e.g. https://repo.example.org:8444"
						/>
						{#if settings?.repo_url_env_set}
							<p class="text-xs text-muted-foreground">
								Set via environmental-variable: <code>OWC_REPO_URL</code>
							</p>
						{:else if settings}
							<p class="text-xs text-muted-foreground">
								{#if settings.effective_repo_url}
									Resolved: {settings.effective_repo_url}
								{:else}
									Leave blank to use the public mirror.
								{/if}
							</p>
						{/if}
					</div>

					<div class="flex flex-col gap-1.5">
						<Label for="repo-ca-file">
							Repository CA certificate file
							{#if settings?.repo_ca_file_env_set}
								<Badge variant="secondary">env var</Badge>
							{/if}
						</Label>
						<Input
							id="repo-ca-file"
							bind:value={repoCaFile}
							disabled={settings?.repo_ca_file_env_set}
							placeholder="e.g. /var/local/openwrt-controller/pki/ca.crt"
						/>
						{#if settings?.repo_ca_file_env_set}
							<p class="text-xs text-muted-foreground">
								Set via environmental-variable: <code>OWC_REPO_CA_FILE</code>
							</p>
						{:else if settings}
							<p class="text-xs text-muted-foreground">
								Leave blank to use the controller's own root CA.
							</p>
						{/if}
					</div>

					<div class="flex flex-col gap-1.5">
						<Label for="repo-signing-pubkey">
							Repository signing public key (base64)
							{#if settings?.repo_signing_pubkey_env_set}
								<Badge variant="secondary">env var</Badge>
							{/if}
						</Label>
						<textarea
							id="repo-signing-pubkey"
							bind:value={repoSigningPubkey}
							disabled={settings?.repo_signing_pubkey_env_set}
							placeholder="Leave blank to use the public repository's signing key"
							class="border-input focus-visible:border-ring focus-visible:ring-ring/50 dark:bg-input/30 h-auto min-h-24 w-full min-w-0 rounded-md border bg-transparent px-2.5 py-2 text-sm shadow-xs transition-[color,box-shadow] outline-none placeholder:text-muted-foreground focus-visible:ring-3 disabled:cursor-not-allowed disabled:opacity-50"
						></textarea>
						{#if settings?.repo_signing_pubkey_env_set}
							<p class="text-xs text-muted-foreground">
								Set via environmental-variable: <code>OWC_REPO_SIGNING_PUBKEY</code>
							</p>
						{:else if settings}
							<p class="text-xs text-muted-foreground">
								Only needed for a repository that re-signs its own packages; a plain mirror keeps
								the project key.
							</p>
						{/if}
					</div>

					{#if saveError}
						<p class="text-sm text-destructive">{saveError}</p>
					{/if}
					{#if saveOk}
						<p class="text-sm text-green-700 dark:text-green-400">Saved.</p>
					{/if}
					<div>
						<Button type="submit" disabled={saving}>{saving ? 'Saving…' : 'Save'}</Button>
					</div>
				</Card.Content>
			</Card.Root>
		</form>
	{/if}
</div>
