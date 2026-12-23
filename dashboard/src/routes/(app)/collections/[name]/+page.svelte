<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '$lib/api';
	import { kindOf } from '$lib/columnKind';
	import Icon from '$lib/components/Icon.svelte';
	import RecordFormModal from '$lib/components/RecordFormModal.svelte';
	import ColumnsModal from '$lib/components/ColumnsModal.svelte';
	import CSVModal from '$lib/components/CSVModal.svelte';
	import JSONModal from '$lib/components/JSONModal.svelte';
	import ApiPreviewModal from '$lib/components/ApiPreviewModal.svelte';
	import ConfirmDialog from '$lib/components/ConfirmDialog.svelte';
	import PermissionsModal from '$lib/components/PermissionsModal.svelte';
	import type { Column, Row, Relationship } from '$lib/types';

	let name = $derived(page.params.name ?? '');

	let columns = $state<Column[]>([]);
	let relations = $state<Relationship[]>([]);
	const linkedFilter = $derived(page.url.searchParams.get('filter') ?? '');
	$effect(() => {
		if (name) {
			activeFilter = linkedFilter;
			filter = linkedFilter;
			pageNum = 1;
		}
	});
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

	let showCSV = $state(false);
	let showJSON = $state(false);
	let showFilters = $state(false);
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
			const [cols, data, links] = await Promise.all([
				api.getColumns(name),
				api.getRows(name, pageNum, activeSearch, sort, activeFilter),
				api.relationships(name)
			]);
			if (sequence !== requestSequence) return;
			columns = cols;
			relations = links;
			rows = data.items;
			totalItems = data.totalItems;
			totalPages = data.totalPages;
			if (pageNum > Math.max(1, totalPages)) pageNum = Math.max(1, totalPages);
			columnsVersion++;
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
		} finally {
			if (sequence === requestSequence) loading = false;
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

<svelte:head><title>{name} · Cyan</title></svelte:head>
<div class="page-container collection-workspace">
	<header class="page-header">
		<div>
			<p class="eyebrow">Collection</p>
			<div class="collection-title">
				<h1 class="page-title">{name}</h1>
				<span class="badge">{totalItems} {totalItems === 1 ? 'record' : 'records'}</span>
			</div>
			<p class="page-description">Manage records, schema, and access.</p>
		</div>
		<button class="btn primary" onclick={() => (editingRecord = null)}
			><Icon name="plus" class="h-4 w-4" />New Record</button
		>
	</header>
	<div class="collection-tabs">
		<span class="active-tab"><Icon name="database" class="h-4 w-4" />Records</span><button
			onclick={() => (showColumnsModal = true)}
			><Icon name="sidebar" class="h-4 w-4" />Schema
			<span class="tab-count">{columns.length}</span></button
		><button onclick={() => (showPermissionsModal = true)}
			><Icon name="lock" class="h-4 w-4" />Permissions</button
		><button onclick={() => (showApiPreview = true)}
			><Icon name="code" class="h-4 w-4" />API Preview</button
		><button class="btn" onclick={() => (showCSV = true)}>Import / export CSV</button><button class="btn" onclick={() => (showJSON = true)}>Import JSON</button><button
			class="icon-button refresh-button"
			onclick={load}
			aria-label="Refresh records"
			title="Refresh records"><Icon name="refresh" class="h-4 w-4" /></button
		>
	</div>
	<section class="panel records-panel" aria-label={`${name} records`} aria-busy={loading}>
		<div class="records-toolbar">
			<form
				class="records-search"
				onsubmit={(event) => {
					event.preventDefault();
					activeSearch = search;
					pageNum = 1;
				}}
			>
				<Icon name="search" class="h-4 w-4" /><input
					aria-label="Search records"
					bind:value={search}
					placeholder={`Search ${name}…`}
				/>
			</form>
			<div class="records-tools">
				<button
					class="btn quiet"
					class:filter-active={showFilters || activeFilter}
					onclick={() => (showFilters = !showFilters)}
					><Icon name="filter" class="h-4 w-4" />Filter{#if activeFilter}<span
							class="filter-dot"
							aria-label="Filter applied"
						></span>{/if}</button
				><select aria-label="Sort records" bind:value={sort}
					>{#each columns.filter((c) => c.type !== 'FILE') as c}<option value={c.name}
							>{c.name} ↑</option
						><option value={'-' + c.name}>{c.name} ↓</option>{/each}</select
				>
			</div>
		</div>
		{#if showFilters}<form
				class="filter-editor"
				onsubmit={(event) => {
					event.preventDefault();
					activeSearch = search;
					activeFilter = filter;
					pageNum = 1;
				}}
			>
				<label for="collection-filter">Filter expression <span>JSON</span></label><input
					id="collection-filter"
					bind:value={filter}
					placeholder={JSON.stringify({ title: { contains: 'hello' } })}
				/><button class="btn" type="submit">Apply Filter</button><button
					class="btn quiet"
					type="button"
					onclick={() => {
						filter = '';
						activeFilter = '';
						pageNum = 1;
					}}>Clear</button
				>
			</form>{/if}
		{#if selected.size}<div class="selection-toolbar">
				<span><strong>{selected.size}</strong> selected</span>
				<div>
					<button class="btn quiet" onclick={() => (selected = new Set())}>Deselect</button><button
						class="btn danger"
						onclick={() => (confirmingBulkDelete = true)}
						><Icon name="trash" class="h-3.5 w-3.5" />Delete Selected</button
					>
				</div>
			</div>{/if}
		{#if error}<div class="notice m-5" role="alert">
				{error}<button class="ml-3 underline" onclick={load}>Try Again</button>
			</div>{:else if loading}<div class="empty-state" aria-live="polite">
				<Icon name="refresh" class="h-5 w-5" />
				<p>Loading records…</p>
			</div>{:else if !rows.length}<div class="empty-state">
				<span class="empty-icon"><Icon name="database" class="h-6 w-6" /></span>
				<h2>
					{activeSearch || activeFilter ? 'No matching records' : 'A fresh start for your data.'}
				</h2>
				<p>
					{activeSearch || activeFilter
						? 'Try another search or clear your filters.'
						: 'Add your first record to bring this collection to life.'}
				</p>
				{#if activeSearch || activeFilter}<button
						class="btn"
						onclick={() => {
							search = '';
							activeSearch = '';
							filter = '';
							activeFilter = '';
							pageNum = 1;
						}}>Clear Search & Filters</button
					>{:else}<button class="btn" onclick={() => (editingRecord = null)}
						><Icon name="plus" class="h-4 w-4" />Add a Record</button
					>{/if}
			</div>{:else}<div class="records-scroll">
				<table>
					<thead
						><tr
							><th class="selection-cell"
								><label class="checkbox-target"
									><input
										type="checkbox"
										aria-label="Select all records on this page"
										onchange={toggleAll}
										checked={selected.size > 0 && selected.size === filteredRows.length}
									/></label
								></th
							>{#each columns as col (col.name)}<th
									><span
										>{col.name}{#if relations.some((r) => !r.many && r.column === col.name)}<span
												class="ml-2 text-xs text-gray-500"
												title="Foreign key relationship">↗</span
											>{/if}</span
									><span class="type-badge"
										>{col.name === 'id'
											? 'key'
											: col.type
													.toLowerCase()
													.replace('timestamp without time zone', 'timestamp')
													.replace('timestamp with time zone', 'timestamptz')
													.replace('character varying', 'varchar')}</span
									></th
								>{/each}<th><span class="sr-only">Actions</span></th></tr
						></thead
					><tbody
						>{#each filteredRows as row (row.id)}<tr
								class:selected-row={selected.has(row.id as number)}
								><td class="selection-cell"
									><label class="checkbox-target"
										><input
											type="checkbox"
											aria-label={`Select record ${row.id}`}
											checked={selected.has(row.id as number)}
											onchange={() => toggleRow(row.id as number)}
										/></label
									></td
								>{#each columns as col (col.name)}{@const relation = relations.find(
										(r) => !r.many && r.column === col.name
									)}<td class="data-cell" class:identifier-cell={col.name === 'id'}>
										{#if relation && row[col.name] !== null}<a
												class="text-link"
												aria-label={`View related ${relation.target} record`}
												href={`/collections/${encodeURIComponent(relation.target)}?filter=${encodeURIComponent(JSON.stringify({ [relation.target_column]: { eq: row[col.name] } }))}`}
												>{displayValue(kindOf(col.type), row[col.name])} ↗</a
											>{:else}<span
												class:null-value={row[col.name] === null}
												title={displayValue(kindOf(col.type), row[col.name])}
												>{displayValue(kindOf(col.type), row[col.name])}</span
											>{/if}</td
									>{/each}<td class="row-action"
									><button
										class="icon-button"
										aria-label={`Edit record ${row.id}`}
										onclick={() => (editingRecord = row)}
										><Icon name="chevronRight" class="h-4 w-4" /></button
									></td
								></tr
							>{/each}</tbody
					>
				</table>
			</div>{/if}
		<div class="records-footer">
			<span>{loading ? 'Loading records' : `${rows.length} of ${totalItems} records`}</span>
			<div>
				<span>Page {pageNum} of {Math.max(1, totalPages)}</span><button
					class="icon-button"
					disabled={loading || pageNum <= 1}
					onclick={() => pageNum--}
					aria-label="Previous page"><Icon name="chevronLeft" class="h-4 w-4" /></button
				><button
					class="icon-button"
					disabled={loading || pageNum >= totalPages}
					onclick={() => pageNum++}
					aria-label="Next page"><Icon name="chevronRight" class="h-4 w-4" /></button
				>
			</div>
		</div>
	</section>
	<p class="collection-footnote">
		<Icon name="code" class="h-3.5 w-3.5" /><code>/api/{name}</code><span
			>Changes are saved directly to your database.</span
		>
	</p>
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

{#if showCSV}<CSVModal collection={name} onclose={() => (showCSV = false)} onimported={load} />{/if}
{#if showJSON}<JSONModal collection={name} onclose={() => (showJSON = false)} onimported={load} />{/if}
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

<style>
	.collection-title {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 12px;
		margin-top: 9px;
	}
	.collection-title .badge {
		margin-top: 4px;
	}
	.collection-tabs {
		display: flex;
		align-items: center;
		gap: 26px;
		margin: 0 0 22px;
		border-bottom: 1px solid var(--separator);
		white-space: nowrap;
		overflow-x: auto;
	}
	.collection-tabs > button:not(.refresh-button),
	.active-tab {
		position: relative;
		display: inline-flex;
		align-items: center;
		gap: 8px;
		min-height: 47px;
		color: var(--secondary);
		font-size: var(--text-sm);
		flex-shrink: 0;
		border-bottom: 2px solid transparent;
	}
	.collection-tabs > button:hover {
		color: var(--label);
	}
	.collection-tabs .active-tab {
		color: var(--color-fg);
		font-weight: 600;
		border-bottom-color: var(--color-primary);
	}
	.tab-count {
		font-size: var(--text-xs);
		background: var(--surface-secondary);
		padding: 1px 5px;
		border-radius: 4px;
	}
	.refresh-button {
		margin-left: auto;
		flex-shrink: 0;
		margin-bottom: 6px;
	}
	.records-toolbar {
		padding: 12px 16px;
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		border-bottom: 1px solid var(--separator);
	}
	.records-search {
		display: flex;
		align-items: center;
		gap: 8px;
		flex: 1;
		color: var(--secondary);
		max-width: 360px;
	}
	.records-search input {
		border-color: transparent;
		background: transparent;
		padding: 7px 0;
		min-width: 0;
		width: 100%;
		font-size: var(--text-sm);
	}
	.records-search input:focus {
		padding: 7px 8px;
		outline-offset: 0;
	}
	.records-tools {
		display: flex;
		gap: 8px;
		align-items: center;
	}
	.records-tools select {
		font-size: var(--text-xs);
		padding: 6px 9px;
		max-width: 170px;
		background: var(--surface);
		border-color: transparent;
	}
	.records-tools .btn {
		font-size: var(--text-xs);
	}
	.filter-active {
		color: var(--accent) !important;
		background: var(--accent-soft) !important;
	}
	.filter-dot {
		width: 5px;
		height: 5px;
		border-radius: 50%;
		background: var(--accent);
	}
	.filter-editor {
		display: flex;
		align-items: center;
		gap: 8px;
		padding: 15px 18px;
		background: var(--surface-secondary);
		border-bottom: 1px solid var(--separator);
		flex-wrap: wrap;
	}
	.filter-editor label {
		font-size: var(--text-xs);
		color: var(--secondary);
	}
	.filter-editor label span {
		font-family: var(--font-mono);
		font-size: var(--text-xs);
	}
	.filter-editor input {
		flex: 1;
		min-width: 160px;
		padding: 7px 10px;
		font-family: var(--font-mono);
	}
	.filter-editor .btn {
		font-size: var(--text-xs);
	}
	.selection-toolbar {
		display: flex;
		align-items: center;
		justify-content: space-between;
		background: var(--accent-soft);
		padding: 8px 18px;
		font-size: var(--text-xs);
		color: var(--accent);
	}
	.selection-toolbar > div {
		display: flex;
		gap: 8px;
	}
	.records-scroll {
		overflow: auto;
		max-height: calc(100dvh - 390px);
		min-height: 120px;
	}
	.records-panel {
		box-shadow: var(--shadow);
	}
	.records-panel th {
		height: 45px;
	}
	.records-panel td {
		height: 54px;
	}
	.selection-cell {
		width: 44px !important;
		padding-right: 4px !important;
	}
	.data-cell > span {
		display: block;
		max-width: 260px;
		overflow: hidden;
		white-space: nowrap;
		text-overflow: ellipsis;
	}
	.identifier-cell {
		font-family: var(--font-mono);
		color: var(--secondary);
		font-size: var(--text-xs);
	}
	.null-value {
		font-family: var(--font-mono);
		font-size: var(--text-xs);
		color: var(--secondary);
	}
	.row-action {
		width: 45px;
		padding: 6px 12px !important;
	}
	.selected-row {
		background: var(--accent-soft);
	}
	.records-footer {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding: 10px 18px;
		gap: 16px;
		border-top: 1px solid var(--separator);
		color: var(--secondary);
		font-size: var(--text-xs);
	}
	.records-footer > div {
		display: flex;
		align-items: center;
		gap: 5px;
	}
	.records-footer > div > span {
		margin-right: 12px;
	}
	.collection-footnote {
		display: flex;
		align-items: center;
		gap: 8px;
		margin-top: 17px;
		font-size: var(--text-xs);
		color: var(--secondary);
	}
	.collection-footnote code {
		font-size: var(--text-xs);
	}
	.collection-footnote > span {
		margin-left: auto;
	}
	@media (max-width: 760px) {
		.collection-tabs {
			gap: 20px;
		}
		.collection-tabs > button:not(.refresh-button),
		.active-tab {
			font-size: var(--text-xs);
		}
		.records-toolbar {
			padding: 10px 12px;
			flex-wrap: wrap;
		}
		.records-search {
			max-width: none;
		}
		.records-tools {
			width: 100%;
			justify-content: space-between;
		}
		.records-scroll {
			max-height: none;
		}
		.collection-footnote > span {
			display: none;
		}
		.records-footer {
			padding: 8px 12px;
		}
		.records-footer > div > span {
			display: none;
		}
	}
</style>
