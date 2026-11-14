<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import type { AuthOverview } from '$lib/types';

	let overview = $state<AuthOverview | null>(null);
	let loading = $state(true);
	let error = $state('');

	$effect(() => {
		load();
	});

	async function load() {
		loading = true;
		error = '';
		try {
			overview = await api.getAuthOverview();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Unable to load authentication overview';
		} finally {
			loading = false;
		}
	}

	function formatDate(value?: string) {
		return value ? new Date(value).toLocaleString() : 'Never';
	}
</script>

<svelte:head><title>Authentication · Go-Backend Admin</title></svelte:head>

<div class="mx-auto max-w-6xl p-8">
	<div class="mb-8 flex items-start justify-between">
		<div>
			<h1 class="text-2xl font-semibold text-gray-900">Authentication</h1>
			<p class="mt-1 text-sm text-gray-500">Project-wide users, sessions, and sign-in policy.</p>
		</div>
		{#if overview}
			<span
				class="rounded-full px-3 py-1 text-xs font-medium {overview.settings.enabled
					? 'bg-green-100 text-green-700'
					: 'bg-gray-200 text-gray-600'}"
			>
				{overview.settings.enabled ? 'Enabled' : 'Disabled'}
			</span>
		{/if}
	</div>

	{#if error}
		<div class="rounded-lg bg-red-50 p-4 text-sm text-red-700">
			{error} <button onclick={load} class="ml-2 font-medium underline">Retry</button>
		</div>
	{:else if loading}
		<p class="text-sm text-gray-400">Loading authentication data...</p>
	{:else if overview}
		<div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
			{#each [['Total users', overview.total_users], ['Active users', overview.active_users], ['Disabled users', overview.disabled_users], ['Active sessions', overview.active_sessions]] as stat}
				<div class="rounded-xl border border-gray-200 bg-white p-5">
					<p class="text-sm text-gray-500">{stat[0]}</p>
					<p class="mt-2 text-3xl font-semibold text-gray-900">{stat[1]}</p>
				</div>
			{/each}
		</div>

		<div class="mt-6 rounded-xl border border-gray-200 bg-white">
			<div class="border-b border-gray-200 px-5 py-4">
				<h2 class="font-medium text-gray-900">Recent registrations</h2>
			</div>
			{#if overview.recent_users.length === 0}
				<p class="px-5 py-10 text-center text-sm text-gray-400">
					No end users have registered yet.
				</p>
			{:else}
				<div class="divide-y divide-gray-100">
					{#each overview.recent_users as user (user.id)}
						<div class="flex items-center justify-between px-5 py-3 text-sm">
							<div>
								<p class="font-medium text-gray-800">{user.email}</p>
								<p class="text-xs text-gray-400">{user.id}</p>
							</div>
							<div class="text-right">
								<p class="text-gray-600 capitalize">{user.status}</p>
								<p class="text-xs text-gray-400">{formatDate(user.created_at)}</p>
							</div>
						</div>
					{/each}
				</div>
			{/if}
		</div>
	{/if}
</div>
