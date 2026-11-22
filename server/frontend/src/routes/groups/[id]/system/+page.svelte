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
	import { systemFormFrom, systemPayload, validateSystem, type SystemForm } from '$lib/systemForm';
	import { TIME_ZONES, findTimeZone } from '$lib/timezones';
	import type { EffectiveSystemSettings, Group, SystemSettings } from '$lib/types';

	const groupId = Number(page.params.id);
	const CUSTOM = '__custom__';

	let group = $state<Group | null>(null);
	let form = $state<SystemForm | null>(null);
	let loadError = $state('');
	let saving = $state(false);
	let errors = $state<string[]>([]);
	let saveOk = $state(false);

	// the zone select: a known zone's name, or CUSTOM for hand-typed name + POSIX string
	let zoneChoice = $state('');

	function syncZoneChoice() {
		if (!form) return;
		const z = findTimeZone(form.timezone.value.name, form.timezone.value.posix);
		zoneChoice = z ? z.name : CUSTOM;
	}

	function chooseZone() {
		if (!form || zoneChoice === CUSTOM) return;
		const z = TIME_ZONES.find((x) => x.name === zoneChoice);
		if (z) form.timezone.value = { name: z.name, posix: z.posix };
	}

	async function load() {
		loadError = '';
		try {
			const [g, raw, eff] = await Promise.all([
				api.get<Group>(`/api/groups/${groupId}`),
				api.get<SystemSettings>(`/api/groups/${groupId}/settings/device_system`),
				api.get<EffectiveSystemSettings>(`/api/settings/system/group/${groupId}`)
			]);
			group = g;
			form = systemFormFrom(raw, eff);
			syncZoneChoice();
		} catch {
			loadError = 'Failed to load settings - is the controller reachable?';
		}
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!form) return;
		saveOk = false;
		errors = validateSystem(form);
		if (errors.length) return;
		saving = true;
		try {
			await api.put(`/api/groups/${groupId}/settings/device_system`, systemPayload(form));
			saveOk = true;
			await load();
		} catch (err) {
			errors = [err instanceof ApiError ? err.body.trim() || 'Failed to save settings' : 'Failed to save settings'];
		} finally {
			saving = false;
		}
	}

	const yesNo = (b: boolean) => (b ? 'yes' : 'no');
	const selectClass = 'h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm';

	onMount(load);
</script>

<svelte:head>
	<title>{group ? `System settings - ${group.pretty_name} - OpenWRT Controller` : 'System settings - OpenWRT Controller'}</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<BackLink href="/groups" label="Groups" />
	<GroupTabs {groupId} active="system" />

	{#if loadError}
		<p class="text-sm text-destructive">{loadError}</p>
	{/if}

	{#if form}
		{@const f = form}
		{@const eff = {
			zone: f.timezone.value.name,
			servers: f.timeservers.value.split('\n').filter(Boolean).join(', ')
		}}
		<form onsubmit={save} class="flex flex-col gap-6">
			<Card.Root>
				<Card.Header>
					<Card.Title>{group ? `System settings - ${group.pretty_name}` : 'System settings'}</Card.Title>
					<Card.Description>
						Applies to every access point of this group and its sub-groups. A setting is inherited from the nearest
						ancestor group unless you override it here. Saved settings reach a device with Apply on its page.
					</Card.Description>
				</Card.Header>
				<Card.Content class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<OverrideField id="tz" label="Time zone" bind:on={f.timezone.on} resolved={eff.zone}>
						<select id="tz" bind:value={zoneChoice} onchange={chooseZone} class={selectClass}>
							{#each TIME_ZONES as z (z.name)}
								<option value={z.name}>{z.name}</option>
							{/each}
							<option value={CUSTOM}>Other…</option>
						</select>
						{#if zoneChoice === CUSTOM}
							<Input bind:value={f.timezone.value.name} placeholder="Zone name, e.g. Europe/Berlin" aria-label="Time zone name" />
							<Input bind:value={f.timezone.value.posix} placeholder="POSIX string, e.g. CET-1CEST,M3.5.0,M10.5.0/3" aria-label="Time zone POSIX string" />
						{/if}
					</OverrideField>

					<OverrideField id="ntp" label="Time servers" bind:on={f.timeservers.on} resolved={eff.servers || 'none'} hint="One host name per line.">
						<textarea
							id="ntp"
							bind:value={f.timeservers.value}
							rows="4"
							class="w-full rounded-md border border-input bg-transparent px-3 py-2 font-mono text-sm"
						></textarea>
					</OverrideField>

					<OverrideField id="ttylogin" label="Require login on the console" bind:on={f.requireConsoleLogin.on} resolved={yesNo(f.requireConsoleLogin.value)}>
						<label class="flex h-9 items-center gap-2 text-sm">
							<input id="ttylogin" type="checkbox" bind:checked={f.requireConsoleLogin.value} />
							Ask for the root password on the serial console
						</label>
					</OverrideField>
				</Card.Content>
			</Card.Root>

			<Card.Root>
				<Card.Header>
					<Card.Title>Logging</Card.Title>
					<Card.Description>Forward the device's system log to a syslog server, and how much the kernel and cron log.</Card.Description>
				</Card.Header>
				<Card.Content class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<OverrideField id="logfwd" label="Forward the log" bind:on={f.syslogForwarding.on} resolved={yesNo(f.syslogForwarding.value)}>
						<label class="flex h-9 items-center gap-2 text-sm">
							<input id="logfwd" type="checkbox" bind:checked={f.syslogForwarding.value} />
							Send the system log to a syslog server
						</label>
					</OverrideField>

					<OverrideField id="logip" label="Syslog server" bind:on={f.syslogServer.on} resolved={f.syslogServer.value || 'not set'} hint="An IP address or host name.">
						<Input id="logip" bind:value={f.syslogServer.value} placeholder="logs.example.com" />
					</OverrideField>

					<OverrideField id="logport" label="Syslog port" bind:on={f.syslogPort.on} resolved={String(f.syslogPort.value)}>
						<Input id="logport" type="number" min="1" max="65535" bind:value={f.syslogPort.value} />
					</OverrideField>

					<OverrideField id="logproto" label="Syslog protocol" bind:on={f.syslogProtocol.on} resolved={f.syslogProtocol.value.toUpperCase()}>
						<select id="logproto" bind:value={f.syslogProtocol.value} class={selectClass}>
							<option value="udp">UDP</option>
							<option value="tcp">TCP</option>
						</select>
					</OverrideField>

					<OverrideField id="logprefix" label="Message prefix" bind:on={f.syslogPrefix.on} resolved={f.syslogPrefix.value || 'none'}>
						<Input id="logprefix" bind:value={f.syslogPrefix.value} />
					</OverrideField>

					<OverrideField id="logtrailer" label="NUL-terminated TCP messages" bind:on={f.syslogTcpTrailerNull.on} resolved={yesNo(f.syslogTcpTrailerNull.value)} hint="Only for TCP: end each message with a NUL byte instead of a line feed.">
						<label class="flex h-9 items-center gap-2 text-sm">
							<input id="logtrailer" type="checkbox" bind:checked={f.syslogTcpTrailerNull.value} />
							End messages with NUL
						</label>
					</OverrideField>

					<OverrideField id="klog" label="Kernel log level (1-8)" bind:on={f.logLevelKernel.on} resolved={String(f.logLevelKernel.value)} hint="8 logs everything, 1 only emergencies.">
						<Input id="klog" type="number" min="1" max="8" bind:value={f.logLevelKernel.value} />
					</OverrideField>

					<OverrideField id="clog" label="Cron log level (4-9)" bind:on={f.logLevelCron.on} resolved={String(f.logLevelCron.value)}>
						<Input id="clog" type="number" min="4" max="9" bind:value={f.logLevelCron.value} />
					</OverrideField>
				</Card.Content>
			</Card.Root>

			<Card.Root>
				<Card.Header>
					<Card.Title>Advanced</Card.Title>
				</Card.Header>
				<Card.Content class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<OverrideField id="seed" label="Random seed file" bind:on={f.urandomSeedFile.on} resolved={f.urandomSeedFile.value} hint="Where the device saves its random seed. Leave as is unless you know you need it.">
						<Input id="seed" bind:value={f.urandomSeedFile.value} />
					</OverrideField>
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
