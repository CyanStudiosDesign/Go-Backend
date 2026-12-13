<script lang="ts">
	import Modal from './Modal.svelte';
	import Icon from './Icon.svelte';
	import ColumnTypeSelect from './ColumnTypeSelect.svelte';
	import { api } from '$lib/api';
	import { canonicalType } from '$lib/columnKind';
	import { collections } from '$lib/collections.svelte';
	import type { Column } from '$lib/types';
	let { onclose, oncreated }: { onclose: () => void; oncreated: (name: string) => void } = $props();
	type Draft = Column & { relatedTable: string; relatedColumn: string; onDelete: string };
	const draft = (): Draft => ({
		name: '',
		type: 'TEXT',
		relatedTable: '',
		relatedColumn: 'id',
		onDelete: 'NO ACTION'
	});
	let name = $state(''),
		cols = $state<Draft[]>([draft()]),
		timestamps = $state(true),
		busy = $state(false),
		error = $state('');
	let referenceColumns = $state<Record<string, Column[]>>({});
	async function chooseTarget(col: Draft) {
		try {
			if (col.relatedTable) {
				referenceColumns[col.relatedTable] = await api.getColumns(col.relatedTable);
				const id = referenceColumns[col.relatedTable].find((c) => c.name === 'id');
				if (id && col.relatedColumn === 'id') col.type = canonicalType(id.type);
			}
		} catch (e) {
			error = e instanceof Error ? e.message : 'Unable to load referenced columns';
		}
	}
	async function submit(event: SubmitEvent) {
		event.preventDefault();
		error = '';
		if (!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(name)) {
			error = 'Use a collection name with letters, numbers and underscores.';
			return;
		}
		const valid = cols.filter((c) => c.name.trim());
		const columns: Column[] = valid.map((c) => ({
			name: c.name.trim(),
			type: c.type,
			required: c.type === 'FILE' ? false : !!c.required,
			unique: !!c.unique,
			default: c.type === 'FILE' ? undefined : c.default?.trim() || undefined,
			reference: c.relatedTable
				? { table: c.relatedTable, column: c.relatedColumn, on_delete: c.onDelete }
				: undefined
		}));
		if (timestamps && !columns.some((c) => c.name === 'created_at'))
			columns.push({ name: 'created_at', type: 'TIMESTAMPTZ', required: true, default: 'now()' });
		busy = true;
		try {
			await api.createTable(name, columns);
			await collections.refresh();
			oncreated(name);
		} catch (e) {
			error = e instanceof Error ? e.message : 'Unable to create collection';
		} finally {
			busy = false;
		}
	}
</script>

<Modal title="New collection" {onclose} width="max-w-3xl">
	<form onsubmit={submit} class="editor-stack">
		<div class="editor-grid">
			<label class="editor-label"
				>Collection name<input
					bind:value={name}
					required
					placeholder="products"
					pattern="[a-zA-Z_][a-zA-Z0-9_]*"
				/><span class="field-help"
					>Available at /api/{name || 'collection_name'}. Access starts as admin-only.</span
				></label
			>
			<div class="editor-section">
				<h3>Built-in columns</h3>
				<p><strong>id</strong> · generated integer primary key</p>
				<label class="editor-checks"
					><input type="checkbox" bind:checked={timestamps} /> Add created_at with now()</label
				>
			</div>
		</div>
		<div class="flex items-center justify-between">
			<h3 class="text-sm font-semibold">Columns</h3>
			<button type="button" class="btn" onclick={() => (cols = [...cols, draft()])}
				>+ Add column</button
			>
		</div>
		{#each cols as col, i}<section class="editor-section">
				<div class="editor-grid">
					<label class="editor-label"
						>Column name<input
							bind:value={col.name}
							placeholder="name"
							aria-label={`Column ${i + 1} name`}
						/></label
					><label class="editor-label">Data type<ColumnTypeSelect bind:value={col.type} /></label>
				</div>
				<div class="editor-checks">
					<label
						><input type="checkbox" bind:checked={col.required} disabled={col.type === 'FILE'} /> Required</label
					><label><input type="checkbox" bind:checked={col.unique} /> Unique values</label><button
						class="icon-button ml-auto"
						type="button"
						aria-label={`Remove column ${i + 1}`}
						onclick={() => (cols = cols.filter((_, index) => index !== i))}
						><Icon name="trash" /></button
					>
				</div>
				{#if col.type !== 'FILE'}<label class="editor-label"
						>Default value<input
							bind:value={col.default}
							placeholder="None · e.g. 'draft', 0, true, now()"
							class="font-mono"
						/></label
					>
					<details>
						<summary class="text-sm">Connect to another collection</summary>
						<div class="editor-grid mt-4">
							<label class="editor-label"
								>Referenced collection<select
									bind:value={col.relatedTable}
									onchange={() => chooseTarget(col)}
									><option value="">No relationship</option
									>{#each collections.tables as table}<option value={table}>{table}</option
										>{/each}</select
								></label
							>{#if col.relatedTable}<label class="editor-label"
									>Referenced column<select
										bind:value={col.relatedColumn}
										onchange={() => {
											const target = referenceColumns[col.relatedTable]?.find(
												(c) => c.name === col.relatedColumn
											);
											if (target) col.type = canonicalType(target.type);
										}}
										>{#each (referenceColumns[col.relatedTable] ?? []).filter((c) => c.name === 'id' || c.unique) as c}<option
												value={c.name}>{c.name} · {c.type}</option
											>{/each}</select
									></label
								><label class="editor-label"
									>When referenced record is deleted<select bind:value={col.onDelete}
										>{#each ['NO ACTION', 'RESTRICT', 'CASCADE', 'SET NULL', 'SET DEFAULT'] as action}<option
												>{action}</option
											>{/each}</select
									></label
								>{/if}
						</div>
					</details>{/if}
			</section>{/each}
		{#if error}<p role="alert" class="notice">{error}</p>{/if}
		<div class="editor-actions">
			<button type="button" class="btn" onclick={onclose}>Cancel</button><button
				type="submit"
				class="btn primary"
				disabled={busy || !name}>{busy ? 'Creating…' : 'Create collection'}</button
			>
		</div>
	</form>
</Modal>
