<script lang="ts">
	import { api } from '$lib/api';
	import type { Row } from '$lib/types';
	let {
		collection,
		value = $bindable(''),
		onselect
	}: { collection: string; value?: string; onselect?: () => void } = $props();
	let q = $state(''),
		rows = $state<Row[]>([]),
		loading = $state(false),
		error = $state('');
	async function search() {
		loading = true;
		error = '';
		try {
			rows = (await api.getRows(collection, 1, q)).items;
		} catch (e) {
			error = e instanceof Error ? e.message : 'Unable to load records';
		} finally {
			loading = false;
		}
	}
	function label(row: Row) {
		return (
			Object.entries(row)
				.filter(([key, v]) => key !== 'id' && typeof v === 'string')
				.slice(0, 2)
				.map(([, v]) => v)
				.join(' · ') || 'Record'
		);
	}
</script>

<div class="editor-section !p-3">
	<div class="flex gap-2">
		<input
			class="min-w-0 flex-1 rounded border p-2 text-sm"
			aria-label={`Search ${collection}`}
			bind:value={q}
			placeholder={`Search ${collection}…`}
			onkeydown={(e) => {
				if (e.key === 'Enter') {
					e.preventDefault();
					search();
				}
			}}
		/><button type="button" class="btn" onclick={search} disabled={loading}
			>{loading ? 'Loading…' : 'Find records'}</button
		>
	</div>
	<select
		aria-label={`Select ${collection} record`}
		{value}
		onchange={(event) => {
			value = event.currentTarget.value;
			onselect?.();
		}}
		><option value="">Select a related record</option
		>{#if value && !rows.some((row) => String(row.id) === value)}<option {value}
				>Record #{value}</option
			>{/if}{#each rows as row}<option value={String(row.id)}>#{row.id} · {label(row)}</option
			>{/each}</select
	>
	<span class="field-help">Or enter an ID</span><input
		aria-label={`${collection} record ID`}
		bind:value
		oninput={() => onselect?.()}
		placeholder="Record ID"
		class="rounded border p-2 text-sm"
	/>{#if error}<p role="alert" class="notice">{error}</p>{/if}
</div>
