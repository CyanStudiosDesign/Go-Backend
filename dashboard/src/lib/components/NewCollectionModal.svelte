<script lang="ts">
	import Modal from './Modal.svelte';
	import Icon from './Icon.svelte';
	import ColumnTypeSelect from './ColumnTypeSelect.svelte';
	import { api, ApiError } from '$lib/api';
	import { collections } from '$lib/collections.svelte';
	import type { Column } from '$lib/types';

	let { onclose, oncreated }: { onclose: () => void; oncreated: (name: string) => void } = $props();

	let name = $state('');
	let cols = $state<Column[]>([{ name: '', type: 'TEXT' }]);
	let error = $state('');
	let busy = $state(false);

	function addColumn() {
		cols = [...cols, { name: '', type: 'TEXT' }];
	}

	function removeColumn(index: number) {
		cols = cols.filter((_, i) => i !== index);
	}

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		error = '';

		const columns = cols.filter((c) => c.name.trim() !== '');
		if (!name.trim() || columns.length === 0) {
			error = 'A table name and at least one column are required.';
			return;
		}

		busy = true;
		try {
			await api.createTable(
				name.trim(),
				columns.map((c) => ({ ...c, default: c.default?.trim() || undefined }))
			);
			await collections.refresh();
			oncreated(name.trim());
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
		} finally {
			busy = false;
		}
	}
</script>

<Modal title="New collection" {onclose} width="max-w-lg">
	<form onsubmit={submit} class="space-y-4">
		<label class="block">
			<span class="mb-1 block text-sm font-medium text-gray-700">Name</span>
			<input
				bind:value={name}
				required
				placeholder="e.g. posts"
				class="w-full rounded-lg border border-gray-300 px-3 py-2 text-sm focus:border-gray-900 focus:outline-none"
			/>
		</label>

		<div>
			<span class="mb-1 block text-sm font-medium text-gray-700">Columns</span>
			<p class="mb-2 text-xs text-gray-500">An "id" column is added automatically.</p>
			<div class="space-y-2">
				{#each cols as col, i (i)}
					<div class="flex items-center gap-2">
						<input
							bind:value={col.name}
							placeholder="column name"
							class="flex-1 rounded-lg border border-gray-300 px-3 py-1.5 text-sm focus:border-gray-900 focus:outline-none"
						/>
						<ColumnTypeSelect bind:value={col.type} />
						<button
							type="button"
							onclick={() => removeColumn(i)}
							class="rounded p-1.5 text-gray-400 hover:bg-gray-100 hover:text-red-600"
							aria-label="Remove column"
						>
							<Icon name="close" class="h-4 w-4" />
						</button>
					</div>
					<div class="flex flex-wrap gap-3 text-xs">
						<label><input type="checkbox" bind:checked={col.required} /> Required (not NULL)</label
						><label><input type="checkbox" bind:checked={col.unique} /> Unique</label><input
							aria-label="Default"
							bind:value={col.default}
							placeholder="SQL default (optional)"
							class="rounded border p-1"
						/>
					</div>
				{/each}
			</div>
			<button
				type="button"
				onclick={addColumn}
				class="mt-2 text-sm font-medium text-gray-700 hover:text-gray-900"
			>
				+ Add column
			</button>
		</div>

		{#if error}
			<p class="rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</p>
		{/if}

		<div class="flex justify-end gap-2 pt-2">
			<button
				type="button"
				onclick={onclose}
				class="rounded-lg border border-gray-300 px-3 py-1.5 text-sm font-medium text-gray-700 hover:bg-gray-50"
			>
				Cancel
			</button>
			<button
				type="submit"
				disabled={busy}
				class="rounded-lg bg-primary px-3 py-1.5 text-sm font-medium text-primary-fg hover:bg-primary-hover disabled:opacity-50"
			>
				{busy ? 'Creating...' : 'Create'}
			</button>
		</div>
	</form>
</Modal>
