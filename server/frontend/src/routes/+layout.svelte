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
	import { BookOpen, Bug, GitBranch, Monitor, Moon, Sun, TriangleAlert } from '@lucide/svelte';

	let { children }: { children: Snippet } = $props();

	const navItems = [
		{ href: '/dashboard', label: 'Dashboard' },
		{ href: '/devices', label: 'Devices' },
		{ href: '/groups', label: 'Groups' },
		{ href: '/firmware', label: 'Firmware' },
		{ href: '/settings', label: 'Settings' }
	];

	const currentYear = new Date().getFullYear();

	const isLoginRoute = $derived(page.url.pathname === '/login');

	// Data-heavy views (dashboard + device list) fill nearly the whole viewport
	// width; the form-focused pages keep the narrower max-w-screen-2xl column.
	const WIDE_ROUTES = ['/dashboard', '/devices'];
	const isWide = $derived(WIDE_ROUTES.includes(page.url.pathname));

	async function logout() {
		try {
			await api.delete('/a/session');
		} finally {
			window.location.href = '/login';
		}
	}

	// The controller version + build time, from the (public) /healthz endpoint,
	// shown in the header so an operator can tell whether the running build has
	// their latest changes.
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

	// Route guard: every route but /login is protected. This re-runs on
	// every client-side navigation (isLoginRoute depends on page.url.pathname,
	// which is reactive) - not just on initial mount - so navigating from one
	// already-authenticated page to another never leaves this stale, and a
	// direct/bookmarked visit to e.g. /settings while logged out is caught
	// immediately instead of only the "/" root page ever checking.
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
	<div class="flex min-h-screen flex-col bg-background">
		<header class="border-b border-border bg-card">
			<div class="mx-auto flex max-w-screen-2xl items-center justify-between px-4 py-3">
				<div class="flex items-center gap-6">
					<a href="/" class="flex items-center gap-2" aria-label="OpenWRT Controller home">
						<img src="/favicon.png" alt="" class="size-6" />
						<span class="text-sm font-semibold text-foreground">OpenWRT Controller</span>
					</a>
					<nav class="flex gap-1">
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
					<Button variant="ghost" size="sm" onclick={logout}>Log out</Button>
				</div>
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
