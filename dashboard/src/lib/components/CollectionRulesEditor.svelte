<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { collections } from '$lib/collections.svelte';
	import type { Column, Relationship, ValidationRule } from '$lib/types';
	let { table, columns, onchanged }: { table: string; columns: Column[]; onchanged: () => void } =
		$props();
	let junction = $state(''),
		junctionTarget = $state(''),
		leftColumn = $state('left_id'),
		rightColumn = $state('right_id');
	async function createMany() {
		busy = true;
		error = '';
		try {
			await api.createJunction({
				name: junction,
				left: table,
				right: junctionTarget,
				left_column: leftColumn,
				right_column: rightColumn
			});
			await collections.refresh();
			await load();
			onchanged();
			saved = 'Junction created. Configure its permissions before using it from your app.';
		} catch (e) {
			error = e instanceof Error ? e.message : 'Junction creation failed';
		} finally {
			busy = false;
		}
	}
	let relations = $state<Relationship[]>([]),
		rules = $state<Record<string, ValidationRule>>({}),
		column = $state(''),
		target = $state(''),
		targetColumn = $state('id'),
		targetColumns = $state<Column[]>([]),
		onDelete = $state('NO ACTION'),
		error = $state(''),
		busy = $state(false),
		ruleColumn = $state(''),
		rule = $state<ValidationRule>({}),
		choices = $state(''),
		saved = $state('');
	async function load() {
		relations = await api.relationships(table);
		rules = await api.validations(table);
	}
	onMount(() => {
		load().catch((e) => (error = e.message));
	});
	async function chooseTarget() {
		targetColumns = target ? await api.getColumns(target) : [];
		targetColumn = 'id';
	}
	function chooseRule() {
		rule = structuredClone($state.snapshot(rules[ruleColumn] ?? {}));
		choices = rule.one_of?.join('\n') ?? '';
	}
	async function connect() {
		busy = true;
		error = '';
		try {
			await api.saveConstraint(table, {
				name: `${table}_${column}_fkey`,
				kind: 'foreign_key',
				columns: [column],
				reference_table: target,
				reference_columns: [targetColumn],
				on_delete: onDelete
			});
			await load();
			onchanged();
			saved = 'Relationship created';
		} catch (e) {
			error = e instanceof Error ? e.message : 'Relationship failed';
		} finally {
			busy = false;
		}
	}
	async function save() {
		busy = true;
		error = '';
		try {
			const c = columns.find((c) => c.name === ruleColumn);
			const numeric = c && /INT|REAL|NUMERIC|DOUBLE/i.test(c.type);
			const one_of = choices.trim()
				? choices
						.split('\n')
						.map((s) =>
							numeric
								? Number(s.trim())
								: c?.type.toUpperCase() === 'BOOLEAN'
									? s.trim() === 'true'
										? true
										: s.trim() === 'false'
											? false
											: s.trim()
									: s.trim()
						)
				: undefined;
			if (one_of?.some((v) => typeof v === 'number' && !Number.isFinite(v)))
				throw Error('Allowed values must match the column type');
			await api.saveValidation(table, ruleColumn, { ...rule, one_of });
			await load();
			saved = 'Validation saved';
		} catch (e) {
			error = e instanceof Error ? e.message : 'Validation failed';
		} finally {
			busy = false;
		}
	}
</script>

<section class="editor-section">
	<h3>Relationships</h3>
	<p>
		Connect a foreign key to a unique column. Relationships become available in API expansion and
		record pickers.
	</p>
	{#each relations as rel}<div
			class="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3"
		>
			<div>
				<strong class="text-sm">{rel.name}</strong>
				<p class="field-help">
					{rel.columns?.join(', ') ?? rel.column} → {rel.target}.{rel.target_columns?.join(', ') ??
						rel.target_column} · {rel.through
						? 'Many to many'
						: rel.many
							? 'One to many'
							: 'Many to one'}
				</p>
			</div>
			{#if !rel.many}<button
					type="button"
					class="text-xs text-red-600"
					disabled={busy}
					onclick={async () => {
						if (!confirm('Remove this foreign key? Records will remain.')) return;
						try {
							await api.deleteConstraint(table, rel.constraint);
							await load();
							onchanged();
						} catch (e) {
							error = e instanceof Error ? e.message : 'Remove failed';
						}
					}}>Remove relationship</button
				>{/if}
		</div>{/each}
	<div class="editor-grid">
		<label class="editor-label"
			>This collection’s column<select bind:value={column}
				><option value="">Choose foreign key</option
				>{#each columns.filter((c) => c.name !== 'id' && c.type !== 'FILE') as c}<option
						value={c.name}>{c.name} · {c.type}</option
					>{/each}</select
			></label
		><label class="editor-label"
			>Referenced collection<select bind:value={target} onchange={chooseTarget}
				><option value="">Choose collection</option>{#each collections.tables as t}<option value={t}
						>{t}</option
					>{/each}</select
			></label
		><label class="editor-label"
			>Referenced column<select bind:value={targetColumn}
				>{#each targetColumns.filter((c) => c.name === 'id' || c.unique) as c}<option value={c.name}
						>{c.name} · {c.type}</option
					>{/each}</select
			></label
		><label class="editor-label"
			>On delete<select bind:value={onDelete}
				>{#each ['NO ACTION', 'RESTRICT', 'CASCADE', 'SET NULL', 'SET DEFAULT'] as action}<option
						>{action}</option
					>{/each}</select
			></label
		>
	</div>
	<p class="field-help">
		RESTRICT blocks deletion while children exist. CASCADE deletes children. SET NULL keeps children
		and clears their link.
	</p>
	<div class="editor-actions">
		<button class="btn" disabled={busy || !column || !target || !targetColumn} onclick={connect}
			>Create relationship</button
		>
	</div>
</section>
<section class="editor-section">
	<h3>Value rules</h3>
	<p>
		Set numeric bounds, text lengths, a pattern, or an allowed-value list. Existing records must
		satisfy new rules.
	</p>
	<label class="editor-label"
		>Column<select bind:value={ruleColumn} onchange={chooseRule}
			><option value="">Choose a column</option
			>{#each columns.filter((c) => c.name !== 'id' && c.type !== 'FILE') as c}<option
					value={c.name}>{c.name} · {c.type}</option
				>{/each}</select
		></label
	>
	{#if ruleColumn}{@const selected = columns.find((c) => c.name === ruleColumn)}
		<div class="editor-grid">
			{#if selected && /INT|REAL|NUMERIC|DOUBLE/i.test(selected.type)}
				<label class="editor-label"
					>Minimum (≥)<input type="number" step="any" bind:value={rule.min} /></label
				><label class="editor-label"
					>Maximum (≤)<input type="number" step="any" bind:value={rule.max} /></label
				><label class="editor-label"
					>Greater than (>)<input type="number" step="any" bind:value={rule.greater_than} /></label
				><label class="editor-label"
					>Less than (&lt;)<input type="number" step="any" bind:value={rule.less_than} /></label
				>
			{:else if selected && /TEXT|CHAR/i.test(selected.type)}<label class="editor-label"
					>Minimum length<input type="number" min="0" bind:value={rule.min_length} /></label
				><label class="editor-label"
					>Maximum length<input type="number" min="0" bind:value={rule.max_length} /></label
				><label class="editor-label"
					>Pattern (regular expression)<input
						bind:value={rule.pattern}
						placeholder="^[A-Z]"
					/></label
				>{/if}
		</div>
		{#if selected && /TEXT|CHAR|INT|REAL|NUMERIC|DOUBLE|BOOLEAN|UUID/i.test(selected.type)}
			<label class="editor-label"
				>Allowed values · one per line<textarea
					rows="3"
					bind:value={choices}
					placeholder="Leave blank to allow any value"></textarea></label
			>
		{/if}
		<div class="editor-actions">
			<button
				class="btn"
				disabled={busy}
				onclick={() => {
					rule = {};
					choices = '';
				}}>Clear rules</button
			><button class="btn" disabled={busy} onclick={save}>Save value rules</button>
		</div>{/if}
</section>
{#if saved}<p class="field-help" role="status">{saved}</p>{/if}{#if error}<p
		class="notice"
		role="alert"
	>
		{error}
	</p>{/if}

<section class="editor-section">
	<h3>Create a many-to-many relationship</h3>
	<p>
		Create a junction collection with two foreign keys, a unique pair constraint and indexes. New
		junction APIs start as administrator-only.
	</p>
	<div class="editor-grid">
		<label class="editor-label">This collection<input value={table} readonly /></label><label
			class="editor-label"
			>Connect to<select bind:value={junctionTarget}
				><option value="">Choose collection</option>{#each collections.tables as t}<option
						>{t}</option
					>{/each}</select
			></label
		><label class="editor-label"
			>Junction collection<input bind:value={junction} placeholder="project_members" /></label
		><label class="editor-label">Source foreign-key column<input bind:value={leftColumn} /></label
		><label class="editor-label">Target foreign-key column<input bind:value={rightColumn} /></label>
	</div>
	<button
		type="button"
		class="btn primary"
		disabled={busy || !junction || !junctionTarget}
		onclick={createMany}>Create junction collection</button
	>
	<p class="field-help">
		After assigning permissions, use record editing to connect/disconnect records or expand the
		generated relationship alias in the API.
	</p>
</section>
