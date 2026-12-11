<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import ConfirmDialog from '$lib/components/ConfirmDialog.svelte';
	import type { FilePage, ManagedFile } from '$lib/types';
	let data = $state<FilePage>({ items: [], page: 1, perPage: 50, totalItems: 0, totalBytes: 0 }),
		page = $state(1),
		q = $state(''),
		collection = $state(''),
		error = $state(''),
		busy = $state(false),
		deleting = $state<ManagedFile | null>(null);
	async function load() {
		busy = true;
		error = '';
		try {
			data = await api.managedFiles(page, q, collection);
		} catch (e) {
			error = e instanceof Error ? e.message : 'Load failed';
		} finally {
			busy = false;
		}
	}
	onMount(() => {
		load();
	});
	async function remove() {
		if (!deleting) return;
		try {
			await api.deleteManagedFile(deleting.id);
			deleting = null;
			await load();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Delete failed';
			deleting = null;
		}
	}
</script>

<svelte:head><title>Files · Cyan</title></svelte:head>
<div class="space-y-5 p-8">
	<h1 class="text-2xl font-semibold">Files</h1>
	<p class="text-sm text-gray-500">
		{data.totalItems} matching files · {(data.totalBytes / 1048576).toFixed(2)} MB. Upload files through
		their collection records.
	</p>
	<form
		class="flex gap-2"
		onsubmit={(event) => {
			event.preventDefault();
			page = 1;
			load();
		}}
	>
		<input
			aria-label="Filename search"
			bind:value={q}
			placeholder="Search filename"
			class="rounded border p-2 text-sm"
		/><input
			aria-label="Collection filter"
			bind:value={collection}
			placeholder="Collection (optional)"
			class="rounded border p-2 text-sm"
		/><button disabled={busy} class="rounded border bg-white px-4 text-sm">Search</button>
	</form>
	{#if error}<p class="text-red-700">{error}</p>{/if}
	<div class="overflow-x-auto rounded-xl border bg-white">
		<table class="w-full text-left text-sm">
			<thead
				><tr class="border-b"
					><th class="p-3">File</th><th>Collection / field</th><th>Size</th><th>Actions</th></tr
				></thead
			><tbody
				>{#each data.items as file}<tr class="border-b"
						><td class="p-3"
							>{file.filename}
							<p class="text-xs text-gray-400">{file.mime_type}</p></td
						><td
							><a class="underline" href={`/collections/${encodeURIComponent(file.collection)}`}
								>{file.collection}</a
							>
							/ {file.column} · #{file.record_id}</td
						><td>{Math.ceil(file.size / 1024)} KB</td><td
							><a
								class="underline"
								href={`/api/${encodeURIComponent(file.collection)}/${file.record_id}/files/${encodeURIComponent(file.column)}`}
								>Download</a
							><button class="ml-4 text-red-600" onclick={() => (deleting = file)}>Delete</button
							></td
						></tr
					>{:else}<tr
						><td colspan="4" class="p-6 text-gray-500">{busy ? 'Loading…' : 'No files found'}</td
						></tr
					>{/each}</tbody
			>
		</table>
	</div>
	<div class="flex gap-4 text-sm">
		<button
			disabled={busy || page === 1}
			onclick={() => {
				page--;
				load();
			}}>Previous</button
		><span>Page {page}</span><button
			disabled={busy || page * 50 >= data.totalItems}
			onclick={() => {
				page++;
				load();
			}}>Next</button
		>
	</div>
</div>
{#if deleting}<ConfirmDialog
		title={`Delete ${deleting.filename}?`}
		message="The file and its record association will be removed permanently."
		onconfirm={remove}
		oncancel={() => (deleting = null)}
	/>{/if}
