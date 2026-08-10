<script lang="ts">
	import Modal from './Modal.svelte';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import ColumnTypeSelect from './ColumnTypeSelect.svelte';
	import Icon from './Icon.svelte';
	import { api, ApiError } from '$lib/api';
	import { canonicalType } from '$lib/columnKind';
	import { collections } from '$lib/collections.svelte';
	import type { Column } from '$lib/types';

	let {
		table,
		columns,
		onclose,
		onchanged,
		ondeleted
	}: {
		table: string;
		columns: Column[];
		onclose: () => void;
		onchanged: () => void;
		ondeleted: () => void;
	} = $props();

	// Local editable copy, keyed by the column's current (server) name.
	// Best-effort type: information_schema doesn't report VARCHAR/NUMERIC's
	// size/precision, so re-enter it if changing a sized column's type.
	let edits = $state(
		Object.fromEntries(
			columns
				.filter((c) => c.name !== 'id')
				.map((c) => [c.name, { name: c.name, type: canonicalType(c.type) }])
		)
	);

	let newColumns = $state<Column[]>([]);
	let error = $state('');
	let busy = $state(false);
	let confirmingDeleteTable = $state(false);

	function addNewColumnRow() {
		newColumns = [...newColumns, { name: '', type: 'TEXT' }];
	}

	function removeNewColumnRow(index: number) {
		newColumns = newColumns.filter((_, i) => i !== index);
	}

	async function saveColumn(originalName: string) {
		error = '';
		const edit = edits[originalName];

		busy = true;
		try {
			await api.updateColumn(table, originalName, { name: edit.name, type: edit.type });
			onchanged();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
		} finally {
			busy = false;
		}
	}

	async function saveNewColumns() {
		error = '';
		const toAdd = newColumns.filter((c) => c.name.trim() !== '');
		if (toAdd.length === 0) return;

		busy = true;
		try {
			await api.addColumns(table, toAdd);
			newColumns = [];
			onchanged();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
		} finally {
			busy = false;
		}
	}

	async function deleteTable() {
		busy = true;
		try {
			await api.deleteTable(table);
			await collections.refresh();
			ondeleted();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
			busy = false;
		}
	}
</script>

<Modal title={`Edit "${table}"`} {onclose} width="max-w-lg">
	<div class="space-y-5">
		<div>
			<span class="mb-2 block text-sm font-medium text-gray-700">Columns</span>
			<div class="space-y-2">
				<div class="px-1 text-xs text-gray-400">id (auto-generated, not editable)</div>
				{#each Object.keys(edits) as originalName (originalName)}
					<div class="flex items-center gap-2">
						<input
							bind:value={edits[originalName].name}
							class="flex-1 rounded-lg border border-gray-300 px-3 py-1.5 text-sm focus:border-gray-900 focus:outline-none"
						/>
						<ColumnTypeSelect bind:value={edits[originalName].type} />
						<button
							type="button"
							onclick={() => saveColumn(originalName)}
							disabled={busy}
							class="rounded-lg border border-gray-300 px-2.5 py-1.5 text-xs font-medium text-gray-700 hover:bg-gray-50 disabled:opacity-50"
						>
							Save
						</button>
					</div>
				{/each}
			</div>
		</div>

		<div>
			<span class="mb-2 block text-sm font-medium text-gray-700">Add columns</span>
			<div class="space-y-2">
				{#each newColumns as col, i (i)}
					<div class="flex items-center gap-2">
						<input
							bind:value={col.name}
							placeholder="column name"
							class="flex-1 rounded-lg border border-gray-300 px-3 py-1.5 text-sm focus:border-gray-900 focus:outline-none"
						/>
						<ColumnTypeSelect bind:value={col.type} />
						<button
							type="button"
							onclick={() => removeNewColumnRow(i)}
							class="rounded p-1.5 text-gray-400 hover:bg-gray-100 hover:text-red-600"
							aria-label="Remove"
						>
							<Icon name="close" class="h-4 w-4" />
						</button>
					</div>
				{/each}
			</div>
			<div class="mt-2 flex gap-3">
				<button
					type="button"
					onclick={addNewColumnRow}
					class="text-sm font-medium text-gray-700 hover:text-gray-900"
				>
					+ Add column
				</button>
				{#if newColumns.length > 0}
					<button
						type="button"
						onclick={saveNewColumns}
						disabled={busy}
						class="text-sm font-medium text-gray-900 hover:underline disabled:opacity-50"
					>
						Save new columns
					</button>
				{/if}
			</div>
		</div>

		{#if error}
			<p class="rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</p>
		{/if}

		<div class="border-t border-gray-200 pt-4">
			<button
				type="button"
				onclick={() => (confirmingDeleteTable = true)}
				class="text-sm font-medium text-red-600 hover:text-red-700"
			>
				Delete this collection
			</button>
		</div>
	</div>
</Modal>

{#if confirmingDeleteTable}
	<ConfirmDialog
		title={`Delete "${table}"`}
		message="This deletes the table and all its data. This can't be undone."
		onconfirm={deleteTable}
		oncancel={() => (confirmingDeleteTable = false)}
	/>
{/if}
