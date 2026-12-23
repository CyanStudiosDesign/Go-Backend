<script lang="ts">
	import { onMount } from 'svelte';
	import Modal from './Modal.svelte';
	import PrimaryKeyEditor from './PrimaryKeyEditor.svelte';
	import CollectionRulesEditor from './CollectionRulesEditor.svelte';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import ColumnTypeSelect from './ColumnTypeSelect.svelte';
	import { api } from '$lib/api';
	import { canonicalType } from '$lib/columnKind';
	import { collections } from '$lib/collections.svelte';
	import type { Column, DatabaseIndex, FieldPermission, DatabaseConstraint } from '$lib/types';
	let {
		table,
		columns,
		onclose,
		onchanged,
		ondeleted,
		onrenamed
	}: {
		table: string;
		columns: Column[];
		onclose: () => void;
		onchanged: () => void;
		ondeleted: () => void;
		onrenamed: (name: string) => void;
	} = $props();
	let current = $state(table),
		name = $state(table),
		error = $state(''),
		busy = $state(false);
	type Edit = {
		original: string;
		name: string;
		type: string;
		required: boolean;
		unique: boolean;
		default: string;
		read: string;
		write: string;
		owner_column: string;
	};
	let edits = $state<Edit[]>([]),
		newColumns = $state<Column[]>([]),
		indexes = $state<DatabaseIndex[]>([]),
		constraints = $state<DatabaseConstraint[]>([]);
	let indexName = $state(''),
		indexColumns = $state(''),
		indexUnique = $state(false),
		constraintText = $state(
			'{"name":"price_positive","kind":"check","check":{"column":"price","operator":">=","value":0}}'
		),
		editingConstraint = $state('');
	let confirmation = $state<{ title: string; action: () => Promise<void> } | null>(null);
	let section = $state<'columns' | 'relationships' | 'advanced'>('columns');
	const rules = ['inherit', 'public', 'authenticated', 'owner', 'admin'];
	async function reload() {
		const [cols, idx, cons, fields] = await Promise.all([
			api.getColumns(current),
			api.getIndexes(current),
			api.getConstraints(current),
			api.getFieldPermissions(current)
		]);
		indexes = idx;
		constraints = cons;
		edits = cols
			.map((c) => {
				const p = fields.find((p) => p.column === c.name);
				return {
					original: c.name,
					name: c.name,
					type: canonicalType(c.type),
					required: !!c.required,
					unique: !!c.unique,
					default: c.default ?? '',
					read: p?.read ?? 'inherit',
					write: p?.write ?? 'inherit',
					owner_column: p?.owner_column ?? ''
				};
			});
	}
	onMount(() => {
		reload().catch((e) => (error = e.message));
	});
	async function run(action: () => Promise<unknown>) {
		busy = true;
		error = '';
		try {
			await action();
			await reload();
			onchanged();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Operation failed';
		} finally {
			busy = false;
			confirmation = null;
		}
	}
	async function saveColumn(c: Edit) {
		await run(() =>
			api.updateColumn(current, c.original, {
				name: c.name,
				...(canonicalType(columns.find((col) => col.name === c.original)?.type ?? '') === c.type
					? {}
					: { type: c.type }),
				required: c.required,
				unique: c.unique,
				...(c.default.trim() ? { default: c.default } : { drop_default: true })
			})
		);
	}
	async function rename() {
		await run(async () => {
			await api.renameTable(current, name.trim());
			current = name.trim();
			await collections.refresh();
			onrenamed(current);
		});
	}
	function editConstraint(c: DatabaseConstraint) {
		const { definition, ...rest } = c;
		constraintText = JSON.stringify(rest, null, 2);
		editingConstraint = c.name;
	}
</script>

<Modal title={`Manage ${current}`} {onclose} width="max-w-4xl">
	<div class="editor-stack manage-collection">
		<div class="flex gap-2">
			<input
				aria-label="Collection name"
				bind:value={name}
				class="rounded border p-2 text-sm"
			/><button disabled={busy || name === current} onclick={rename}>Rename collection</button>
		</div>
		<p class="text-xs text-gray-500">
			Generated id is shown for clarity; its internal locator cannot be changed on an existing table.
			Other columns support the full PostgreSQL type list. Defaults accept SQL literals ('draft', 0,
			true), now(), CURRENT_DATE, or gen_random_uuid().
		</p>
		<div class="editor-tabs" role="group" aria-label="Collection settings section">
			<button
				class="btn"
				class:primary={section === 'columns'}
				onclick={() => (section = 'columns')}>Columns</button
			>
			<button
				class="btn"
				class:primary={section === 'relationships'}
				onclick={() => (section = 'relationships')}>Relationships & rules</button
			>
			<button
				class="btn"
				class:primary={section === 'advanced'}
				onclick={() => (section = 'advanced')}>Indexes & constraints</button
			>
		</div>
		{#if section === 'columns'}<PrimaryKeyEditor table={current} {columns} {onchanged} />
			{#each edits as c (c.original)}<div class="editor-section">
					<div class="flex flex-wrap items-center gap-2">
						<input
							aria-label="Column name"
							bind:value={c.name}
							class="min-w-0 flex-1 rounded border p-2 text-sm"
						/><ColumnTypeSelect bind:value={c.type} disabled={c.original === 'id'} /><button
							disabled={busy || c.original === 'id'}
							onclick={() => saveColumn(c)}>Save column</button
						><button
							class="text-red-600"
							disabled={busy || c.original === 'id'}
							onclick={() =>
								(confirmation = {
									title: `Delete column ${c.original}?`,
									action: async () => {
										await api.deleteColumn(current, c.original);
									}
								})}>Remove</button
						>
					</div>
					<div class="editor-checks">
						<label
							><input type="checkbox" bind:checked={c.required} disabled={c.type === 'FILE'} /> Required
							(not NULL)</label
						><label><input type="checkbox" bind:checked={c.unique} /> Unique</label><label
							>Default <input
								bind:value={c.default}
								disabled={c.type === 'FILE'}
								placeholder="No default"
								class="rounded border p-1 font-mono"
							/></label
						>
					</div>
					<details class="text-xs">
						<summary>Field permissions</summary>
						<div class="mt-2 flex flex-wrap gap-3">
							<label
								>Read <select bind:value={c.read}
									>{#each rules as rule}<option>{rule}</option>{/each}</select
								></label
							><label
								>Write <select bind:value={c.write}
									>{#each rules as rule}<option>{rule}</option>{/each}</select
								></label
							>{#if c.read === 'owner' || c.write === 'owner'}<label
									>Owner column <select bind:value={c.owner_column}
										><option value="">Choose</option>{#each columns as col}<option value={col.name}
												>{col.name}</option
											>{/each}</select
									></label
								>{/if}<button
								disabled={busy}
								onclick={() =>
									run(() =>
										api.setFieldPermission(current, c.original, {
											column: c.original,
											read: c.read,
											write: c.write,
											owner_column: c.owner_column
										})
									)}>Save permissions</button
							>
						</div>
						<p class="mt-2 text-gray-500">
							Field rules further restrict collection access. Owner writes require the collection
							operation's owner rule on the same column.
						</p>
					</details>
				</div>{/each}
			<div class="space-y-2">
				<h3 class="text-sm font-medium">Add columns</h3>
				{#each newColumns as c, i}<div class="flex flex-wrap gap-2 text-xs">
						<input
							aria-label="New column name"
							bind:value={c.name}
							placeholder="Column name"
							class="rounded border p-1"
						/><ColumnTypeSelect bind:value={c.type} /><label
							><input type="checkbox" bind:checked={c.required} /> Required</label
						><label><input type="checkbox" bind:checked={c.unique} /> Unique</label><input
							aria-label="Default"
							bind:value={c.default}
							placeholder="SQL default"
							class="rounded border p-1"
						/><button onclick={() => (newColumns = newColumns.filter((_, n) => n !== i))}
							>Remove</button
						>
					</div>{/each}<button
					onclick={() => (newColumns = [...newColumns, { name: '', type: 'TEXT', default: '' }])}
					>+ Add column</button
				>{#if newColumns.length}<button
						class="ml-4"
						disabled={busy}
						onclick={() =>
							run(async () => {
								await api.addColumns(
									current,
									newColumns.map((c) => ({ ...c, default: c.default?.trim() || undefined }))
								);
								newColumns = [];
							})}>Save new columns</button
					>{/if}
			</div>
		{:else if section === 'relationships'}
			<CollectionRulesEditor
				table={current}
				{columns}
				onchanged={() => {
					reload().catch((e) => (error = e.message));
					onchanged();
				}}
			/>
		{:else}
			<details class="editor-section">
				<summary>Indexes</summary>
				<div class="mt-2 space-y-2 text-xs">
					{#each indexes as index}<div class="flex justify-between gap-2">
							<span
								>{index.name} ({index.columns.join(', ')}) {index.unique ? 'UNIQUE' : ''}
								{index.constraint ? '· constraint' : ''}</span
							>{#if !index.constraint && !index.primary}<button
									class="text-red-600"
									disabled={busy}
									onclick={() =>
										(confirmation = {
											title: `Drop index ${index.name}?`,
											action: async () => {
												await api.deleteIndex(current, index.name);
											}
										})}>Drop</button
								>{/if}
						</div>{/each}
					<div class="flex flex-wrap gap-2">
						<input
							aria-label="Index name"
							bind:value={indexName}
							placeholder="Index name"
							class="rounded border p-1"
						/><input
							aria-label="Index columns"
							bind:value={indexColumns}
							placeholder="column_a, column_b"
							class="rounded border p-1"
						/><label><input type="checkbox" bind:checked={indexUnique} /> Unique</label><button
							disabled={busy}
							onclick={() =>
								run(() =>
									api.createIndex(current, {
										name: indexName,
										columns: indexColumns.split(',').map((s) => s.trim()),
										unique: indexUnique
									})
								)}>Create index</button
						>
					</div>
				</div>
			</details>
			<details>
				<summary>Advanced constraints · unique, foreign keys, checks</summary>
				<div class="mt-2 space-y-2 text-xs">
					{#each constraints as c}<div class="flex flex-wrap justify-between gap-2">
							<code>{c.name}: {c.definition}</code>{#if c.kind !== 'primary_key'}<div>
									<button disabled={busy} onclick={() => editConstraint(c)}>Edit</button><button
										class="ml-3 text-red-600"
										disabled={busy}
										onclick={() =>
											(confirmation = {
												title: `Drop constraint ${c.name}?`,
												action: async () => {
													await api.deleteConstraint(current, c.name);
												}
											})}>Drop</button
									>
								</div>{/if}
						</div>{/each}
					<p>
						Unique: kind="unique", columns=["email"]. Foreign key: kind="foreign_key",
						columns=["category_id"], reference_table="categories", reference_columns=["id"],
						on_delete="RESTRICT". Checks use a column, comparison operator, and literal value.
					</p>
					<textarea
						aria-label="Constraint JSON"
						bind:value={constraintText}
						rows="6"
						class="w-full rounded border p-2 font-mono"></textarea><button
						disabled={busy}
						onclick={() =>
							run(async () => {
								await api.saveConstraint(current, JSON.parse(constraintText), editingConstraint);
								editingConstraint = '';
							})}>{editingConstraint ? `Replace ${editingConstraint}` : 'Add constraint'}</button
					>{#if editingConstraint}<button class="ml-3" onclick={() => (editingConstraint = '')}
							>Cancel edit</button
						>{/if}
				</div>
			</details>
		{/if}
		{#if error}<p class="rounded bg-red-50 p-2 text-sm text-red-700">{error}</p>{/if}
		<button
			class="text-sm text-red-600"
			disabled={busy}
			onclick={() =>
				(confirmation = {
					title: `Delete collection ${current}?`,
					action: async () => {
						await api.deleteTable(current);
						await collections.refresh();
						ondeleted();
					}
				})}>Delete collection</button
		>
	</div></Modal
>
{#if confirmation}<ConfirmDialog
		title={confirmation.title}
		message="This immediately changes the database and cannot be undone."
		onconfirm={() => {
			const action = confirmation!.action;
			run(action);
		}}
		oncancel={() => (confirmation = null)}
	/>{/if}

<style>
	.manage-collection :global(input:not([type='checkbox'])),
	.manage-collection :global(select) {
		min-height: 40px;
		padding: 9px 11px;
		border-radius: 8px;
	}
	.manage-collection :global(details > summary) {
		cursor: pointer;
		font-size: 14px;
		font-weight: 500;
		padding: 8px 0;
	}
	.manage-collection :global(label) {
		line-height: 1.6;
	}
	.manage-collection :global(input[placeholder='No default']) {
		min-width: 230px;
		margin-left: 10px;
	}
	.manage-collection :global(button) {
		font-size: 13px;
	}
</style>
