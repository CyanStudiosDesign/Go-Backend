<script lang="ts">
	import { onMount } from 'svelte';
	import Modal from './Modal.svelte';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import RelationshipLinks from './RelationshipLinks.svelte';
	import RecordPicker from './RecordPicker.svelte';
	import { api } from '$lib/api';
	import { kindOf, toInputValue, fromInputValue } from '$lib/columnKind';
	import type { Column, Row, Relationship, ManagedFile } from '$lib/types';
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
	let nulls = $state<Record<string, boolean>>({}),
		emptyStrings = $state<Record<string, boolean>>({}),
		dirty = $state<Record<string, boolean>>({});
	let pendingFiles = $state<Record<string, File>>({}),
		selectedFiles = $state<Record<string, string>>({}),
		files = $state<ManagedFile[]>([]),
		relations = $state<Relationship[]>([]);
	let createdId = $state<number | null>(null),
		busy = $state(false),
		error = $state(''),
		confirmingDelete = $state(false);
	onMount(async () => {
		try {
			relations = await api.relationships(collection);
			if (editable.some((c) => c.type === 'FILE')) files = (await api.managedFiles()).items;
		} catch (e) {
			error = e instanceof Error ? e.message : 'Unable to load field helpers';
		}
	});
	async function loadFileChoices() {
		try {
			files = (await api.managedFiles()).items;
		} catch (e) {
			error = e instanceof Error ? e.message : 'Unable to load uploaded files';
		}
	}
	async function submit(event: SubmitEvent) {
		event.preventDefault();
		error = '';
		const payload: Row = {};
		const defaults: string[] = [];
		try {
			for (const col of editable) {
				if (col.type === 'FILE') continue;
				if (record && !dirty[col.name]) continue;
				const value = values[col.name] ?? '';
				if (nulls[col.name]) {
					payload[col.name] = null;
					continue;
				}
				if (value === '' && !emptyStrings[col.name]) {
					if (col.default !== undefined) {
						if (record) defaults.push(col.name);
						continue;
					}
					if (!col.required) {
						payload[col.name] = null;
						continue;
					}
				}
				payload[col.name] = fromInputValue(kindOf(col.type), value);
			}
			if (defaults.length) payload.$defaults = defaults;
		} catch {
			error = 'Check numeric, date and JSON values.';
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
			for (const [column, file] of Object.entries(pendingFiles)) {
				await api.uploadFile(collection, id, column, file);
				delete pendingFiles[column];
			}
			for (const [column, file] of Object.entries(selectedFiles)) {
				if (file) {
					await api.attachFile(file, collection, id, column);
					delete selectedFiles[column];
				}
			}
			onsaved();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Unable to save record';
		} finally {
			busy = false;
		}
	}
	async function remove() {
		if (!record) return;
		busy = true;
		try {
			await api.deleteRow(collection, Number(record.id));
			ondeleted();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Delete failed';
			busy = false;
		}
	}
</script>

<Modal title={record ? `Edit record #${record.id}` : 'New record'} {onclose} width="max-w-2xl">
	<form onsubmit={submit} class="editor-stack">
		<p class="field-help">
			{record
				? 'Only changed fields are saved.'
				: 'Leave a field blank to use its database default, or NULL when optional.'} Choose NULL explicitly
			when you want to clear a value.
		</p>
		{#each editable as col}{@const kind = kindOf(col.type)}{@const relationship = relations.find(
				(r) => !r.many && r.column === col.name
			)}
			<section class="record-input">
				<div class="flex items-center justify-between gap-3">
					<label for={`record-${col.name}`} class="text-sm font-semibold"
						>{col.name}
						<span class="ml-2 text-xs font-normal text-gray-500"
							>{col.type}{col.required ? ' · required' : ''}</span
						></label
					>
					{#if kind !== 'file' && !col.required}<label class="editor-checks text-xs"
							><input
								type="checkbox"
								bind:checked={nulls[col.name]}
								onchange={() => (dirty[col.name] = true)}
							/> NULL</label
						>{/if}
				</div>
				{#if kind === 'file'}
					<input
						id={`record-${col.name}`}
						aria-label={`Upload ${col.name}`}
						type="file"
						accept={col.file?.mime_types.join(',')}
						onchange={(e) => {
							const file = e.currentTarget.files?.[0];
							if (file) {
								pendingFiles[col.name] = file;
								selectedFiles[col.name] = '';
							}
						}}
					/>
					<label class="editor-label"
						>Or use an uploaded file ID<select
							bind:value={selectedFiles[col.name]}
							onchange={() => delete pendingFiles[col.name]}
							><option value="">Choose an existing file</option>{#each files as file}<option
									value={file.id}>{file.filename} · {file.id}</option
								>{/each}</select
						></label
					>
					<label class="editor-label"
						>Uploaded file ID<input
							bind:value={selectedFiles[col.name]}
							placeholder="Paste an uploaded file UUID"
							oninput={() => delete pendingFiles[col.name]}
						/></label
					>
					<p class="field-help">
						An existing file is copied into this field. {col.file?.protected
							? 'Protected'
							: 'Public'} · max {Math.round((col.file?.max_bytes ?? 5242880) / 1048576)} MB.
					</p>
					{#if record?.[col.name]}<div class="flex gap-4">
							<a
								class="text-sm"
								href={`/api/${encodeURIComponent(collection)}/${record.id}/files/${encodeURIComponent(col.name)}`}
								>Download current file</a
							><button
								type="button"
								class="text-sm text-red-600"
								onclick={async () => {
									try {
										await api.deleteFile(collection, Number(record!.id), col.name);
										onsaved();
									} catch (e) {
										error = e instanceof Error ? e.message : 'Remove failed';
									}
								}}>Remove file</button
							>
						</div>{/if}
				{:else if !nulls[col.name]}
					{#if relationship}<RecordPicker
							collection={relationship.target}
							bind:value={values[col.name]}
							onselect={() => (dirty[col.name] = true)}
						/>
					{:else if kind === 'boolean'}<select
							id={`record-${col.name}`}
							bind:value={values[col.name]}
							onchange={() => (dirty[col.name] = true)}
							><option value=""
								>{col.default !== undefined ? `Default: ${col.default}` : 'Not set'}</option
							><option value="true">True</option><option value="false">False</option></select
						>
					{:else if kind === 'json'}<textarea
							id={`record-${col.name}`}
							bind:value={values[col.name]}
							oninput={() => (dirty[col.name] = true)}
							rows="4"
							placeholder={col.default ?? 'JSON value'}></textarea>
					{:else}<input
							id={`record-${col.name}`}
							type={kind === 'date' ? 'date' : kind === 'timestamp' ? 'datetime-local' : 'text'}
							inputmode={kind === 'integer' ? 'decimal' : undefined}
							bind:value={values[col.name]}
							oninput={() => (dirty[col.name] = true)}
							placeholder={col.default !== undefined
								? `Default: ${col.default}`
								: col.required
									? 'Enter a value'
									: 'NULL'}
						/>{/if}
					{#if kind === 'text' && /TEXT|CHAR|UUID/i.test(col.type)}
						<details>
							<summary class="field-help">Use an uploaded file ID</summary>
							<div class="mt-3 flex gap-2">
								<select
									class="min-w-0 flex-1 rounded border p-2 text-sm"
									aria-label={`Uploaded file ID for ${col.name}`}
									onfocus={loadFileChoices}
									onchange={(event) => {
										if (event.currentTarget.value) {
											values[col.name] = event.currentTarget.value;
											dirty[col.name] = true;
											nulls[col.name] = false;
										}
									}}
								>
									<option value="">Choose an uploaded file</option>{#each files as file}<option
											value={file.id}>{file.filename} · {file.id}</option
										>{/each}
								</select><button type="button" class="btn" onclick={loadFileChoices}
									>Refresh files</button
								>
							</div>
							<p class="field-help mt-2">
								Stores the file ID as a value. Downloads still require access to the original file.
							</p>
						</details>
					{/if}
					{#if kind === 'text' && /TEXT|CHAR/i.test(col.type)}<label class="editor-checks text-xs"
							><input
								type="checkbox"
								bind:checked={emptyStrings[col.name]}
								onchange={() => (dirty[col.name] = true)}
							/> Save blank as an empty string</label
						>{/if}
					{#if col.default !== undefined}<p class="field-help">
							Blank uses default: <code>{col.default}</code>
						</p>{/if}
				{:else}<div class="null-preview">NULL</div>{/if}
			</section>{/each}
		{#if record?.id}<RelationshipLinks {collection} id={Number(record.id)} />{/if}
		{#if error}<p class="notice" role="alert">{error}</p>{/if}
		<div class="editor-actions">
			{#if record}<button
					type="button"
					class="mr-auto text-sm text-red-600"
					onclick={() => (confirmingDelete = true)}>Delete record</button
				>{/if}<button class="btn" type="button" onclick={onclose}>Cancel</button><button
				class="btn primary"
				type="submit"
				disabled={busy}>{busy ? 'Saving…' : 'Save record'}</button
			>
		</div>
	</form>
</Modal>
{#if confirmingDelete}<ConfirmDialog
		title="Delete record"
		message="This removes the record and its files."
		onconfirm={remove}
		oncancel={() => (confirmingDelete = false)}
	/>{/if}

<style>
	.record-input {
		display: grid;
		gap: 12px;
		padding-bottom: 22px;
		border-bottom: 1px solid var(--separator);
	}
	.record-input > input,
	.record-input > select,
	.record-input > textarea {
		width: 100%;
		border: 1px solid var(--separator);
		border-radius: 8px;
		padding: 11px 12px;
		background: var(--surface);
		font-size: 14px;
	}
	.record-input textarea {
		font-family: var(--font-mono);
	}
	.null-preview {
		padding: 12px;
		border: 1px dashed var(--separator);
		border-radius: 8px;
		color: var(--secondary);
		font-family: var(--font-mono);
		font-size: 13px;
	}
</style>
