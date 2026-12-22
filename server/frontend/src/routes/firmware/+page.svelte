<script lang="ts">
	import { onMount } from 'svelte';
	import * as Card from '$shadcn/components/ui/card';
	import * as Table from '$shadcn/components/ui/table';
	import { Input } from '$shadcn/components/ui/input';
	import { Label } from '$shadcn/components/ui/label';
	import { Button } from '$shadcn/components/ui/button';
	import { Badge } from '$shadcn/components/ui/badge';
	import SingleSelect from '$lib/components/SingleSelect.svelte';
	import Timestamp from '$lib/components/Timestamp.svelte';
	import CopyText from '$lib/components/CopyText.svelte';
	import { API_BASE } from '$lib/config';
	import { api, ApiError } from '$lib/api';
	import { authState } from '$lib/auth.svelte';
	import type { FirmwareImage, FirmwareInfo } from '$lib/types';

	let images = $state<FirmwareImage[]>([]);
	let models = $state<string[]>([]);
	let versions = $state<string[]>([]);
	let latestStable = $state('');
	let loadError = $state('');

	let fetchModel = $state('');
	let fetchVersion = $state('');
	let fetching = $state(false);
	let fetchError = $state('');
	let fetchOk = $state(false);

	let uploadModel = $state('');
	let uploadVersion = $state('');
	let uploadComment = $state('');
	let file = $state<File | null>(null);
	let uploading = $state(false);
	let uploadError = $state('');
	let uploadOk = $state(false);

	const modelOptions = $derived(models.map((m) => ({ value: m, label: m })));
	const versionOptions = $derived(versions.map((v) => ({ value: v, label: v })));

	function formatSize(bytes: number): string {
		const mb = bytes / (1024 * 1024);
		return mb >= 1 ? `${mb.toFixed(1)} MB` : `${Math.round(bytes / 1024)} KB`;
	}

	async function load() {
		loadError = '';
		try {
			const [imgs, mdl, fw] = await Promise.all([
				api.get<FirmwareImage[]>('/api/firmware-images'),
				api.get<string[]>('/api/firmware-models'),
				api.get<FirmwareInfo>('/api/firmware')
			]);
			images = imgs;
			models = mdl;
			versions = fw.versions ?? [];
			latestStable = fw.latest_stable;
			if (!fetchVersion && fw.latest_stable) fetchVersion = fw.latest_stable;
			if (!uploadVersion && fw.latest_stable) uploadVersion = fw.latest_stable;
		} catch {
			loadError = 'Failed to load firmware images - is the controller reachable?';
		}
	}

	async function fetchImage(e: SubmitEvent) {
		e.preventDefault();
		fetchError = '';
		fetchOk = false;
		fetching = true;
		try {
			await api.post<FirmwareImage>('/api/firmware-images/fetch', {
				model: fetchModel,
				version: fetchVersion.trim()
			});
			fetchOk = true;
			await load();
		} catch (err) {
			fetchError = err instanceof ApiError ? err.body.trim() || 'Failed to fetch image' : 'Failed to fetch image';
		} finally {
			fetching = false;
		}
	}

	async function uploadImage(e: SubmitEvent) {
		e.preventDefault();
		uploadError = '';
		uploadOk = false;
		if (!file) {
			uploadError = 'Choose a firmware file.';
			return;
		}
		uploading = true;
		try {
			const fd = new FormData();
			fd.append('model', uploadModel);
			fd.append('version', uploadVersion.trim());
			fd.append('comment', uploadComment.trim());
			fd.append('file', file);
			const res = await fetch(API_BASE + '/api/firmware-images/upload', {
				method: 'POST',
				credentials: 'include',
				headers: { 'X-CSRF-Token': authState.csrfToken },
				body: fd
			});
			if (!res.ok) throw new ApiError(res.status, await res.text());
			uploadOk = true;
			file = null;
			uploadComment = '';
			await load();
		} catch (err) {
			uploadError = err instanceof ApiError ? err.body.trim() || 'Failed to upload image' : 'Failed to upload image';
		} finally {
			uploading = false;
		}
	}

	async function removeImage(img: FirmwareImage) {
		if (!confirm(`Remove the cached firmware image for ${img.model} ${img.version}?`)) return;
		try {
			await api.delete(`/api/firmware-images/${img.id}`);
			await load();
		} catch (err) {
			alert(err instanceof ApiError ? err.body.trim() || 'Failed to delete image' : 'Failed to delete image');
		}
	}

	onMount(load);
</script>

<svelte:head>
	<title>Firmware - OpenWRT Controller</title>
</svelte:head>

<div class="flex flex-col gap-6">
	{#if loadError}
		<p class="text-sm text-destructive">{loadError}</p>
	{/if}

	<Card.Root>
		<Card.Header>
			<Card.Title>Cached firmware images</Card.Title>
			<Card.Description>
				Images are cached on the controller and pushed to devices from here (no fleet load on the public
				OpenWrt servers). Each image is checksum-verified before every dispatch.
			</Card.Description>
		</Card.Header>
		<Card.Content>
			{#if images.length === 0}
				<p class="text-sm text-muted-foreground">No firmware images cached yet.</p>
			{:else}
				<Table.Root>
					<Table.Header>
						<Table.Row>
							<Table.Head>Model</Table.Head>
							<Table.Head>Version</Table.Head>
							<Table.Head>Source</Table.Head>
							<Table.Head>Size</Table.Head>
							<Table.Head>SHA-256</Table.Head>
							<Table.Head>Timestamp</Table.Head>
							<Table.Head>Comment</Table.Head>
							<Table.Head></Table.Head>
						</Table.Row>
					</Table.Header>
					<Table.Body>
						{#each images as img (img.id)}
							<Table.Row>
								<Table.Cell>{img.model}</Table.Cell>
								<Table.Cell class="font-mono text-xs">{img.version}</Table.Cell>
								<Table.Cell>
									<Badge variant="outline">{img.source}</Badge>
									{#if img.source === 'download.openwrt.org' && img.source_url}
										<a class="underline" target="_blank" rel="noreferrer" href={img.source_url}> (URL)</a>
									{/if}
								</Table.Cell>
								<Table.Cell class="font-mono text-xs">{formatSize(img.size_bytes)}</Table.Cell>
								<Table.Cell class="font-mono text-xs">
									<CopyText value={img.sha256}>{img.sha256.slice(0, 12)}…</CopyText>
								</Table.Cell>
								<Table.Cell class="text-muted-foreground">
									<Timestamp value={img.cached_at} />
								</Table.Cell>
								<Table.Cell class="text-xs text-muted-foreground">{img.comment || '-'}</Table.Cell>
								<Table.Cell class="text-right">
									{#if authState.canWrite}
										<Button variant="ghost" size="sm" class="cursor-pointer" onclick={() => removeImage(img)}>
											Remove
										</Button>
									{/if}
								</Table.Cell>
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
			{/if}
		</Card.Content>
	</Card.Root>

	{#if authState.canWrite}
		<Card.Root class="overflow-visible">
			<Card.Header>
				<Card.Title>Fetch an image</Card.Title>
				<Card.Description>
					Download the official sysupgrade image for a supported model from the OpenWrt firmware-selector.
				</Card.Description>
			</Card.Header>
			<Card.Content>
				<form onsubmit={fetchImage} class="flex flex-col gap-4">
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
						<div class="flex flex-col gap-1.5">
							<Label>Model</Label>
							<SingleSelect label="Model" options={modelOptions} bind:value={fetchModel} />
						</div>
						<div class="flex flex-col gap-1.5">
							<Label>Version</Label>
							<SingleSelect label="Version" options={versionOptions} bind:value={fetchVersion} placeholder="Select version…" />
						</div>
					</div>
					{#if fetchError}
						<p class="text-sm text-destructive">{fetchError}</p>
					{/if}
					{#if fetchOk}
						<p class="text-sm text-green-700 dark:text-green-400">Image cached.</p>
					{/if}
					<div>
						<Button type="submit" disabled={fetching || !fetchModel || !fetchVersion.trim()}>
							{fetching ? 'Fetching…' : 'Fetch & cache'}
						</Button>
					</div>
				</form>
			</Card.Content>
		</Card.Root>

		<Card.Root class="overflow-visible">
			<Card.Header>
				<Card.Title>Upload a custom image</Card.Title>
				<Card.Description>
					Upload a sysupgrade image for a model. The sha256 is computed on the controller and used to verify
					every dispatch.
				</Card.Description>
			</Card.Header>
			<Card.Content>
				<form onsubmit={uploadImage} class="flex flex-col gap-4">
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
						<div class="flex flex-col gap-1.5">
							<Label>Model</Label>
							<SingleSelect label="Model" options={modelOptions} bind:value={uploadModel} />
						</div>
						<div class="flex flex-col gap-1.5">
							<Label>Version</Label>
							<SingleSelect label="Version" options={versionOptions} bind:value={uploadVersion} placeholder="Select version…" />
						</div>
					</div>
					<div class="flex flex-col gap-1.5">
						<Label for="upload-file">Image file</Label>
						<Input id="upload-file" type="file" onchange={(e) => (file = e.currentTarget.files?.[0] ?? null)} />
					</div>
					<div class="flex flex-col gap-1.5">
						<Label for="upload-comment">Comment (optional)</Label>
						<Input id="upload-comment" bind:value={uploadComment} placeholder="e.g. custom build with extra packages" />
					</div>
					{#if uploadError}
						<p class="text-sm text-destructive">{uploadError}</p>
					{/if}
					{#if uploadOk}
						<p class="text-sm text-green-700 dark:text-green-400">Image uploaded.</p>
					{/if}
					<div>
						<Button type="submit" disabled={uploading || !uploadModel || !uploadVersion.trim() || !file}>
							{uploading ? 'Uploading…' : 'Upload'}
						</Button>
					</div>
				</form>
			</Card.Content>
		</Card.Root>
	{/if}
</div>
