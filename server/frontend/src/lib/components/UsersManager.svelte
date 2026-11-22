<script lang="ts">
	import { onMount } from 'svelte';
	import * as Table from '$shadcn/components/ui/table';
	import { Button } from '$shadcn/components/ui/button';
	import { Input } from '$shadcn/components/ui/input';
	import { Label } from '$shadcn/components/ui/label';
	import { api, ApiError } from '$lib/api';
	import { formatDateTime } from '$lib/format';
	import RoleSelect from '$lib/components/RoleSelect.svelte';
	import type { User, UserRole } from '$lib/types';

	const ROLES: UserRole[] = ['admin', 'read-write', 'read-only'];

	let users = $state<User[]>([]);
	let error = $state('');
	let notice = $state('');

	let newUsername = $state('');
	let newPassword = $state('');
	let newRole = $state<UserRole>('read-only');
	let creating = $state(false);

	let resettingId = $state<number | null>(null);
	let resetPwdValue = $state('');

	async function load() {
		try {
			users = await api.get<User[]>('/api/users');
			error = '';
		} catch {
			error = 'Failed to load users';
		}
	}

	async function createUser() {
		error = '';
		notice = '';
		creating = true;
		try {
			await api.post('/api/users', { username: newUsername.trim(), password: newPassword, role: newRole });
			newUsername = '';
			newPassword = '';
			newRole = 'read-only';
			notice = 'User created';
			await load();
		} catch (err) {
			error = err instanceof ApiError ? err.body || 'Failed to create user' : 'Failed to create user';
		} finally {
			creating = false;
		}
	}

	async function changeRole(user: User, role: UserRole) {
		error = '';
		notice = '';
		try {
			const updated = await api.patch<User>(`/api/users/${user.id}`, { role });
			users = users.map((u) => (u.id === user.id ? updated : u));
			notice = `Role for "${user.username}" updated`;
		} catch (err) {
			error = err instanceof ApiError ? err.body || 'Failed to update role' : 'Failed to update role';
			await load();
		}
	}

	async function submitReset(user: User) {
		error = '';
		notice = '';
		try {
			await api.patch(`/api/users/${user.id}`, { password: resetPwdValue });
			resetPwdValue = '';
			resettingId = null;
			notice = `Password for "${user.username}" reset`;
		} catch (err) {
			error = err instanceof ApiError ? err.body || 'Failed to reset password' : 'Failed to reset password';
		}
	}

	async function removeUser(user: User) {
		if (!confirm(`Delete user "${user.username}"? Their API keys and sessions are removed too.`)) return;
		error = '';
		notice = '';
		try {
			await api.delete(`/api/users/${user.id}`);
			users = users.filter((u) => u.id !== user.id);
			notice = `User "${user.username}" deleted`;
		} catch (err) {
			error = err instanceof ApiError ? err.body || 'Failed to delete user' : 'Failed to delete user';
		}
	}

	onMount(load);
</script>

<div class="flex flex-col gap-4">
	<div class="flex flex-col gap-2 rounded-md border p-3">
		<Label>New user</Label>
		<div class="flex flex-wrap items-center gap-2">
			<Input bind:value={newUsername} placeholder="username" class="max-w-40" />
			<Input bind:value={newPassword} type="password" placeholder="password (min 8 chars)" class="max-w-56" />
			<RoleSelect value={newRole} onChange={(role) => (newRole = role)} />
			<Button onclick={createUser} disabled={creating || !newUsername.trim() || newPassword.length < 8}>
				Create
			</Button>
		</div>
	</div>

	{#if notice}
		<p class="text-sm text-green-700 dark:text-green-400">{notice}</p>
	{/if}
	{#if error}
		<p class="text-sm text-destructive">{error}</p>
	{/if}

	<Table.Root>
		<Table.Header>
			<Table.Row>
				<Table.Head>Username</Table.Head>
				<Table.Head>Role</Table.Head>
				<Table.Head>Created</Table.Head>
				<Table.Head class="text-right">Actions</Table.Head>
			</Table.Row>
		</Table.Header>
		<Table.Body>
			{#each users as user (user.id)}
				<Table.Row>
					<Table.Cell class="font-mono text-xs">{user.username}</Table.Cell>
					<Table.Cell>
						<RoleSelect
							value={user.role}
							disabled={user.username === 'admin'}
							title={user.username === 'admin' ? 'The admin user cannot be demoted' : undefined}
							onChange={(role) => changeRole(user, role)}
						/>
					</Table.Cell>
					<Table.Cell class="text-xs text-muted-foreground">{formatDateTime(user.created_at)}</Table.Cell>
					<Table.Cell class="text-right">
						<div class="flex items-center justify-end gap-2">
							{#if resettingId === user.id}
								<div class="flex items-center gap-1">
									<Input
										bind:value={resetPwdValue}
										type="password"
										placeholder="new password"
										class="h-9 max-w-40"
									/>
									<Button size="sm" onclick={() => submitReset(user)} disabled={resetPwdValue.length < 8}>
										Save
									</Button>
									<Button size="sm" variant="ghost" onclick={() => (resettingId = null)}>Cancel</Button>
								</div>
							{:else}
								<Button size="sm" variant="outline" onclick={() => ((resettingId = user.id), (resetPwdValue = ''))}>
									Reset password
								</Button>
							{/if}
							<Button
								variant="destructive"
								size="sm"
								onclick={() => removeUser(user)}
								disabled={user.username === 'admin'}
								title={user.username === 'admin' ? 'The admin user cannot be deleted' : undefined}
							>
								Delete
							</Button>
						</div>
					</Table.Cell>
				</Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>
