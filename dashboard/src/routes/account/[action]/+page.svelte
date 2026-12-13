<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	let action = $derived(page.params.action === 'verify' ? 'verify' : 'reset');
	let token = $state('');
	let email = $state('');
	let password = $state('');
	let message = $state('');
	let redirectTo = $state('');
	let busy = $state(false);
	onMount(() => {
		token = new URLSearchParams(window.location.hash.slice(1)).get('token') ?? '';
		if (token) history.replaceState(null, '', window.location.pathname);
	});
	async function submit(event: SubmitEvent) {
		event.preventDefault();
		busy = true;
		message = '';
		try {
			const base =
				action === 'verify' ? '/api/auth/email/verification' : '/api/auth/password/reset';
			const response = await fetch(`${base}/${token ? 'confirm' : 'request'}`, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify(
					token ? { token, ...(action === 'reset' ? { new_password: password } : {}) } : { email }
				)
			});
			const body = await response.json();
			if (!response.ok) throw new Error(body.error ?? 'Request failed');
			redirectTo = body.redirect_to ?? '';
			message = token ? 'Completed. Return to your application to sign in.' : body.message;
		} catch (err) {
			message = err instanceof Error ? err.message : 'Request failed';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head
	><title>{action === 'verify' ? 'Verify email' : 'Reset password'} · Cyan</title><meta
		name="referrer"
		content="no-referrer"
	/></svelte:head
>
<main class="mx-auto max-w-md p-8">
	<h1 class="mb-6 text-2xl font-semibold">
		{action === 'verify' ? 'Verify your email' : 'Reset your password'}
	</h1>
	<form onsubmit={submit} class="space-y-4">
		{#if !token}<label class="block"
				>Email<input
					required
					type="email"
					bind:value={email}
					class="mt-1 block w-full rounded border p-2"
				/></label
			>
		{:else if action === 'reset'}<label class="block"
				>New password<input
					required
					type="password"
					minlength="8"
					bind:value={password}
					autocomplete="new-password"
					class="mt-1 block w-full rounded border p-2"
				/></label
			>{/if}
		<button disabled={busy} class="rounded bg-primary px-4 py-2 text-primary-fg"
			>{busy ? 'Working…' : token ? 'Confirm' : 'Send email'}</button
		>
		{#if message}<p role="status" class="text-sm">{message}</p>{/if}{#if redirectTo}<a
				class="btn"
				href={redirectTo}>Return to application</a
			>{/if}
	</form>
</main>
