<script lang="ts">
	import { authState } from '$lib/auth.svelte';

	export type SettingsTab = 'general' | 'users' | 'api-keys' | 'apk-repository';

	let { active }: { active: SettingsTab } = $props();

	// Role-aware tabs: "general", "users" and "apk-repository" are admin-only;
	// "api-keys" is available to every user (a key never grants more than the
	// user's own role, so even read-only users can mint keys for e.g. a
	// monitoring scraper).
	const tabs = $derived.by(() => {
		const all: { id: SettingsTab; label: string; href: string }[] = [];
		if (authState.isAdmin) {
			all.push({ id: 'general', label: 'General', href: '/settings' });
			all.push({ id: 'users', label: 'Users', href: '/settings/users' });
			all.push({ id: 'apk-repository', label: 'APK Repository', href: '/settings/apk-repository' });
		}
		all.push({ id: 'api-keys', label: 'API keys', href: '/settings/api-keys' });
		return all;
	});
</script>

<nav class="flex gap-1 border-b border-border" aria-label="Settings">
	{#each tabs as tab (tab.id)}
		<a
			href={tab.href}
			aria-current={tab.id === active ? 'page' : undefined}
			class="-mb-px rounded-t-md border-b-4 px-5 py-2.5 text-sm {tab.id === active
				? 'border-primary bg-primary font-semibold text-primary-foreground'
				: 'border-transparent text-muted-foreground hover:bg-muted hover:text-foreground'}"
		>
			{tab.label}
		</a>
	{/each}
</nav>
