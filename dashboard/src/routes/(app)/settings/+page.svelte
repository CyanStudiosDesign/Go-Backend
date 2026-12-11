<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import type { ProjectSettings } from '$lib/types';
	let settings = $state<ProjectSettings | null>(null),
		runtime = $state<Record<string, unknown>>({}),
		registered = $state<string[]>([]),
		extensions = $state('{}'),
		error = $state(''),
		message = $state(''),
		busy = $state(false);
	async function load() {
		try {
			const data = await api.projectSettings();
			settings = data.settings;
			runtime = data.runtime;
			registered = data.registered_extensions;
			extensions = JSON.stringify(settings.extensions, null, 2);
		} catch (e) {
			error = e instanceof Error ? e.message : 'Load failed';
		}
	}
	onMount(() => {
		load();
	});
	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (!settings) return;
		busy = true;
		message = '';
		error = '';
		try {
			const configuration = JSON.parse(extensions);
			await api.saveProjectSettings({ ...settings, extensions: configuration });
			message = 'Settings saved. Extension configuration and maintenance mode apply immediately.';
		} catch (e) {
			error = e instanceof Error ? e.message : 'Save failed';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Project settings · Cyan</title></svelte:head>
<div class="mx-auto max-w-3xl space-y-6 p-8">
	<h1 class="text-2xl font-semibold">Project settings</h1>
	{#if error}<p class="rounded bg-red-50 p-3 text-red-700">{error}</p>{/if}
	{#if settings}<form onsubmit={save} class="space-y-5 rounded-xl border bg-white p-6">
			<label class="block text-sm"
				>Project name<input
					bind:value={settings.name}
					required
					maxlength="100"
					class="mt-2 block w-full rounded border p-2"
				/></label
			><label class="block text-sm"
				><input type="checkbox" bind:checked={settings.maintenance_mode} /> Maintenance mode — pauses
				app data APIs for non-admins</label
			><label class="block text-sm"
				>Extensions<textarea
					bind:value={extensions}
					rows="9"
					class="mt-2 block w-full rounded border p-2 font-mono text-xs"></textarea></label
			>
			<p class="text-xs text-gray-500">
				Registered in this build: {registered.join(', ') || 'none'}. Each entry uses an extension
				name and {'{'}"enabled": true, "config": {'{'}{'}'}{'}'}. Configuration is visible to
				project admins; keep secrets in environment variables.
			</p>
			<button disabled={busy} class="rounded bg-gray-900 px-4 py-2 text-sm text-white"
				>{busy ? 'Saving…' : 'Save settings'}</button
			>{#if message}<p class="text-sm text-green-700">{message}</p>{/if}
		</form>{/if}
	<div class="rounded-xl border bg-white p-6">
		<h2 class="mb-3 font-medium">Runtime configuration</h2>
		<p class="mb-3 text-xs text-gray-500">
			Change these through the CLI environment manager, then restart the backend.
		</p>
		{#each Object.entries(runtime) as [key, value]}<div
				class="flex justify-between border-b py-2 text-sm"
			>
				<span>{key}</span><code>{String(value)}</code>
			</div>{/each}
	</div>
</div>
