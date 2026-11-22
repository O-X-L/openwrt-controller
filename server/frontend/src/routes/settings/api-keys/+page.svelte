<script lang="ts">
	import * as Card from '$shadcn/components/ui/card';
	import SettingsTabs from '$lib/components/SettingsTabs.svelte';
	import ApiKeysManager from '$lib/components/ApiKeysManager.svelte';
</script>

<svelte:head>
	<title>API keys - OpenWRT Controller</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<SettingsTabs active="api-keys" />

	<Card.Root>
		<Card.Header>
			<Card.Title>API keys</Card.Title>
			<Card.Description>
				Long-lived keys for scripts and integrations - they carry your role.
			</Card.Description>
		</Card.Header>
		<Card.Content>
			<ApiKeysManager />
		</Card.Content>
	</Card.Root>
</div>
