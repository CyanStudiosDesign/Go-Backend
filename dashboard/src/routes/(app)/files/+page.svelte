<script lang="ts">
	import Icon from '$lib/components/Icon.svelte';
	import UploadFileModal from '$lib/components/UploadFileModal.svelte';
	let showUpload = $state(false);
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
<div class="page-container">
	<header class="page-header">
		<div>
			<p class="eyebrow">Storage</p>
			<h1 class="page-title mt-2">Files</h1>
			<p class="page-description">All your application’s files, neatly in view.</p>
		</div>
		<button class="btn primary" onclick={() => (showUpload = true)}>Upload file</button>
		<div class="file-storage-summary">
			<Icon name="folder" class="h-5 w-5" />
			<div>
				<strong>{(data.totalBytes / 1048576).toFixed(2)} MB</strong><span
					>{data.totalItems} matching files</span
				>
			</div>
		</div>
	</header>
	<section class="panel">
		<form
			class="file-toolbar"
			onsubmit={(event) => {
				event.preventDefault();
				page = 1;
				load();
			}}
		>
			<div class="file-search">
				<Icon name="search" class="h-4 w-4" /><input
					aria-label="Search files"
					bind:value={q}
					placeholder="Search files…"
				/>
			</div>
			<input
				aria-label="Filter by collection"
				bind:value={collection}
				placeholder="All collections"
				class="collection-input"
			/><button disabled={busy} class="btn">Search</button>
		</form>
		{#if error}<p class="notice m-5" role="alert">{error}</p>{/if}
		{#if !data.items.length}<div class="empty-state">
				<span class="empty-icon"><Icon name="folder" class="h-6 w-6" /></span>
				<h2>{busy ? 'Loading files…' : 'Room for what matters.'}</h2>
				<p>
					{q || collection
						? 'No files match your search. Try another filename or collection.'
						: 'Upload a file through a collection record. You’ll find it here.'}
				</p>
			</div>{:else}<div class="overflow-x-auto">
				<table>
					<thead
						><tr
							><th>Name</th><th>Location</th><th>Size</th><th
								><span class="sr-only">Actions</span></th
							></tr
						></thead
					><tbody
						>{#each data.items as file}<tr
								><td
									><div class="file-name-cell">
										<span class="file-symbol"><Icon name="document" class="h-5 w-5" /></span>
										<div>
											<strong>{file.filename}</strong><span>{file.mime_type}</span><code
												class="text-xs select-all">{file.id}</code
											>
										</div>
									</div></td
								><td
									><a
										class="collection-link"
										href={`/collections/${encodeURIComponent(file.collection)}`}
										>{file.collection}</a
									>
									<p class="mt-1 text-xs text-gray-500">
										{file.column} · Record {file.record_id}
									</p></td
								><td class="text-gray-500">{Math.ceil(file.size / 1024)} KB</td><td
									><div class="file-actions">
										<a
											class="icon-button"
											aria-label={`Download ${file.filename}`}
											title="Download file"
											href={`/api/${encodeURIComponent(file.collection)}/${file.record_id}/files/${encodeURIComponent(file.column)}`}
											><Icon name="download" class="h-4 w-4" /></a
										><button
											class="icon-button"
											aria-label={`Delete ${file.filename}`}
											title="Delete file"
											onclick={() => (deleting = file)}
											><Icon name="trash" class="h-4 w-4" /></button
										>
									</div></td
								></tr
							>{/each}</tbody
					>
				</table>
			</div>{/if}
		<footer class="file-pagination">
			<span>Page {page}</span>
			<div>
				<button
					class="btn quiet"
					disabled={busy || page === 1}
					onclick={() => {
						page--;
						load();
					}}>Previous</button
				><button
					class="btn quiet"
					disabled={busy || page * 50 >= data.totalItems}
					onclick={() => {
						page++;
						load();
					}}>Next</button
				>
			</div>
		</footer>
	</section>
	<p class="mt-5 text-xs text-gray-500">
		Files stay connected to their collection records and access permissions.
	</p>
</div>
{#if deleting}<ConfirmDialog
		title={`Delete ${deleting.filename}?`}
		message="The file and its record association will be removed permanently."
		onconfirm={remove}
		oncancel={() => (deleting = null)}
	/>{/if}

{#if showUpload}<UploadFileModal
		onclose={() => (showUpload = false)}
		onsaved={() => {
			showUpload = false;
			load();
		}}
	/>{/if}

<style>
	.file-storage-summary {
		display: flex;
		align-items: center;
		gap: 12px;
		color: var(--secondary);
	}
	.file-storage-summary strong {
		display: block;
		color: var(--label);
		font-size: 1.0625rem;
		font-weight: 550;
		letter-spacing: -0.02em;
	}
	.file-storage-summary span {
		font-size: var(--text-xs);
	}
	.file-toolbar {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 14px 18px;
		border-bottom: 1px solid var(--separator);
	}
	.file-search {
		display: flex;
		align-items: center;
		gap: 12px;
		flex: 1;
		color: var(--secondary);
	}
	.file-search input {
		border: 0;
		background: transparent;
		min-width: 0;
		width: 100%;
		padding: 7px 0;
	}
	.collection-input {
		padding: 7px 10px;
		max-width: 190px;
	}
	.file-name-cell {
		display: flex;
		align-items: center;
		gap: 12px;
	}
	.file-symbol {
		display: grid;
		place-items: center;
		width: 35px;
		height: 40px;
		border: 1px solid var(--separator);
		border-radius: var(--radius-md);
		background: var(--canvas);
		color: var(--secondary);
		flex-shrink: 0;
	}
	.file-name-cell strong {
		display: block;
		font-weight: 500;
		white-space: nowrap;
	}
	.file-name-cell div > span {
		display: block;
		color: var(--secondary);
		font-size: var(--text-xs);
		margin-top: 3px;
	}
	.collection-link {
		font-weight: 500;
	}
	.collection-link:hover {
		color: var(--accent);
	}
	.file-actions {
		display: flex;
		justify-content: flex-end;
		gap: 4px;
	}
	.file-pagination {
		display: flex;
		justify-content: space-between;
		align-items: center;
		padding: 10px 18px;
		border-top: 1px solid var(--separator);
		font-size: var(--text-xs);
		color: var(--secondary);
	}
	.file-pagination > div {
		display: flex;
		gap: 12px;
	}
	@media (max-width: 760px) {
		.file-toolbar {
			flex-wrap: wrap;
		}
		.file-search {
			flex-basis: 100%;
		}
		.collection-input {
			flex: 1;
			max-width: none;
		}
	}
</style>
