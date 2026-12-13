<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import Modal from '$lib/components/Modal.svelte';
	import { collections } from '$lib/collections.svelte';
	import type { AuditEntry } from '$lib/types';
	let items = $state<AuditEntry[]>([]),
		page = $state(1),
		collection = $state(''),
		error = $state(''),
		busy = $state(false),
		preview = $state<{ entry: AuditEntry; latest_id: number } | null>(null),
		target = $state<'before' | 'after'>('before');
	async function load() {
		busy = true;
		try {
			items = await api.audit(page, collection);
		} catch (e) {
			error = e instanceof Error ? e.message : 'Load failed';
		} finally {
			busy = false;
		}
	}
	onMount(load);
	async function inspect(item: AuditEntry) {
		error = '';
		try {
			preview = await api.auditDetail(item.id);
			target = item.before_data ? 'before' : 'after';
		} catch (e) {
			error = e instanceof Error ? e.message : 'Unable to load history';
		}
	}
	async function restore() {
		if (!preview) return;
		busy = true;
		try {
			await api.restoreAudit(preview.entry.id, target, preview.latest_id);
			preview = null;
			await load();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Restore failed';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Audit history · Cyan</title></svelte:head>
<div class="page-container editor-stack">
	<header class="page-header">
		<div>
			<p class="eyebrow">Accountability</p>
			<h1 class="page-title mt-2">Audit history</h1>
			<p class="page-description">See who changed a record and recover a previous snapshot.</p>
		</div>
		<div class="flex gap-3">
			<select
				class="rounded border p-2 text-sm"
				aria-label="Audit collection"
				bind:value={collection}
				onchange={() => {
					page = 1;
					load();
				}}
				><option value="">All collections</option>{#each collections.tables as table}<option
						>{table}</option
					>{/each}</select
			><button class="btn" onclick={load}>Refresh</button>
		</div>
	</header>
	{#if error}<p class="notice" role="alert">{error}</p>{/if}
	<section class="panel overflow-x-auto">
		<table class="data-grid">
			<thead
				><tr
					><th>When</th><th>Collection</th><th>Record</th><th>Change</th><th>Actor</th><th
						>Details</th
					></tr
				></thead
			><tbody
				>{#each items as item}<tr
						><td>{new Date(item.created_at).toLocaleString()}</td><td>{item.table_name}</td><td
							>#{item.record_id}</td
						><td>{item.operation}</td><td class="font-mono text-xs">{item.actor}</td><td
							><button class="btn" onclick={() => inspect(item)}>Inspect / restore</button></td
						></tr
					>{/each}</tbody
			>
		</table>
		{#if !items.length}<p class="p-8 text-sm text-gray-500">
				New record changes will appear here. Passwords and tokens are excluded.
			</p>{/if}
	</section>
	<div class="editor-actions">
		<button
			class="btn"
			disabled={page === 1 || busy}
			onclick={() => {
				page--;
				load();
			}}>Previous</button
		><span class="text-sm">Page {page}</span><button
			class="btn"
			disabled={items.length < 50 || busy}
			onclick={() => {
				page++;
				load();
			}}>Next</button
		>
	</div>
</div>
{#if preview}<Modal
		title={`Record #${preview.entry.record_id} · ${preview.entry.table_name}`}
		onclose={() => (preview = null)}
		width="max-w-4xl"
		><div class="editor-stack">
			{#if error}<p class="notice" role="alert">{error}</p>{/if}
			<p class="field-help">
				Restoration applies the selected snapshot through validation and hooks. Uploaded bytes,
				redacted secrets and cascaded changes require a full backup restore.
			</p>
			<div class="editor-grid">
				<div>
					<h3 class="mb-3 text-sm font-semibold">Before</h3>
					<pre class="overflow-auto rounded border p-4 text-xs">{JSON.stringify(
							preview.entry.before_data,
							null,
							2
						)}</pre>
				</div>
				<div>
					<h3 class="mb-3 text-sm font-semibold">After</h3>
					<pre class="overflow-auto rounded border p-4 text-xs">{JSON.stringify(
							preview.entry.after_data,
							null,
							2
						)}</pre>
				</div>
			</div>
			<label class="editor-label"
				>Snapshot to restore<select bind:value={target}
					>{#if preview.entry.before_data}<option value="before">Before this change</option
						>{/if}{#if preview.entry.after_data}<option value="after">After this change</option
						>{/if}</select
				></label
			>
			<div class="editor-actions">
				<button class="btn" onclick={() => (preview = null)}>Cancel</button><button
					class="btn primary"
					disabled={busy || preview.latest_id < 1}
					onclick={restore}>{busy ? 'Restoring…' : 'Restore selected snapshot'}</button
				>
			</div>
		</div></Modal
	>{/if}
