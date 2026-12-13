<script lang="ts">
	import Modal from './Modal.svelte';
	import RecordPicker from './RecordPicker.svelte';
	import { api } from '$lib/api';
	import { collections } from '$lib/collections.svelte';
	import type { Column } from '$lib/types';
	let { onclose, onsaved }: { onclose: () => void; onsaved: () => void } = $props();
	let collection = $state(''),
		column = $state(''),
		record = $state(''),
		columns = $state<Column[]>([]),
		file = $state<File | null>(null),
		busy = $state(false),
		error = $state('');
	async function selectCollection() {
		error = '';
		record = '';
		try {
			columns = await api.getColumns(collection);
			column = columns.find((c) => c.type === 'FILE')?.name ?? '';
		} catch (e) {
			error = e instanceof Error ? e.message : 'Load failed';
		}
	}
	async function upload(e: SubmitEvent) {
		e.preventDefault();
		if (!file) return;
		busy = true;
		try {
			await api.uploadFile(collection, Number(record), column, file);
			onsaved();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Upload failed';
		} finally {
			busy = false;
		}
	}
</script>

<Modal title="Upload file" {onclose} width="max-w-2xl"
	><form class="editor-stack" onsubmit={upload}>
		<p class="field-help">
			Choose the record and file field that will own this upload. Uploading replaces that field’s
			current file.
		</p>
		<div class="editor-grid">
			<label class="editor-label"
				>Collection<select bind:value={collection} onchange={selectCollection}
					><option value="">Choose collection</option>{#each collections.tables as table}<option
							>{table}</option
						>{/each}</select
				></label
			><label class="editor-label"
				>File field<select bind:value={column}
					><option value="">Choose file field</option
					>{#each columns.filter((c) => c.type === 'FILE') as c}<option value={c.name}
							>{c.name}</option
						>{/each}</select
				></label
			>
		</div>
		{#if collection && column}<RecordPicker {collection} bind:value={record} /><label
				class="editor-label"
				>File<input
					type="file"
					required
					accept={columns.find((c) => c.name === column)?.file?.mime_types.join(',')}
					onchange={(e) => (file = e.currentTarget.files?.[0] ?? null)}
				/></label
			>{:else if collection}<p class="field-help">
				Add a FILE column to this collection before uploading.
			</p>{/if}{#if error}<p class="notice" role="alert">{error}</p>{/if}
		<div class="editor-actions">
			<button type="button" class="btn" onclick={onclose}>Cancel</button><button
				type="submit"
				class="btn primary"
				disabled={busy || !file || !record || !column}>{busy ? 'Uploading…' : 'Upload file'}</button
			>
		</div>
	</form></Modal
>
