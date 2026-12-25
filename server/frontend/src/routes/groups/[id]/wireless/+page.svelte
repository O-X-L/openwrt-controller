<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import * as Card from '$shadcn/components/ui/card';
	import { Input } from '$shadcn/components/ui/input';
	import { Label } from '$shadcn/components/ui/label';
	import { Button } from '$shadcn/components/ui/button';
	import GroupTabs from '$lib/components/GroupTabs.svelte';
	import BackLink from '$lib/components/BackLink.svelte';
	import OverrideField from '$lib/components/OverrideField.svelte';
	import SingleSelect from '$lib/components/SingleSelect.svelte';
	import { api, ApiError } from '$lib/api';
	import { authState } from '$lib/auth.svelte';
	import {
		BANDS,
		BAND_LABELS,
		ENCRYPTIONS,
		HT_MODES,
		CHANNEL_RANGE,
		newWifi,
		validateWireless,
		countryCodeMissing,
		usteerActive,
		USTEER_FIELDS,
		wirelessFormFrom,
		wirelessPayload,
		type WirelessForm,
		type WifiForm
	} from '$lib/wirelessForm';
	import type { EffectiveNetworkSettings, EffectiveWirelessSettings, Group, VLAN, WirelessSettings } from '$lib/types';

	const groupId = Number(page.params.id);

	let group = $state<Group | null>(null);
	let form = $state<WirelessForm | null>(null);
	let vlans = $state<VLAN[]>([]);
	let loadError = $state('');
	let saving = $state(false);
	let errors = $state<string[]>([]);
	let saveOk = $state(false);
	let shownKeys = $state<Record<string, boolean>>({});

	async function load() {
		loadError = '';
		try {
			const [g, raw, eff, net] = await Promise.all([
				api.get<Group>(`/api/groups/${groupId}`),
				api.get<WirelessSettings>(`/api/groups/${groupId}/settings/device_wireless`),
				api.get<EffectiveWirelessSettings>(`/api/settings/wireless/group/${groupId}`),
				api.get<EffectiveNetworkSettings>(`/api/settings/network/group/${groupId}`)
			]);
			group = g;
			vlans = net.vlans;
			form = wirelessFormFrom(raw, eff);
			// the global group has nothing to inherit from: its country code is always set here
			if (g.parent_id === null) form.countryCode.on = true;
		} catch {
			loadError = 'Failed to load settings - is the controller reachable?';
		}
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!form) return;
		saveOk = false;
		errors = validateWireless(
			form,
			vlans.map((v) => v.uid),
			{ isGlobal: isGlobal }
		);
		if (errors.length) return;
		saving = true;
		try {
			await api.put(`/api/groups/${groupId}/settings/device_wireless`, wirelessPayload(form));
			saveOk = true;
			await load();
		} catch (err) {
			errors = [err instanceof ApiError ? err.body.trim() || 'Failed to save settings' : 'Failed to save settings'];
		} finally {
			saving = false;
		}
	}

	function addWifi() {
		form?.wifis.push(newWifi());
	}

	function removeWifi(i: number) {
		form?.wifis.splice(i, 1);
	}

	const isGlobal = $derived(group?.parent_id === null);
	const yesNo = (b: boolean) => (b ? 'yes' : 'no');
	const vlanLabel = (v: VLAN) => (v.name ? `${v.name} (VLAN ${v.vid})` : `VLAN ${v.vid}`);
	const macFilterOptions = [
		{ value: 'disable', label: 'Off' },
		{ value: 'allow', label: 'Only allow the listed devices' },
		{ value: 'deny', label: 'Block the listed devices' }
	];
	const networkValue = (w: WifiForm) => (w.untagged ? '' : w.vlanUid || '__none__');
	const networkOptions = (w: WifiForm): { value: string; label: string; disabled?: boolean }[] => {
		const opts: { value: string; label: string; disabled?: boolean }[] = [
			{ value: '', label: 'Untagged (no VLAN)' },
			...vlans.map((v) => ({ value: v.uid, label: vlanLabel(v) }))
		];
		if (!w.untagged && !vlans.some((v) => v.uid === w.vlanUid)) {
			opts.push({ value: '__none__', label: 'Pick a VLAN…', disabled: true });
		}
		return opts;
	};
	const setNetwork = (w: WifiForm, v: string) => {
		w.untagged = v === '';
		w.vlanUid = v === '' || v === '__none__' ? '' : v;
	};
	const setMacFilter = (w: WifiForm, v: string) => {
		w.macFilterType = v === 'allow' || v === 'deny' ? v : 'disable';
	};

	onMount(load);
</script>

<svelte:head>
	<title>{group ? `Wireless settings - ${group.pretty_name} - OpenWRT Controller` : 'Wireless settings - OpenWRT Controller'}</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<BackLink href="/groups" label="Groups" />
	<GroupTabs {groupId} active="wireless" />

	{#if loadError}
		<p class="text-sm text-destructive">{loadError}</p>
	{/if}

	{#if form}
		{@const f = form}
		<form onsubmit={save} class="flex flex-col gap-6">
			{#if countryCodeMissing(f)}
				<div role="alert" class="rounded-md border border-destructive/50 bg-destructive/10 px-4 py-3 text-sm text-destructive">
					<strong>No Wi-Fi country code is set.</strong>
					{#if isGlobal}
						The global group needs one - every other group inherits it. Set it below; until then no Wi-Fi network can be
						applied to any device.
					{:else}
						Neither this group nor a group above it sets one, so no Wi-Fi network can be applied to its devices. Set it
						here, or once in the global group.
					{/if}
				</div>
			{/if}
			<Card.Root>
				<Card.Header>
					<Card.Title>{group ? `Wireless settings - ${group.pretty_name}` : 'Wireless settings'}</Card.Title>
					<Card.Description>
						Applies to every access point of this group and its sub-groups. A radio setting is inherited from the
						nearest ancestor group unless you override it here. Saved settings reach a device with Apply on its page.
					</Card.Description>
				</Card.Header>
				<Card.Content class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<OverrideField id="country" label="Country code" bind:on={f.countryCode.on} locked={isGlobal} resolved={f.countryCode.value || 'not set'} hint="Two capital letters (DE, AT, US …). It sets the allowed channels and transmit power, and is required for any Wi-Fi network.">
						<Input id="country" bind:value={f.countryCode.value} maxlength={2} placeholder="DE" class="w-24 uppercase" />
					</OverrideField>
					<OverrideField id="wlog" label="Wi-Fi log level (0-4)" bind:on={f.logLevel.on} resolved={String(f.logLevel.value)}>
						<Input id="wlog" type="number" min="0" max="4" bind:value={f.logLevel.value} class="w-24" />
					</OverrideField>
				</Card.Content>
			</Card.Root>

			{#each BANDS as band (band)}
				{@const b = f.bands[band]}
				{@const [minCh, maxCh] = CHANNEL_RANGE[band]}
				<Card.Root>
					<Card.Header>
						<Card.Title>{BAND_LABELS[band]} radio</Card.Title>
						<Card.Description>Only applies to access points that have a {BAND_LABELS[band]} radio.</Card.Description>
					</Card.Header>
					<Card.Content class="grid grid-cols-1 gap-4 sm:grid-cols-3">
						<OverrideField id="dis-{band}" label="Radio" bind:on={b.disabled.on} resolved={b.disabled.value ? 'switched off' : 'switched on'}>
							<label class="flex h-9 items-center gap-2 text-sm">
								<input id="dis-{band}" type="checkbox" bind:checked={b.disabled.value} />
								Switch this radio off
							</label>
						</OverrideField>
						<OverrideField id="ht-{band}" label="Channel width" bind:on={b.htMode.on} resolved={b.htMode.value || 'device default'}>
							<SingleSelect
								label="Channel width"
								options={HT_MODES[band].map((m) => ({ value: m, label: m || 'Device default' }))}
								bind:value={b.htMode.value}
							/>
						</OverrideField>
						<OverrideField id="ch-{band}" label="Channels" bind:on={b.channels.on} resolved={b.channels.value || 'automatic'} hint="Channels to choose from, {minCh}-{maxCh}, e.g. 1, 6, 11. Empty = automatic.">
							<Input id="ch-{band}" bind:value={b.channels.value} placeholder="automatic" />
						</OverrideField>
					</Card.Content>
				</Card.Root>
			{/each}

			<Card.Root>
				<Card.Header>
					<Card.Title>Roaming (Usteer)</Card.Title>
					<Card.Description>
						Usteer helps clients move between the access points of this network: it balances their load, moves capable
						clients from 2.4 to 5 GHz and roams clients that hear another access point much better. Which networks take part
						is set per network below. The <code>usteer</code> package is installed on a device automatically when a config that uses
						Usteer is applied - the device needs internet access to its package feeds for that; without it the apply fails
						and is rolled back.
					</Card.Description>
				</Card.Header>
				<Card.Content class="flex flex-col gap-4">
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
						<OverrideField id="usteer" label="Usteer" bind:on={f.usteerEnabled.on} resolved={yesNo(f.usteerEnabled.value)}>
							<label class="flex h-9 items-center gap-2 text-sm">
								<input id="usteer" type="checkbox" bind:checked={f.usteerEnabled.value} />
								Steer clients between the access points
							</label>
						</OverrideField>
						<div class="flex items-end pb-2 text-sm">
							{#if usteerActive(f)}
								<span class="text-green-700 dark:text-green-400">Usteer is on for the networks marked below.</span>
							{:else if f.usteerEnabled.value}
								<span class="text-amber-700 dark:text-amber-400">Enabled, but no network takes part - Usteer stays off.</span>
							{:else}
								<span class="text-muted-foreground">Usteer is off.</span>
							{/if}
						</div>
					</div>
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
						{#each USTEER_FIELDS as u (u.key)}
							<OverrideField
								id="usteer-{u.key}"
								label={u.label}
								bind:on={f.usteer[u.key].on}
								resolved={String(f.usteer[u.key].value)}
								hint={u.hint}
							>
								<Input id="usteer-{u.key}" type="number" min={u.min} max={u.max} bind:value={f.usteer[u.key].value} class="w-32" />
							</OverrideField>
						{/each}
					</div>
				</Card.Content>
			</Card.Root>

			<Card.Root>
				<Card.Header>
					<Card.Title>Wi-Fi networks</Card.Title>
					<Card.Description>
						The networks (SSIDs) every access point of this group broadcasts. The list is inherited as a whole, or
						replaced as a whole here.
					</Card.Description>
				</Card.Header>
				<Card.Content class="flex flex-col gap-4">
					<label class="flex items-center gap-2 text-sm">
						<input type="checkbox" bind:checked={f.overrideWifis} />
						Override the list of networks (otherwise inherited)
					</label>

					{#if !f.overrideWifis}
						<p class="text-sm text-muted-foreground">
							Inherited: {f.wifis.length === 0 ? 'no networks' : f.wifis.map((w) => w.ssid).join(', ')}
						</p>
					{:else}
						{#if f.wifis.length === 0}
							<p class="text-sm text-muted-foreground">No networks - the access points broadcast nothing.</p>
						{/if}
						{#each f.wifis as w, i (w.uid)}
							<div class="flex flex-col gap-4 rounded-md border border-border p-4">
								<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
									<div class="flex flex-col gap-1.5">
										<Label for="ssid-{w.uid}">Network name (SSID)</Label>
										<Input id="ssid-{w.uid}" bind:value={w.ssid} maxlength={32} />
									</div>
									<div class="flex flex-col gap-1.5">
										<Label for="enc-{w.uid}">Security</Label>
										<SingleSelect label="Security" options={ENCRYPTIONS} bind:value={w.encryption} />
									</div>
									{#if w.encryption !== 'none'}
										<div class="flex flex-col gap-1.5">
											<Label for="key-{w.uid}">Password (8-63 characters)</Label>
											<div class="flex gap-2">
												<Input id="key-{w.uid}" type={shownKeys[w.uid] ? 'text' : 'password'} bind:value={w.key} autocomplete="off" />
												<Button type="button" variant="outline" size="sm" onclick={() => (shownKeys[w.uid] = !shownKeys[w.uid])}>
													{shownKeys[w.uid] ? 'Hide' : 'Show'}
												</Button>
											</div>
										</div>
									{/if}
									<div class="flex flex-col gap-1.5">
										<Label for="net-{w.uid}">Network</Label>
										<SingleSelect
											label="Network"
											options={networkOptions(w)}
											value={networkValue(w)}
											onchange={(v) => setNetwork(w, v)}
										/>
									</div>
								</div>

								<div class="flex flex-wrap items-center gap-x-5 gap-y-2 text-sm">
									<span class="text-muted-foreground">Bands:</span>
									{#each BANDS as band (band)}
										<label class="flex items-center gap-1.5">
											<input type="checkbox" bind:checked={w.bands[band]} />
											{BAND_LABELS[band]}
										</label>
									{/each}
									<span class="ml-4 text-muted-foreground">|</span>
									<label class="flex items-center gap-1.5">
										<input type="checkbox" bind:checked={w.hidden} />
										Hide the network name
									</label>
									<label class="flex items-center gap-1.5">
										<input type="checkbox" bind:checked={w.isolate} />
										Isolate clients from each other
									</label>
									<label class="flex items-center gap-1.5">
										<input type="checkbox" bind:checked={w.usteer} />
										Take part in roaming (Usteer)
									</label>
								</div>

								<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
									<div class="flex flex-col gap-1.5">
										<Label for="mf-{w.uid}">MAC address filter</Label>
										<SingleSelect
											label="MAC address filter"
											options={macFilterOptions}
											value={w.macFilterType}
											onchange={(v) => setMacFilter(w, v)}
										/>
									</div>
									{#if w.macFilterType !== 'disable'}
										<div class="flex flex-col gap-1.5">
											<Label for="ml-{w.uid}">MAC addresses (one per line)</Label>
											<textarea
												id="ml-{w.uid}"
												bind:value={w.macList}
												rows="3"
												class="w-full rounded-md border border-input bg-transparent px-3 py-2 font-mono text-sm"
												placeholder="aa:bb:cc:dd:ee:ff"
											></textarea>
										</div>
									{/if}
								</div>

								<div>
									<Button type="button" variant="ghost" size="sm" onclick={() => removeWifi(i)}>Remove this network</Button>
								</div>
							</div>
						{/each}
						<div>
							<Button type="button" variant="outline" size="sm" onclick={addWifi}>Add network</Button>
						</div>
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
