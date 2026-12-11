<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	let logs = $state<Record<string, unknown>[]>([]),
		error = $state(''),
		busy = $state(false);
	async function load() {
		busy = true;
		error = '';
		try {
			logs = (await api.projectLogs()).reverse();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Load failed';
		} finally {
			busy = false;
		}
	}
	onMount(() => {
		load();
	});
</script>

<svelte:head><title>Error logs · Cyan</title></svelte:head>
<div class="space-y-5 p-8">
	<div class="flex items-center justify-between">
		<h1 class="text-2xl font-semibold">Error logs</h1>
		<button class="rounded border bg-white px-4 py-2 text-sm" disabled={busy} onclick={load}
			>Refresh</button
		>
	</div>
	<p class="text-sm text-gray-500">
		Most recent 200 errors retained in the bounded server JSON log. Request bodies, tokens and query
		strings are not logged.
	</p>
	{#if error}<p class="text-red-700">{error}</p>{/if}{#each logs as entry}<div
			class="rounded-lg border bg-white p-4"
		>
			<div class="mb-2 flex gap-3 text-xs">
				<strong class="text-red-600">ERROR</strong><span>{String(entry.time ?? '')}</span>
			</div>
			<pre class="overflow-auto text-xs">{JSON.stringify(entry, null, 2)}</pre>
		</div>{:else}<p class="text-sm text-gray-500">
			{busy ? 'Loading…' : 'No retained errors.'}
		</p>{/each}
</div>
