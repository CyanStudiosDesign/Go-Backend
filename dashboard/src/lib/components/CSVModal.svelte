<script lang="ts">
	import Modal from './Modal.svelte';
	import { api } from '$lib/api';
	let {
		collection,
		onclose,
		onimported
	}: { collection: string; onclose: () => void; onimported: () => void } = $props();
	let file = $state<File | null>(null),
		busy = $state(false),
		error = $state(''),
		success = $state('');
	async function upload() {
		if (!file) return;
		busy = true;
		error = '';
		success = '';
		try {
			if (file.size > 5 * 1024 * 1024) throw Error('Choose a CSV smaller than 5 MiB.');
			const r = await api.importCSV(collection, await file.text());
			success = `Imported ${r.imported} records.`;
			onimported();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Import failed';
		} finally {
			busy = false;
		}
	}
</script>

<Modal title="Import / export CSV" {onclose} width="max-w-xl"
	><div class="editor-stack">
		<section class="editor-section">
			<h3>Import records</h3>
			<p>
				Header names must match columns. Remove id and FILE columns. Use \N for NULL and \D to use a
				default. Up to 1,000 rows and 5 MiB; the whole import rolls back if a row fails. Validation
				and CRUD hooks run.
			</p>
			<label class="editor-label"
				>CSV file<input
					type="file"
					accept=".csv,text/csv"
					onchange={(e) => (file = e.currentTarget.files?.[0] ?? null)}
				/></label
			><button class="btn primary" disabled={!file || busy} onclick={upload}
				>{busy ? 'Importing…' : 'Import CSV'}</button
			>
		</section>
		<section class="editor-section">
			<h3>Export records</h3>
			<p>
				Exports up to 10,000 records. Spreadsheet-safe export prefixes formula-like values. Raw
				export preserves values; open it only in trusted tools.
			</p>
			<div class="editor-checks">
				<a class="btn" href={api.csvURL(collection)} download>Export spreadsheet-safe CSV</a><a
					class="text-link"
					href={api.csvURL(collection, true)}
					download>Export raw CSV</a
				>
			</div>
		</section>
		{#if error}<p class="notice" role="alert">{error}</p>{/if}{#if success}<p role="status">
				{success}
			</p>{/if}
	</div></Modal
>
