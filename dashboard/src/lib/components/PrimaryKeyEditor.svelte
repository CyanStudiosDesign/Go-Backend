<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import type { Column } from '$lib/types';
	let { table, columns, onchanged }: { table: string; columns: Column[]; onchanged: () => void } =
		$props();
	let selected = $state<string[]>([]),
		error = $state(''),
		busy = $state(false),
		saved = $state('');
	onMount(async () => {
		try {
			selected = (await api.primaryKey(table)).columns;
		} catch (e) {
			error = e instanceof Error ? e.message : 'Unable to load primary key';
		}
	});
	async function save() {
		busy = true;
		error = '';
		saved = '';
		try {
			await api.setPrimaryKey(table, selected);
			saved = 'Primary key updated.';
			onchanged();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Primary key update failed';
		} finally {
			busy = false;
		}
	}
</script>

<section class="editor-section">
	<h3>Primary key</h3>
	<p>
		Choose one or more integer, UUID or text columns. Existing values must be non-null and unique
		together. Cyan retains id as a unique internal locator for existing APIs, files and history;
		custom keys work through the SDK’s by-key helpers.
	</p>
	<div class="editor-checks">
		{#each columns.filter((c) => /INT|UUID|TEXT|CHAR/i.test(c.type) && c.type !== 'FILE') as c}<label
				><input
					type="checkbox"
					checked={selected.includes(c.name)}
					onchange={(e) =>
						(selected = e.currentTarget.checked
							? [...selected, c.name]
							: selected.filter((n) => n !== c.name))}
				/>{c.name}</label
			>{/each}
	</div>
	<button type="button" class="btn" disabled={busy || !selected.length} onclick={save}
		>{busy ? 'Updating…' : 'Save primary key'}</button
	>{#if error}<p class="notice" role="alert">{error}</p>{/if}{#if saved}<p role="status">
			{saved}
		</p>{/if}
</section>
