<script lang="ts">
	import ThemeToggle from '$lib/components/ThemeToggle.svelte';
	import BrandMark from '$lib/components/BrandMark.svelte';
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

<svelte:head><title>Sign In · Cyan</title></svelte:head>
<div class="login-page">
	<header class="login-header">
		<a href="/" class="login-brand"
			><span class="login-mark"><BrandMark /></span>Cyan<span>Backend</span></a
		><ThemeToggle />
	</header>
	<div class="login-content">
		<div class="login-heading">
			<span class="eyebrow">Your workspace awaits</span>
			<h1>Welcome back.</h1>
			<p>Sign in to manage your backend.</p>
		</div>
		<form onsubmit={submit} class="login-form">
			<label
				>Email Address<input
					type="email"
					bind:value={email}
					required
					autocomplete="username"
					placeholder="you@example.com"
				/></label
			><label
				>Password<input
					type="password"
					bind:value={password}
					required
					autocomplete="current-password"
					placeholder="Enter your password"
				/></label
			>{#if error}<p class="notice" role="alert">{error}</p>{/if}<button
				class="btn primary"
				type="submit"
				disabled={busy}>{busy ? 'Signing in…' : 'Sign In'}<span aria-hidden="true">→</span></button
			>
		</form>
		<div class="login-footnote">
			<svg
				width="13"
				height="15"
				viewBox="0 0 24 24"
				fill="none"
				stroke="currentColor"
				stroke-width="1.6"
				aria-hidden="true"><path d="M6 11V7a6 6 0 0 1 12 0v4M5 11h14v10H5Z" /></svg
			>Your backend. Your control.
		</div>
	</div>
	<footer>Cyan Backend <span>Made for what you’re building.</span></footer>
</div>

<style>
	.login-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}
	.login-mark :global(svg) {
		width: 28px;
		height: 28px;
	}
	.login-page {
		min-height: 100dvh;
		display: flex;
		flex-direction: column;
		padding: 35px 48px;
		background: var(--canvas);
	}
	.login-brand {
		display: flex;
		align-items: center;
		gap: 8px;
		font-size: 1.25rem;
		letter-spacing: -0.05em;
		font-weight: 600;
	}
	.login-brand > span:last-child {
		color: var(--secondary);
		font-size: var(--text-sm);
		letter-spacing: 0;
		font-weight: 400;
		margin-left: 2px;
	}
	.login-mark {
		display: grid;
		place-items: center;
		width: 30px;
		height: 30px;
		border-radius: var(--radius-md);
		background: transparent;
		color: var(--color-fg);
		font-size: 1rem;
	}
	.login-content {
		width: 100%;
		max-width: 370px;
		margin: auto;
		padding: 60px 0;
	}
	.login-heading {
		margin-bottom: 32px;
	}
	.login-heading h1 {
		font-size: 2.6rem;
		letter-spacing: -0.055em;
		font-weight: 650;
		margin: 15px 0 12px;
	}
	.login-heading p {
		font-size: var(--text-sm);
		color: var(--secondary);
	}
	.login-form {
		display: flex;
		flex-direction: column;
		gap: 22px;
	}
	.login-form label {
		font-size: var(--text-sm);
		font-weight: 500;
	}
	.login-form input {
		display: block;
		width: 100%;
		margin-top: 9px;
		min-height: 46px;
		padding: 12px 14px;
		border-radius: var(--radius-lg);
		font-size: var(--text-sm);
	}
	.login-form .btn {
		min-height: 46px;
		margin-top: 6px;
		justify-content: space-between;
		padding: 10px 16px;
		border-radius: var(--radius-lg);
	}
	.login-footnote {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 6px;
		color: var(--secondary);
		font-size: var(--text-xs);
		margin-top: 27px;
	}
	.login-page footer {
		display: flex;
		justify-content: space-between;
		font-size: var(--text-xs);
		color: var(--secondary);
	}
	@media (max-width: 760px) {
		.login-page {
			padding: 24px;
		}
		.login-content {
			padding: 60px 0;
		}
		.login-page footer > span {
			display: none;
		}
	}
</style>
