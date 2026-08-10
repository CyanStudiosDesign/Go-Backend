<script lang="ts">
	import { goto } from '$app/navigation';
	import { auth } from '$lib/auth.svelte';
	import { ApiError } from '$lib/api';

	let email = $state('');
	let password = $state('');
	let error = $state('');
	let busy = $state(false);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		error = '';
		busy = true;

		try {
			await auth.login(email, password);
			await goto('/');
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Log in</title></svelte:head>

<div class="flex min-h-screen items-center justify-center bg-gray-50 px-4">
	<form
		onsubmit={submit}
		class="w-full max-w-sm rounded-xl border border-gray-200 bg-white p-6 shadow-sm"
	>
		<div class="mb-6 flex items-center gap-2">
			<div class="grid h-9 w-9 place-items-center rounded-lg bg-gray-900 text-xs font-bold text-white">
				GB
			</div>
			<h1 class="text-lg font-semibold text-gray-900">Go-Backend Admin</h1>
		</div>

		<label class="mb-3 block">
			<span class="mb-1 block text-sm font-medium text-gray-700">Email</span>
			<input
				type="email"
				bind:value={email}
				required
				autocomplete="username"
				class="w-full rounded-lg border border-gray-300 px-3 py-2 text-sm focus:border-gray-900 focus:outline-none"
			/>
		</label>

		<label class="mb-4 block">
			<span class="mb-1 block text-sm font-medium text-gray-700">Password</span>
			<input
				type="password"
				bind:value={password}
				required
				autocomplete="current-password"
				class="w-full rounded-lg border border-gray-300 px-3 py-2 text-sm focus:border-gray-900 focus:outline-none"
			/>
		</label>

		{#if error}
			<p class="mb-4 rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</p>
		{/if}

		<button
			type="submit"
			disabled={busy}
			class="w-full rounded-lg bg-gray-900 px-3 py-2 text-sm font-medium text-white hover:bg-gray-800 disabled:opacity-50"
		>
			{busy ? 'Logging in...' : 'Log in'}
		</button>
	</form>
</div>
