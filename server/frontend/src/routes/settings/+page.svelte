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

	const settings = $derived(globalSystemSettingsState.response);

	let loadError = $state('');

	// Blank = "inherit" (fall back to the env var), sent as explicit null. The
	// passphrase is the exception - see clearPassphrase below.
	let endpoint = $state('');
	let port = $state('');

	// Write-only secret: GET never returns it, and left blank it's omitted from
	// the PUT so the stored value is untouched. Only a non-blank value or
	// ticking clearPassphrase changes it.
	let passphrase = $state('');
	let clearPassphrase = $state(false);

	let saving = $state(false);
	let saveError = $state('');
	let saveOk = $state(false);

	// "general" is admin-only; send non-admins to the API-keys tab.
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
		// Env-var-configured fields are locked read-only; show the effective
		// value. The env var always wins over a DB override here (the reverse of
		// other settings kinds), so the effective value is the env var's own.
		endpoint = current.device_controller_endpoint_env_set
			? current.effective_device_controller_endpoint
			: (current.device_controller_endpoint ?? '');
		port = current.device_controller_port_env_set
			? String(current.effective_device_controller_port)
			: (current.device_controller_port != null ? String(current.device_controller_port) : '');
		passphrase = '';
		clearPassphrase = false;
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		saveError = '';
		saveOk = false;
		saving = true;
		try {
			const current = globalSystemSettingsState.response;
			const payload: Record<string, unknown> = {};
			// Env-var-locked fields are never written back: a DB override wouldn't
			// take effect (env var wins) but would go stale and revive if the env
			// var were later removed.
			if (!current?.device_controller_endpoint_env_set) {
				payload.device_controller_endpoint = endpoint.trim() ? endpoint.trim() : null;
			}
			if (!current?.device_controller_port_env_set) {
				payload.device_controller_port = port.trim() ? Number(port.trim()) : null;
			}
			if (!current?.device_onboarding_passphrase_env_set) {
				if (clearPassphrase) {
					payload.device_onboarding_passphrase = null;
				} else if (passphrase.trim()) {
					payload.device_onboarding_passphrase = passphrase.trim();
				}
				// else: key stays absent from payload entirely - see comment above.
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
	<title>General settings - OpenWRT Controller</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<SettingsTabs active="general" />

	{#if loadError}
		<p class="text-sm text-destructive">{loadError}</p>
	{/if}

	{#if authState.isAdmin}
		<Card.Root>
			<Card.Header>
				<Card.Title>System settings</Card.Title>
				<Card.Description>
					Controller-wide settings used to build every new device's onboarding command - there's no
					per-group override for these (see Vision.md's onboarding flow).
				</Card.Description>
			</Card.Header>
			<Card.Content class="flex flex-col gap-4">
				<Alert.Root
					class="border-amber-500/50 text-amber-700 dark:border-amber-400/60 dark:text-amber-400"
				>
					<TriangleAlert class="size-4" />
					<Alert.Title>Already-onboarded devices are not updated!</Alert.Title>
					<Alert.Description class="text-amber-700/90 dark:text-amber-400/90">
						You have to re-enroll all devices manually to apply changes to controller-endpoint or -port!
					</Alert.Description>
				</Alert.Root>

				{#if settings?.onboarding_blocked}
					<Alert.Root variant="destructive">
						<TriangleAlert class="size-4" />
						<Alert.Title>Device onboarding is currently blocked</Alert.Title>
						<Alert.Description>
							{#if !settings.effective_device_controller_endpoint}
								<p>Device controller endpoint is not set.</p>
							{/if}
							{#if !settings.device_onboarding_passphrase_set}
								<p>Device onboarding passphrase is not set.</p>
							{/if}
						</Alert.Description>
					</Alert.Root>
				{/if}

				<form onsubmit={save} class="flex flex-col gap-4">
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
						<div class="flex flex-col gap-1.5">
							<Label for="endpoint">
								Device controller endpoint
								{#if settings?.device_controller_endpoint_env_set}
									<Badge variant="secondary">env var</Badge>
								{:else if settings && !settings.effective_device_controller_endpoint}
									<TriangleAlert
										class="size-3.5 text-amber-600 dark:text-amber-400"
										aria-label="Required - blocks device onboarding until set"
									/>
								{/if}
							</Label>
							<Input
								id="endpoint"
								bind:value={endpoint}
								disabled={settings?.device_controller_endpoint_env_set}
								placeholder="e.g. controller.example.org"
							/>
							{#if settings?.device_controller_endpoint_env_set}
								<p class="text-xs text-muted-foreground">
									Set via environmental-variable: <code>OWC_DEVICE_CONTROLLER_ENDPOINT</code>
								</p>
							{:else if settings}
								<p class="text-xs text-muted-foreground">
									Resolved: {settings.effective_device_controller_endpoint || '(not set)'}
								</p>
							{/if}
						</div>
						<div class="flex flex-col gap-1.5">
							<Label for="port">
								Device controller port
								{#if settings?.device_controller_port_env_set}
									<Badge variant="secondary">env var</Badge>
								{/if}
							</Label>
							<Input
								id="port"
								type="number"
								bind:value={port}
								disabled={settings?.device_controller_port_env_set}
								placeholder="8883"
							/>
							{#if settings?.device_controller_port_env_set}
								<p class="text-xs text-muted-foreground">
									Set via environmental-variable: <code>OWC_DEVICE_CONTROLLER_PORT</code>
								</p>
							{:else if settings}
								<p class="text-xs text-muted-foreground">
									Resolved: {settings.effective_device_controller_port}
								</p>
							{/if}
						</div>
					</div>

					<div class="flex flex-col gap-1.5">
						<Label for="passphrase">
							Device onboarding passphrase
							{#if settings?.device_onboarding_passphrase_env_set}
								<Badge variant="secondary">env var</Badge>
							{:else if settings && !settings.device_onboarding_passphrase_set}
								<TriangleAlert
									class="size-3.5 text-amber-600 dark:text-amber-400"
									aria-label="Required - blocks device onboarding until set"
								/>
							{/if}
						</Label>
						<Input
							id="passphrase"
							type="password"
							autocomplete="new-password"
							bind:value={passphrase}
							disabled={settings?.device_onboarding_passphrase_env_set || clearPassphrase}
							placeholder={settings?.device_onboarding_passphrase_env_set
								? 'Set via environmental-variable'
								: settings?.device_onboarding_passphrase_set
									? 'Already set - leave blank to keep unchanged'
									: 'Not set'}
						/>
						{#if !settings?.device_onboarding_passphrase_env_set}
							<label class="flex items-center gap-1.5 text-xs text-muted-foreground">
								<input type="checkbox" bind:checked={clearPassphrase} class="size-3.5" />
								Clear the stored passphrase (fallback to the environmental-variable)
							</label>
						{/if}
						<p class="text-xs text-muted-foreground">
							{#if settings?.device_onboarding_passphrase_env_set}
								Set via environmental-variable: <code>OWC_DEVICE_ONBOARDING_PASSPHRASE</code>
							{:else if settings}
								Encrypts every onboarding command's config blob - never shown once set.
							{/if}
						</p>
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
				</form>
			</Card.Content>
		</Card.Root>
	{/if}
</div>
