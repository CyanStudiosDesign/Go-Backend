<script lang="ts">
	import Modal from './Modal.svelte';
	import { api } from '$lib/api';
	let { collection, onclose, onimported }: { collection: string; onclose: () => void; onimported: () => void } = $props();
	let source = $state('[\n  {}\n]'), mode = $state<'insert' | 'upsert'>('insert'), conflict = $state(''), busy = $state(false), error = $state(''), success = $state('');
	async function upload() {
		busy = true; error = ''; success = '';
		try {
			const parsed = JSON.parse(source);
			if (!Array.isArray(parsed)) throw Error('JSON must be an array of records.');
			if (parsed.length > 5000) throw Error('JSON imports are limited to 5,000 records.');
			const result = await api.importJSON(collection, parsed, mode, conflict.split(',').map((v) => v.trim()).filter(Boolean));
			success = `Imported ${result.imported} records.`; onimported();
		} catch (e) { error = e instanceof Error ? e.message : 'Import failed'; } finally { busy = false; }
	}
</script>
<Modal title="Import JSON records" {onclose} width="max-w-xl">
	<div class="editor-stack">
		<p>Paste an array of JSON objects. Each key must match a collection column. Up to 5,000 records; validation and hooks still run.</p>
		<textarea class="json-input" bind:value={source} aria-label="JSON records" spellcheck="false"></textarea>
		<label class="editor-label">Mode<select bind:value={mode}><option value="insert">Insert</option><option value="upsert">Upsert</option></select></label>
		{#if mode === 'upsert'}<label class="editor-label">Conflict columns<input bind:value={conflict} placeholder="id" /></label>{/if}
		<button class="btn primary" disabled={busy} onclick={upload}>{busy ? 'Importing…' : 'Import JSON'}</button>
		{#if error}<p class="notice" role="alert">{error}</p>{/if}{#if success}<p role="status">{success}</p>{/if}
	</div>
</Modal>
<style>.json-input{min-height:260px;width:100%;resize:vertical;font:13px/1.6 var(--font-mono);padding:12px;border:1px solid var(--separator);border-radius:10px;background:var(--canvas);color:var(--primary)}</style>
