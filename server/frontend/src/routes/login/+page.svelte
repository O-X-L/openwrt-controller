<script lang="ts">
	import * as Card from '$shadcn/components/ui/card';
	import { Input } from '$shadcn/components/ui/input';
	import { Label } from '$shadcn/components/ui/label';
	import { Button } from '$shadcn/components/ui/button';
	import { api, ApiError } from '$lib/api';

	let username = $state('');
	let password = $state('');
	let error = $state('');
	let submitting = $state(false);

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		submitting = true;
		try {
			await api.post('/a/session', { username, password });
			// Full page reload (not goto()) so the freshly-set "csrf" cookie
			// is picked up cleanly by every reactive isLoggedIn check.
			window.location.href = '/';
		} catch (err) {
			if (err instanceof ApiError && err.status === 401) {
				error = 'Invalid username or password.';
			} else if (err instanceof ApiError && err.status === 400) {
				error = 'Please enter a username and password.';
			} else {
				error = 'Failed to log in - is the controller reachable?';
			}
		} finally {
			submitting = false;
		}
	}
</script>

<svelte:head>
	<title>Log in - OpenWRT Controller</title>
</svelte:head>

<div class="flex min-h-screen items-center justify-center bg-background px-4">
	<div class="w-full max-w-sm">
		<div class="mb-4 flex flex-col items-center gap-2">
			<img src="/favicon.png" alt="OpenWRT Controller logo" class="size-14" />
			<h1 class="text-center text-lg font-semibold text-foreground">OpenWRT Controller</h1>
		</div>
		<Card.Root>
			<Card.Content>
				<form onsubmit={submit} class="flex flex-col gap-4">
					<div class="flex flex-col gap-1.5">
						<Label for="username">Username</Label>
						<Input
							id="username"
							autocomplete="username"
							bind:value={username}
							placeholder="user"
							required
						/>
					</div>
					<div class="flex flex-col gap-1.5">
						<Label for="password">Password</Label>
						<Input
							id="password"
							type="password"
							autocomplete="current-password"
							bind:value={password}
							required
						/>
					</div>
					{#if error}
						<p class="text-sm text-destructive">{error}</p>
					{/if}
					<Button type="submit" disabled={submitting}>{submitting ? 'Logging in…' : 'Log in'}</Button>
				</form>
			</Card.Content>
		</Card.Root>
	</div>
</div>
