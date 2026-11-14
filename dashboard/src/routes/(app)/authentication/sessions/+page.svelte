<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import type { AuthSession } from '$lib/types';

	let sessions = $state<AuthSession[]>([]);
	let loading = $state(true);
	let error = $state('');
	$effect(() => {
		load();
	});
	async function load() {
		loading = true;
		try {
			sessions = await api.getAuthSessions();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Unable to load sessions';
		} finally {
			loading = false;
		}
	}
	function stateOf(session: AuthSession) {
		if (session.revoked_at) return 'revoked';
		if (new Date(session.expires_at) <= new Date()) return 'expired';
		return 'active';
	}
	function formatDate(value: string) {
		return new Date(value).toLocaleString();
	}
</script>

<svelte:head><title>Authentication sessions · Go-Backend Admin</title></svelte:head>
<div class="mx-auto max-w-6xl p-8">
	<div class="flex items-start justify-between">
		<div>
			<h1 class="text-2xl font-semibold">Sessions</h1>
			<p class="mt-1 text-sm text-gray-500">
				Server-side records backing revocable project-user JWTs.
			</p>
		</div>
		<button
			onclick={load}
			class="rounded-lg border border-gray-300 px-3 py-2 text-sm font-medium hover:bg-white"
			>Refresh</button
		>
	</div>
	{#if error}<p class="mt-4 rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</p>{/if}
	<div class="mt-6 overflow-hidden rounded-xl border border-gray-200 bg-white">
		{#if loading}<p class="p-6 text-sm text-gray-400">Loading sessions...</p>
		{:else if sessions.length === 0}<p class="p-10 text-center text-sm text-gray-400">
				No user sessions yet.
			</p>
		{:else}<table class="w-full text-left text-sm">
				<thead class="border-b bg-gray-50 text-xs text-gray-500"
					><tr
						><th class="px-4 py-3">User</th><th class="px-4 py-3">Session</th><th class="px-4 py-3"
							>Created</th
						><th class="px-4 py-3">Expires</th><th class="px-4 py-3">State</th></tr
					></thead
				><tbody class="divide-y divide-gray-100"
					>{#each sessions as session (session.id)}<tr
							><td class="px-4 py-3"
								><p>{session.user_email}</p>
								<p class="font-mono text-xs text-gray-400">{session.user_id}</p></td
							><td class="max-w-40 truncate px-4 py-3 font-mono text-xs text-gray-500"
								>{session.id}</td
							><td class="px-4 py-3 text-gray-500">{formatDate(session.created_at)}</td><td
								class="px-4 py-3 text-gray-500">{formatDate(session.expires_at)}</td
							><td class="px-4 py-3"
								><span class="rounded-full bg-gray-100 px-2 py-1 text-xs capitalize"
									>{stateOf(session)}</span
								></td
							></tr
						>{/each}</tbody
				>
			</table>{/if}
	</div>
</div>
