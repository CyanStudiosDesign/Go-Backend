<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import Modal from '$lib/components/Modal.svelte';
	import ConfirmDialog from '$lib/components/ConfirmDialog.svelte';
	import type { AuthUser } from '$lib/types';

	let users = $state<AuthUser[]>([]);
	let query = $state('');
	let status = $state('');
	let loading = $state(true);
	let error = $state('');
	let selected = $state<AuthUser | null>(null);
	let deleting = $state<AuthUser | null>(null);
	let busy = $state(false);

	$effect(() => {
		load();
	});

	async function load() {
		loading = true;
		error = '';
		try {
			users = await api.getAuthUsers(query, status);
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Unable to load users';
		} finally {
			loading = false;
		}
	}

	async function toggleStatus(user: AuthUser) {
		busy = true;
		error = '';
		try {
			const updated = await api.setAuthUserStatus(
				user.id,
				user.status === 'active' ? 'disabled' : 'active'
			);
			users = users.map((item) => (item.id === updated.id ? updated : item));
			selected = updated;
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Unable to update user';
		} finally {
			busy = false;
		}
	}

	async function deleteUser() {
		if (!deleting) return;
		busy = true;
		try {
			await api.deleteAuthUser(deleting.id);
			users = users.filter((item) => item.id !== deleting?.id);
			if (selected?.id === deleting.id) selected = null;
			deleting = null;
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Unable to delete user';
		} finally {
			busy = false;
		}
	}

	function formatDate(value?: string) {
		return value ? new Date(value).toLocaleString() : 'Never';
	}
</script>

<svelte:head><title>Authentication users · Go-Backend Admin</title></svelte:head>

<div class="mx-auto max-w-6xl p-8">
	<div>
		<h1 class="text-2xl font-semibold text-gray-900">Users</h1>
		<p class="mt-1 text-sm text-gray-500">
			Project-wide end-user accounts. Password hashes are never returned.
		</p>
	</div>
	<form
		onsubmit={(event) => {
			event.preventDefault();
			load();
		}}
		class="mt-6 flex gap-2"
	>
		<input
			bind:value={query}
			placeholder="Search by email..."
			class="w-full max-w-md rounded-lg border border-gray-300 px-3 py-2 text-sm"
		/>
		<select bind:value={status} class="rounded-lg border border-gray-300 px-3 py-2 text-sm">
			<option value="">All statuses</option><option value="active">Active</option><option
				value="disabled">Disabled</option
			>
		</select>
		<button class="rounded-lg bg-gray-900 px-4 py-2 text-sm font-medium text-white">Search</button>
	</form>
	{#if error}<p class="mt-4 rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</p>{/if}
	<div class="mt-5 overflow-hidden rounded-xl border border-gray-200 bg-white">
		{#if loading}
			<p class="p-6 text-sm text-gray-400">Loading users...</p>
		{:else if users.length === 0}
			<p class="p-10 text-center text-sm text-gray-400">No users match this search.</p>
		{:else}
			<table class="w-full text-left text-sm">
				<thead class="border-b border-gray-200 bg-gray-50 text-xs text-gray-500"
					><tr
						><th class="px-4 py-3 font-medium">User</th><th class="px-4 py-3 font-medium">Status</th
						><th class="px-4 py-3 font-medium">Created</th><th class="px-4 py-3 font-medium"
							>Last sign-in</th
						><th></th></tr
					></thead
				>
				<tbody class="divide-y divide-gray-100">
					{#each users as user (user.id)}
						<tr class="hover:bg-gray-50"
							><td class="px-4 py-3"
								><p class="font-medium text-gray-800">{user.email}</p>
								<p class="font-mono text-xs text-gray-400">{user.id}</p></td
							><td class="px-4 py-3"
								><span
									class="rounded-full px-2 py-1 text-xs capitalize {user.status === 'active'
										? 'bg-green-100 text-green-700'
										: 'bg-red-100 text-red-700'}">{user.status}</span
								></td
							><td class="px-4 py-3 text-gray-500">{formatDate(user.created_at)}</td><td
								class="px-4 py-3 text-gray-500">{formatDate(user.last_sign_in_at)}</td
							><td class="px-4 py-3 text-right"
								><button
									onclick={() => (selected = user)}
									class="font-medium text-gray-700 hover:text-black">View</button
								></td
							></tr
						>
					{/each}
				</tbody>
			</table>
		{/if}
	</div>
</div>

{#if selected}
	<Modal title="User details" onclose={() => (selected = null)} width="max-w-lg">
		<div class="space-y-4 text-sm">
			<div>
				<p class="text-xs text-gray-400">Email</p>
				<p class="font-medium text-gray-900">{selected.email}</p>
			</div>
			<div>
				<p class="text-xs text-gray-400">User ID</p>
				<p class="font-mono text-xs break-all text-gray-700">{selected.id}</p>
			</div>
			<div class="grid grid-cols-2 gap-4">
				<div>
					<p class="text-xs text-gray-400">Created</p>
					<p>{formatDate(selected.created_at)}</p>
				</div>
				<div>
					<p class="text-xs text-gray-400">Last sign-in</p>
					<p>{formatDate(selected.last_sign_in_at)}</p>
				</div>
			</div>
			<div>
				<p class="text-xs text-gray-400">Metadata</p>
				<pre class="mt-1 max-h-40 overflow-auto rounded-lg bg-gray-50 p-3 text-xs">{JSON.stringify(
						selected.metadata,
						null,
						2
					)}</pre>
			</div>
			<div class="flex justify-between border-t border-gray-100 pt-4">
				<button
					onclick={() => (deleting = selected)}
					disabled={busy}
					class="text-sm font-medium text-red-600 disabled:opacity-50">Delete user</button
				>
				<button
					onclick={() => toggleStatus(selected!)}
					disabled={busy}
					class="rounded-lg border border-gray-300 px-3 py-2 text-sm font-medium hover:bg-gray-50 disabled:opacity-50"
					>{selected.status === 'active' ? 'Disable account' : 'Enable account'}</button
				>
			</div>
		</div>
	</Modal>
{/if}

{#if deleting}
	<ConfirmDialog
		title="Delete authentication user"
		message={`Permanently delete ${deleting.email} and revoke all of their sessions? This cannot be undone.`}
		onconfirm={deleteUser}
		oncancel={() => (deleting = null)}
	/>
{/if}
