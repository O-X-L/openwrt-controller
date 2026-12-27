<script lang="ts">
	import { goto } from '$app/navigation';
	import * as Card from '$shadcn/components/ui/card';
	import { authState } from '$lib/auth.svelte';
	import SettingsTabs from '$lib/components/SettingsTabs.svelte';
	import UsersManager from '$lib/components/UsersManager.svelte';

	// Admin-only; send non-admins to the API-keys tab.
	$effect(() => {
		if (authState.user && !authState.isAdmin) {
			goto('/settings/api-keys');
		}
	});
</script>

<svelte:head>
	<title>Users - OpenWRT Controller</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<SettingsTabs active="users" />

	<Card.Root>
		<Card.Header>
			<Card.Title>Users</Card.Title>
			<Card.Description>
				Create and manage controller users and their roles. Only admins can manage users.
			</Card.Description>
		</Card.Header>
		<Card.Content>
			<UsersManager />
		</Card.Content>
	</Card.Root>
</div>
