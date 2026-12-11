<script lang="ts">
	import Modal from './Modal.svelte';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import { api, ApiError } from '$lib/api';
	import { kindOf, toInputValue, fromInputValue } from '$lib/columnKind';
	import type { Column, Row } from '$lib/types';

	let {
		collection,
		columns,
		record,
		onclose,
		onsaved,
		ondeleted
	}: {
		collection: string;
		columns: Column[];
		record: Row | null;
		onclose: () => void;
		onsaved: () => void;
		ondeleted: () => void;
	} = $props();

	const editable = columns.filter((c) => c.name !== 'id');

	let values = $state<Record<string, string>>(
		Object.fromEntries(
			editable.map((c) => [c.name, toInputValue(kindOf(c.type), record?.[c.name])])
		)
	);
	let modes = $state<Record<string, string>>(
		Object.fromEntries(
			editable.map((c) => [
				c.name,
				record
					? record[c.name] === null
						? 'null'
						: 'value'
					: c.default !== undefined
						? 'default'
						: !c.required
							? 'null'
							: 'value'
			])
		)
	);
	let pendingFiles = $state<Record<string, File>>({});
	let createdId = $state<number | null>(null);
	let error = $state('');
	let busy = $state(false);
	let confirmingDelete = $state(false);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		error = '';

		let payload: Row;
		try {
			payload = Object.fromEntries(
				editable
					.filter((c) => c.type !== 'FILE' && modes[c.name] !== 'default')
					.map((c) => [
						c.name,
						modes[c.name] === 'null' ? null : fromInputValue(kindOf(c.type), values[c.name])
					])
			);
		} catch {
			error = 'A field contains an invalid value. Check JSON and numeric inputs.';
			return;
		}

		busy = true;
		try {
			let id = (record?.id as number | undefined) ?? createdId;
			if (id) {
				if (Object.keys(payload).length) await api.updateRow(collection, id, payload);
			} else {
				id = (await api.addRow(collection, payload)).id;
				createdId = id;
			}
			for (const [column, file] of Object.entries(pendingFiles))
				await api.uploadFile(collection, id, column, file);
			onsaved();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
		} finally {
			busy = false;
		}
	}

	async function confirmDelete() {
		if (!record) return;

		busy = true;
		try {
			await api.deleteRow(collection, record.id as number);
			ondeleted();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
			busy = false;
		}
	}
</script>

<Modal title={record ? `Edit record #${record.id}` : 'New Record'} {onclose} width="max-w-lg">
	<form onsubmit={submit} class="space-y-3">
		{#each editable as col (col.name)}
			{@const kind = kindOf(col.type)}
			<div class="record-field">
				<span class="field-title"
					>{col.name}{#if col.required}<span class="required-label">Required</span>{/if}</span
				>

				{#if kind === 'file'}
					<input
						type="file"
						accept={col.file?.mime_types.join(',')}
						onchange={(event) => {
							const file = event.currentTarget.files?.[0];
							if (file) pendingFiles[col.name] = file;
						}}
						class="block w-full text-sm"
					/>
					<span class="mt-1 block text-xs text-gray-500"
						>{col.file?.protected ? 'Protected' : 'Public'} file · max {Math.round(
							(col.file?.max_bytes ?? 5242880) / 1048576
						)} MB</span
					>
					{#if record?.[col.name]}<a
							href={`/api/${encodeURIComponent(collection)}/${record.id}/files/${encodeURIComponent(col.name)}`}
							class="text-sm underline">Download current file</a
						><button
							type="button"
							class="ml-3 text-sm text-red-600"
							onclick={async () => {
								try {
									await api.deleteFile(collection, record!.id as number, col.name);
									onsaved();
								} catch (err) {
									error = err instanceof Error ? err.message : 'Unable to remove file';
								}
							}}>Remove file</button
						>{/if}
				{:else}
					<select
						aria-label={`${col.name} value mode`}
						bind:value={modes[col.name]}
						class="mb-2 rounded border p-1 text-xs"
						><option value="value">Value</option>{#if !col.required}<option value="null"
								>NULL</option
							>{/if}{#if !record && col.default !== undefined}<option value="default"
								>Default: {col.default}</option
							>{/if}</select
					>
					{#if modes[col.name] === 'value'}
						{#if kind === 'boolean'}
							<select
								aria-label={col.name}
								bind:value={values[col.name]}
								class="w-full rounded-lg border border-gray-300 px-3 py-2 text-sm focus:border-gray-900 focus:outline-none"
							>
								<option value="" disabled>Choose</option>
								<option value="true">True</option>
								<option value="false">False</option>
							</select>
						{:else if kind === 'json'}
							<textarea
								aria-label={col.name}
								bind:value={values[col.name]}
								rows="4"
								placeholder="{'{'} {'}'}"
								class="w-full rounded-lg border border-gray-300 px-3 py-2 font-mono text-sm focus:border-gray-900 focus:outline-none"
							></textarea>
						{:else if kind === 'date'}
							<input
								type="date"
								aria-label={col.name}
								bind:value={values[col.name]}
								class="w-full rounded-lg border border-gray-300 px-3 py-2 text-sm focus:border-gray-900 focus:outline-none"
							/>
						{:else if kind === 'timestamp'}
							<input
								type="datetime-local"
								aria-label={col.name}
								bind:value={values[col.name]}
								class="w-full rounded-lg border border-gray-300 px-3 py-2 text-sm focus:border-gray-900 focus:outline-none"
							/>
						{:else if kind === 'integer'}
							<input
								type="number"
								step="any"
								aria-label={col.name}
								bind:value={values[col.name]}
								class="w-full rounded-lg border border-gray-300 px-3 py-2 text-sm focus:border-gray-900 focus:outline-none"
							/>
						{:else}
							<input
								type="text"
								aria-label={col.name}
								bind:value={values[col.name]}
								class="w-full rounded-lg border border-gray-300 px-3 py-2 text-sm focus:border-gray-900 focus:outline-none"
							/>
						{/if}
					{/if}
				{/if}
			</div>
		{/each}

		{#if error}
			<p class="rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</p>
		{/if}

		<div class="flex items-center justify-between pt-2">
			<div>
				{#if record}
					<button
						type="button"
						onclick={() => (confirmingDelete = true)}
						class="text-sm font-medium text-red-600 hover:text-red-700"
					>
						Delete record
					</button>
				{/if}
			</div>
			<div class="flex gap-2">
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
					{busy ? 'Saving...' : 'Save'}
				</button>
			</div>
		</div>
	</form>
</Modal>

{#if confirmingDelete}
	<ConfirmDialog
		title="Delete record"
		message="This can't be undone."
		onconfirm={confirmDelete}
		oncancel={() => (confirmingDelete = false)}
	/>
{/if}

<style>
	.record-field {
		display: grid;
		grid-template-columns: 1fr auto;
		align-items: center;
		gap: 12px 16px;
		border-bottom: 1px solid var(--separator);
		padding: 8px 0 18px;
	}
	.record-field:last-of-type {
		border-bottom: 0;
	}
	.field-title {
		font-size: var(--text-sm);
		font-weight: 550;
		display: flex;
		align-items: center;
		gap: 8px;
	}
	.required-label {
		font-size: var(--text-xs);
		font-weight: 400;
		color: var(--secondary);
	}
	.record-field > select {
		font-size: var(--text-xs);
		min-height: 28px;
		margin: 0;
		background: var(--surface-secondary);
		max-width: 220px;
		padding: 4px 7px;
	}
	.record-field > input,
	.record-field > textarea,
	.record-field > a,
	.record-field > span:not(.field-title) {
		grid-column: 1/-1;
	}
	.record-field > input,
	.record-field > textarea {
		padding: 10px 12px;
		font-size: var(--text-sm);
	}
	.record-field > input[type='file'] {
		grid-column: 1/-1;
	}
	@media (max-width: 760px) {
		.record-field > select {
			min-height: 44px;
			max-width: 180px;
		}
		.record-field {
			column-gap: 12px;
		}
	}
</style>
