<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '$lib/api';
	import { kindOf } from '$lib/columnKind';
	import Icon from '$lib/components/Icon.svelte';
	import RecordFormModal from '$lib/components/RecordFormModal.svelte';
	import ColumnsModal from '$lib/components/ColumnsModal.svelte';
	import ApiPreviewModal from '$lib/components/ApiPreviewModal.svelte';
	import ConfirmDialog from '$lib/components/ConfirmDialog.svelte';
	import PermissionsModal from '$lib/components/PermissionsModal.svelte';
	import type { Column, Row } from '$lib/types';

	let name = $derived(page.params.name ?? '');

	let columns = $state<Column[]>([]);
	let rows = $state<Row[]>([]);
	let loading = $state(false);
	let error = $state('');
	let search = $state('');
	let activeSearch = $state('');
	let pageNum = $state(1);
	let totalItems = $state(0);
	let totalPages = $state(0);
	let sort = $state('id');
	let filter = $state('');
	let activeFilter = $state('');
	let requestSequence = 0;
	let selected = $state<Set<number>>(new Set());
	let columnsVersion = $state(0);

	let showColumnsModal = $state(false);
	let showApiPreview = $state(false);
	let showPermissionsModal = $state(false);
	// undefined = closed, null = create, Row = edit
	let editingRecord = $state<Row | null | undefined>(undefined);
	let confirmingBulkDelete = $state(false);

	$effect(() => {
		if (name) load();
	});

	async function load() {
		const sequence = ++requestSequence;
		loading = true;
		error = '';
		selected = new Set();

		try {
			const [cols, data] = await Promise.all([
				api.getColumns(name),
				api.getRows(name, pageNum, activeSearch, sort, activeFilter)
			]);
			if (sequence !== requestSequence) return;
			columns = cols;
			rows = data.items;
			totalItems = data.totalItems;
			totalPages = data.totalPages;
			if (pageNum > Math.max(1, totalPages)) pageNum = Math.max(1, totalPages);
			columnsVersion++;
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
		} finally {
			loading = false;
		}
	}

	let filteredRows = $derived(rows);

	function toggleAll(event: Event) {
		const checked = (event.target as HTMLInputElement).checked;
		selected = checked ? new Set(filteredRows.map((r) => r.id as number)) : new Set();
	}

	function toggleRow(id: number) {
		const next = new Set(selected);
		if (next.has(id)) next.delete(id);
		else next.add(id);
		selected = next;
	}

	async function bulkDelete() {
		await Promise.all(Array.from(selected).map((id) => api.deleteRow(name, id)));
		confirmingBulkDelete = false;
		await load();
	}

	function displayValue(kind: string, value: unknown): string {
		if (value === null) return 'NULL';
		if (value === undefined) return '—';
		if (value === '') return '""';
		if (kind === 'file') return value ? 'Attached file' : 'N/A';
		if (kind === 'boolean') return value ? 'True' : 'False';
		if (kind === 'json') return typeof value === 'string' ? value : JSON.stringify(value);
		return String(value);
	}
</script>

<svelte:head><title>{name} · Go-Backend Admin</title></svelte:head>

<div class="flex h-full flex-col">
	<div class="flex items-center justify-between border-b border-gray-200 bg-white px-6 py-4">
		<div class="flex items-center gap-2 text-sm">
			<span class="text-gray-400">Collections</span>
			<span class="text-gray-300">/</span>
			<h1 class="text-lg font-semibold text-gray-900">{name}</h1>
			<button
				onclick={() => (showColumnsModal = true)}
				class="ml-1 rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-700"
				aria-label="Edit collection"
			>
				<Icon name="gear" class="h-4 w-4" />
			</button>
			<button
				onclick={load}
				class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-700"
				aria-label="Refresh"
			>
				<Icon name="refresh" class="h-4 w-4" />
			</button>
		</div>
		<div class="flex items-center gap-2">
			<button
				onclick={() => (showPermissionsModal = true)}
				class="flex items-center gap-1.5 rounded-lg border border-gray-300 px-3 py-1.5 text-sm font-medium text-gray-700 hover:bg-gray-50"
			>
				<Icon name="lock" class="h-4 w-4" /> Permissions
			</button>
			<button
				onclick={() => (showApiPreview = true)}
				class="flex items-center gap-1.5 rounded-lg border border-gray-300 px-3 py-1.5 text-sm font-medium text-gray-700 hover:bg-gray-50"
			>
				<Icon name="code" class="h-4 w-4" /> API Preview
			</button>
			<button
				onclick={() => (editingRecord = null)}
				class="flex items-center gap-1.5 rounded-lg bg-gray-900 px-3 py-1.5 text-sm font-medium text-white hover:bg-gray-800"
			>
				<Icon name="plus" class="h-4 w-4" /> New record
			</button>
		</div>
	</div>

	<div class="border-b border-gray-200 bg-white px-6 py-3">
		<div class="relative max-w-md">
			<Icon
				name="search"
				class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-gray-400"
			/>
			<input
				bind:value={search}
				placeholder="Search text fields (press Enter)"
				onkeydown={(event) => {
					if (event.key === 'Enter') {
						activeSearch = search;
						activeFilter = filter;
						pageNum = 1;
					}
				}}
				class="w-full rounded-lg border border-gray-200 bg-gray-50 py-2 pr-3 pl-9 text-sm focus:border-gray-900 focus:bg-white focus:outline-none"
			/>
		</div>
		<div class="mt-2 flex flex-wrap items-center gap-2 text-sm">
			<input
				aria-label="JSON filters"
				bind:value={filter}
				placeholder={JSON.stringify({ title: { contains: 'hello' } })}
				class="rounded border border-gray-300 px-2 py-1"
			/>
			<select
				aria-label="Sort records"
				bind:value={sort}
				class="rounded border border-gray-300 px-2 py-1"
			>
				{#each columns.filter((c) => c.type !== 'FILE') as c}<option value={c.name}
						>{c.name} ↑</option
					><option value={'-' + c.name}>{c.name} ↓</option>{/each}
			</select>
			<button
				onclick={() => {
					activeSearch = search;
					activeFilter = filter;
					pageNum = 1;
				}}
				class="rounded border px-3 py-1">Apply search / filter</button
			>
		</div>
	</div>

	{#if selected.size > 0}
		<div class="flex items-center justify-between bg-gray-900 px-6 py-2 text-sm text-white">
			<span>{selected.size} selected</span>
			<button
				onclick={() => (confirmingBulkDelete = true)}
				class="font-medium text-red-300 hover:text-red-200"
			>
				Delete selected
			</button>
		</div>
	{/if}

	<div class="flex-1 overflow-auto">
		{#if error}
			<p class="m-6 rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</p>
		{:else if loading}
			<p class="p-6 text-sm text-gray-400">Loading...</p>
		{:else}
			<table class="w-full border-collapse text-sm">
				<thead>
					<tr class="border-b border-gray-200 bg-white text-left text-xs text-gray-500">
						<th class="w-10 px-4 py-2">
							<input
								type="checkbox"
								onchange={toggleAll}
								checked={selected.size > 0 && selected.size === filteredRows.length}
							/>
						</th>
						{#each columns as col (col.name)}
							<th class="px-4 py-2 font-medium">{col.name}</th>
						{/each}
						<th class="w-10 px-4 py-2"></th>
					</tr>
				</thead>
				<tbody>
					{#each filteredRows as row (row.id)}
						<tr class="border-b border-gray-100 bg-white hover:bg-gray-50">
							<td class="px-4 py-2.5">
								<input
									type="checkbox"
									checked={selected.has(row.id as number)}
									onchange={() => toggleRow(row.id as number)}
								/>
							</td>
							{#each columns as col (col.name)}
								<td class="max-w-55 truncate px-4 py-2.5 text-gray-700">
									{displayValue(kindOf(col.type), row[col.name])}
								</td>
							{/each}
							<td class="px-4 py-2.5 text-right">
								<button
									onclick={() => (editingRecord = row)}
									class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-700"
									aria-label="Edit record"
								>
									<Icon name="arrowRight" class="h-4 w-4" />
								</button>
							</td>
						</tr>
					{:else}
						<tr>
							<td colspan={columns.length + 2} class="px-6 py-10 text-center text-sm text-gray-400">
								No records yet.
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
			<div class="px-6 py-3 text-right text-xs text-gray-400">
				<div class="flex items-center justify-between">
					<span
						>Showing {rows.length} of {totalItems} records · Page {pageNum} of {Math.max(
							1,
							totalPages
						)}</span
					>
					<div class="flex gap-3">
						<button disabled={loading || pageNum <= 1} onclick={() => pageNum--}>Previous</button
						><button disabled={loading || pageNum >= totalPages} onclick={() => pageNum++}
							>Next</button
						>
					</div>
				</div>
			</div>
		{/if}
	</div>
</div>

{#if editingRecord !== undefined}
	<RecordFormModal
		collection={name}
		{columns}
		record={editingRecord}
		onclose={() => (editingRecord = undefined)}
		onsaved={() => {
			editingRecord = undefined;
			load();
		}}
		ondeleted={() => {
			editingRecord = undefined;
			load();
		}}
	/>
{/if}

{#if showColumnsModal}
	{#key columnsVersion}
		<ColumnsModal
			table={name}
			{columns}
			onclose={() => (showColumnsModal = false)}
			onchanged={load}
			onrenamed={(newName: string) => {
				showColumnsModal = false;
				goto(`/collections/${encodeURIComponent(newName)}`);
			}}
			ondeleted={() => {
				showColumnsModal = false;
				goto('/');
			}}
		/>
	{/key}
{/if}

{#if showApiPreview}
	<ApiPreviewModal collection={name} {columns} onclose={() => (showApiPreview = false)} />
{/if}

{#if showPermissionsModal}
	<PermissionsModal table={name} {columns} onclose={() => (showPermissionsModal = false)} />
{/if}

{#if confirmingBulkDelete}
	<ConfirmDialog
		title="Delete records"
		message={`Delete ${selected.size} record(s)? This can't be undone.`}
		onconfirm={bulkDelete}
		oncancel={() => (confirmingBulkDelete = false)}
	/>
{/if}
