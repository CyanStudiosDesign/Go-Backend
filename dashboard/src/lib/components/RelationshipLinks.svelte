<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import RecordPicker from './RecordPicker.svelte';
	import type { Relationship, Row } from '$lib/types';
	let { collection, id }: { collection: string; id: number } = $props();
	let relationships = $state<Relationship[]>([]),
		selected = $state(''),
		recordID = $state(''),
		linked = $state<Row[]>([]),
		busy = $state(false),
		error = $state('');
	const current = $derived(relationships.find((r) => r.name === selected));
	onMount(async () => {
		try {
			relationships = (await api.relationships(collection)).filter((r) => r.through);
		} catch (e) {
			error = e instanceof Error ? e.message : 'Relationships unavailable';
		}
	});
	async function load() {
		error = '';
		linked = [];
		if (!selected) return;
		try {
			const row = await api.expanded(collection, id, selected);
			linked = ((row.expand as Record<string, unknown>)?.[selected] ?? []) as Row[];
		} catch (e) {
			error = e instanceof Error ? e.message : 'Unable to load links';
		}
	}
	async function change(action: 'connect' | 'disconnect', targetID: number) {
		busy = true;
		error = '';
		try {
			await api.linkRows(collection, id, selected, action, [targetID]);
			recordID = '';
			await load();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Link change failed';
		} finally {
			busy = false;
		}
	}
</script>

{#if relationships.length}<section class="editor-section">
		<h3>Many-to-many connections</h3>
		<p>
			Links are stored in a junction collection. Its permissions and hooks apply to every change.
		</p>
		<label class="editor-label"
			>Relationship<select bind:value={selected} onchange={load}
				><option value="">Choose relationship</option>{#each relationships as r}<option
						value={r.name}>{r.target} · through {r.through}</option
					>{/each}</select
			></label
		>{#if current}<RecordPicker collection={current.target} bind:value={recordID} /><button
				type="button"
				class="btn"
				disabled={busy || !recordID}
				onclick={() => change('connect', Number(recordID))}>Connect record</button
			>
			<div class="editor-stack">
				{#each linked as row}<div class="flex items-center justify-between gap-3">
						<a
							class="text-link"
							href={`/collections/${encodeURIComponent(current.target)}?filter=${encodeURIComponent(JSON.stringify({ id: { eq: row.id } }))}`}
							>#{row.id} · {String(row.name ?? row.title ?? row.email ?? current.target)}</a
						><button
							type="button"
							class="btn"
							disabled={busy}
							onclick={() => change('disconnect', Number(row.id))}>Disconnect</button
						>
					</div>{/each}{#if !linked.length}<p class="field-help">No connected records.</p>{/if}
			</div>{/if}{#if error}<p class="notice" role="alert">{error}</p>{/if}
	</section>{/if}
