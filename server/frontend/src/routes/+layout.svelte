<script lang="ts">
	import { onMount } from 'svelte';
	import '../app.css';
	import type { Snippet } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { authState } from '$lib/auth.svelte';
	import { globalSystemSettingsState } from '$lib/globalSystemSettings.svelte';
	import { api } from '$lib/api';
	import { formatDateTime } from '$lib/format';
	import { Button } from '$shadcn/components/ui/button';
	import { themeState } from '$lib/theme.svelte';
	import { CHOICE_LABELS } from '$lib/theme';
	import { BookOpen, Bug, GitBranch, Menu, Monitor, Moon, Sun, TriangleAlert } from '@lucide/svelte';

	let { children }: { children: Snippet } = $props();

	const navItems: { href: string; label: string }[] = [
		{ href: '/dashboard', label: 'Dashboard' },
		{ href: '/devices', label: 'Devices' },
		{ href: '/groups', label: 'Config / Groups' },
		{ href: '/firmware', label: 'Firmware' },
		{ href: '/settings', label: 'Settings' }
	];

	let menuOpen = $state(false);

	const currentYear = new Date().getFullYear();

	const isLoginRoute = $derived(page.url.pathname === '/login');

	// Data-heavy views fill the whole width; form pages keep the narrower column.
	const WIDE_ROUTES = ['/dashboard', '/devices'];
	const isWide = $derived(WIDE_ROUTES.includes(page.url.pathname));

	async function logout() {
		try {
			await api.delete('/a/session');
		} finally {
			window.location.href = '/login';
		}
	}

	// Controller version + build time (from /healthz), shown so an operator can
	// tell whether the running build has their latest changes.
	let version = $state('');
	let builtAt = $state('');

	async function loadVersion() {
		try {
			const info = await api.get<{ version: string; built_at: string }>('/healthz');
			version = info.version;
			builtAt = info.built_at;
		} catch {
			// leave blank - the header just hides the version then
		}
	}

	// Route guard (every route but /login). Re-runs on every navigation because
	// isLoginRoute is reactive, so a direct visit to /settings while logged out
	// is caught immediately - not just the "/" root checking on mount.
	$effect(() => {
		if (!isLoginRoute && !authState.isLoggedIn) {
			goto('/login');
		}
	});

	onMount(() => {
		if (authState.isLoggedIn) {
			authState.refreshUser();
			globalSystemSettingsState.refresh();
			loadVersion();
		}
	});
</script>

{#if isLoginRoute}
	{@render children()}
{:else if authState.isLoggedIn}
	{#snippet headerMeta()}
		{#if version}
			<span
				class="mr-1 rounded bg-muted px-2 py-0.5 font-mono text-xs text-muted-foreground"
				title={builtAt ? `Version built at: ${formatDateTime(builtAt)}` : undefined}
			>
				V: {version}
			</span>
		{/if}
		<Button
			variant="ghost"
			size="sm"
			href="https://openwrt-controller.oxl.app/"
			target="_blank"
			rel="noopener noreferrer"
			title="Documentation"
			aria-label="Documentation"
		>
			<BookOpen class="size-4" />
		</Button>
		<Button
			variant="ghost"
			size="sm"
			href="https://github.com/O-X-L/openwrt-controller"
			target="_blank"
			rel="noopener noreferrer"
			title="OpenSource Repository"
			aria-label="OpenSource Repository"
		>
			<GitBranch class="size-4" />
		</Button>
		<Button
			variant="ghost"
			size="sm"
			href="https://github.com/O-X-L/openwrt-controller/issues"
			target="_blank"
			rel="noopener noreferrer"
			title="Report Problem"
			aria-label="Report Problem"
		>
			<Bug class="size-4" />
		</Button>
		<Button
			variant="ghost"
			size="sm"
			onclick={() => themeState.cycle()}
			title="{CHOICE_LABELS[themeState.choice]} - click to change"
			aria-label="{CHOICE_LABELS[themeState.choice]} - click to change"
		>
			{#if themeState.choice === 'light'}
				<Sun class="size-4" />
			{:else if themeState.choice === 'dark'}
				<Moon class="size-4" />
			{:else}
				<Monitor class="size-4" />
			{/if}
		</Button>
	{/snippet}

	<div class="flex min-h-screen flex-col bg-background">
		<header class="border-b border-border bg-card">
			<div class="mx-auto flex max-w-screen-2xl flex-col px-4 py-3">
				<div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
					<div class="flex items-center gap-6">
						<div class="flex items-center gap-2">
							<Button
								variant="ghost"
								size="sm"
								class="lg:hidden"
								onclick={() => (menuOpen = !menuOpen)}
								aria-label="Menu"
								aria-expanded={menuOpen}
							>
								<Menu class="size-5" />
							</Button>
							<a href="/" class="flex items-center gap-2" aria-label="OpenWRT Controller home">
								<img src="/favicon.png" alt="" class="size-6" />
								<span class="text-sm font-semibold text-foreground">OpenWRT Controller</span>
							</a>
						</div>
						<nav class="hidden items-center gap-1 lg:flex">
							{#each navItems as item (item.href)}
								<a
									href={item.href}
									aria-current={page.url.pathname.startsWith(item.href) ? 'page' : undefined}
									class="flex items-center gap-1 rounded-md px-3 py-1.5 text-sm {page.url.pathname.startsWith(item.href)
										? 'bg-primary font-semibold text-primary-foreground'
										: 'text-muted-foreground hover:bg-muted hover:text-foreground'}"
								>
									{item.label}
									{#if item.href === '/settings' && globalSystemSettingsState.onboardingBlocked}
										<TriangleAlert
											class="size-3.5 text-amber-600 dark:text-amber-400"
											aria-label="Required system settings are missing - device onboarding is blocked"
										/>
									{/if}
								</a>
							{/each}
						</nav>
					</div>

					<div class="flex items-center gap-1">
						<div class="hidden items-center gap-1 lg:flex">
							{@render headerMeta()}
						</div>
						<Button variant="ghost" size="sm" onclick={logout}>Log out</Button>
					</div>
				</div>

				{#if menuOpen}
					<nav class="mt-2 flex flex-col gap-1 lg:hidden">
						{#each navItems as item (item.href)}
							<a
								href={item.href}
								onclick={() => (menuOpen = false)}
								aria-current={page.url.pathname.startsWith(item.href) ? 'page' : undefined}
								class="flex items-center gap-1 rounded-md px-3 py-1.5 text-sm {page.url.pathname.startsWith(item.href)
									? 'bg-primary font-semibold text-primary-foreground'
									: 'text-muted-foreground hover:bg-muted hover:text-foreground'}"
							>
								{item.label}
								{#if item.href === '/settings' && globalSystemSettingsState.onboardingBlocked}
									<TriangleAlert
										class="size-3.5 text-amber-600 dark:text-amber-400"
										aria-label="Required system settings are missing - device onboarding is blocked"
									/>
								{/if}
							</a>
						{/each}
						<div class="my-1 border-t border-border"></div>
						<div class="flex flex-wrap items-center justify-center gap-1">
							{@render headerMeta()}
						</div>
					</nav>
				{/if}
			</div>
		</header>
		<main class="mx-auto w-full flex-1 px-4 py-6 {isWide ? '' : 'max-w-screen-2xl'}">
			{@render children()}
		</main>
		<footer class="mx-auto w-full max-w-screen-2xl px-4 pb-3 text-xs text-muted-foreground">
			<p>
				© {currentYear} Pascal Rath · Licensed under{' '}
				<a
					href="https://github.com/O-X-L/openwrt-controller/blob/latest/LICENSE.txt"
					target="_blank"
					rel="noopener noreferrer"
					class="underline underline-offset-2 hover:text-foreground"
				>
					GPLv3+
				</a>
			</p>
		</footer>
	</div>
{/if}
