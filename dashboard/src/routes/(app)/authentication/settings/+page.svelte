<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import type { AuthSettings } from '$lib/types';

	let settings = $state<AuthSettings | null>(null);
	let loading = $state(true);
	let saving = $state(false);
	let error = $state('');
	let success = $state('');

	$effect(() => {
		load();
	});

	async function load() {
		loading = true;
		try {
			settings = await api.getAuthSettings();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Unable to load settings';
		} finally {
			loading = false;
		}
	}

	async function save() {
		if (!settings) return;
		saving = true;
		error = '';
		success = '';
		try {
			settings = await api.updateAuthSettings(settings);
			success = 'Sign-in Settings saved.';
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Unable to save settings';
		} finally {
			saving = false;
		}
	}
</script>

<svelte:head><title>Sign-in Settings · Cyan</title></svelte:head>

<div class="mx-auto max-w-3xl p-8">
	<h1 class="text-2xl font-semibold text-gray-900">Sign-in Settings</h1>
	<p class="mt-1 text-sm text-gray-500">These settings apply to every end user in this project.</p>

	{#if loading}
		<p class="mt-8 text-sm text-gray-400">Loading settings...</p>
	{:else if settings}
		<form
			onsubmit={(event) => {
				event.preventDefault();
				save();
			}}
			class="mt-8 space-y-6 rounded-xl border border-gray-200 bg-white p-6"
		>
			<section class="editor-section">
				<h3>Google and GitHub sign-in</h3>
				<p class="field-help">
					Set GB_PUBLIC_URL to this backend’s public address. Register each provider’s callback as
					/api/auth/oauth/google/callback or /api/auth/oauth/github/callback on that address.
				</p>
				<p class="field-help">
					Configure GB_OAUTH_GOOGLE_CLIENT_ID and GB_OAUTH_GOOGLE_CLIENT_SECRET, or
					GB_OAUTH_GITHUB_CLIENT_ID and GB_OAUTH_GITHUB_CLIENT_SECRET in the server environment,
					then restart. Secrets stay on the server.
				</p>
				<p class="field-help">
					Enable sign-in and approve your application callback URL below. The SDK starts PKCE
					sign-in and exchanges a one-use handoff. Existing accounts are never linked automatically
					by email.
				</p>
			</section>
			<section class="editor-section">
				<h3>Password and email login</h3>
				<div class="editor-grid">
					<label class="editor-label"
						>Minimum password length (bytes)<input
							type="number"
							min="8"
							max="72"
							bind:value={settings.password_policy.min_length}
						/></label
					><label class="editor-label"
						>Maximum password length (bytes)<input
							type="number"
							min="8"
							max="72"
							bind:value={settings.password_policy.max_length}
						/></label
					>
				</div>
				<div class="editor-checks">
					{#each [['require_uppercase', 'Uppercase'], ['require_lowercase', 'Lowercase'], ['require_digit', 'Number'], ['require_symbol', 'Symbol']] as [key, label]}<label
							><input
								type="checkbox"
								checked={Boolean(
									settings.password_policy[key as keyof typeof settings.password_policy]
								)}
								onchange={(e) => {
									(settings!.password_policy as unknown as Record<string, unknown>)[key] =
										e.currentTarget.checked;
								}}
							/>Require {label}</label
						>{/each}
				</div>
				<label class="editor-label"
					>Approved authentication callback URLs<textarea
						rows="4"
						value={(settings.redirect_urls ?? []).join('\n')}
						oninput={(e) =>
							(settings!.redirect_urls = e.currentTarget.value
								.split('\n')
								.map((v) => v.trim())
								.filter(Boolean))}
						placeholder="https://app.example.com/auth/callback"></textarea><span class="field-help"
						>One exact URL per line. HTTPS required, except HTTP localhost. Wildcards and fragments
						are not accepted.</span
					></label
				><label class="editor-checks"
					><input
						class="switch"
						type="checkbox"
						role="switch"
						bind:checked={settings.allow_passwordless}
					/>Allow passwordless email login</label
				>
				<p class="field-help">
					Users can request a one-time sign-in link. New accounts are created on confirmation when
					registration is enabled. Requires SMTP and an approved application callback that exchanges
					the token through the SDK. New password rules apply to registration, password changes and
					resets.
				</p>
			</section>

			<label class="flex items-start justify-between gap-6">
				<span
					><strong class="block text-sm text-gray-900">Enable project authentication</strong><span
						class="text-xs text-gray-500"
						>Disabling blocks end-user registration and token validation without deleting users.</span
					></span
				>
				<input type="checkbox" role="switch" bind:checked={settings.enabled} class="switch" />
			</label>
			<hr class="border-gray-100" />
			<label class="flex items-start justify-between gap-6">
				<span
					><strong class="block text-sm text-gray-900">Allow new registrations</strong><span
						class="text-xs text-gray-500">Controls the email/password registration endpoint.</span
					></span
				>
				<input
					type="checkbox"
					role="switch"
					bind:checked={settings.allow_registration}
					class="switch"
				/>
			</label>
			<label class="flex items-start justify-between gap-6">
				<span
					><strong class="block text-sm text-gray-900">Allow user login</strong><span
						class="text-xs text-gray-500"
						>Existing sessions remain stored, but new sign-ins can be paused.</span
					></span
				>
				<input type="checkbox" role="switch" bind:checked={settings.allow_login} class="switch" />
			</label>
			<label class="flex items-start justify-between gap-6">
				<span
					><strong class="block text-sm text-gray-900">Require verified email</strong><span
						class="text-xs text-gray-500"
						>Users must verify their email before signing in. Configure SMTP first.</span
					></span
				>
				<input
					type="checkbox"
					role="switch"
					bind:checked={settings.require_email_verification}
					class="switch"
				/>
			</label>
			<p class="text-xs text-gray-500">
				Recovery and verification emails use GB_SMTP_HOST, GB_SMTP_PORT, GB_SMTP_FROM and
				GB_PUBLIC_URL from your server environment. Optional credentials: GB_SMTP_USER /
				GB_SMTP_PASSWORD.
			</p>
			<label class="block">
				<span class="text-sm font-medium text-gray-900">Session lifetime (seconds)</span>
				<input
					type="number"
					min="300"
					max="2592000"
					bind:value={settings.session_ttl_seconds}
					class="mt-1 block w-56 rounded-lg border border-gray-300 px-3 py-2 text-sm"
				/>
				<span class="mt-1 block text-xs text-gray-400"
					>Between 5 minutes and 30 days. Default: 86400 (24 hours).</span
				>
			</label>
			<div class="rounded-lg bg-gray-50 p-3 text-xs text-gray-500">
				<strong>Supported method:</strong> email/password and configurable passwordless email login. Passwords
				are bcrypt hashed; no provider keys or secrets are exposed here.
			</div>
			{#if error}<p class="rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</p>{/if}
			{#if success}<p class="rounded-lg bg-green-50 px-3 py-2 text-sm text-green-700">
					{success}
				</p>{/if}
			<button
				type="submit"
				disabled={saving}
				class="rounded-lg bg-primary px-4 py-2 text-sm font-medium text-primary-fg disabled:opacity-50"
				>{saving ? 'Saving...' : 'Save Changes'}</button
			>
		</form>
	{/if}
</div>
