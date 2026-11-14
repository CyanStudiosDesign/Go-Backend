<script lang="ts">
	import Modal from './Modal.svelte';
	import Icon from './Icon.svelte';
	import { api, ApiError } from '$lib/api';
	import { COLLECTION_OPERATIONS, COLLECTION_RULE_KINDS } from '$lib/types';
	import type { Column, CollectionOperation, CollectionRuleKind } from '$lib/types';

	let { table, columns, onclose }: { table: string; columns: Column[]; onclose: () => void } =
		$props();
	let rules = $state<
		Record<CollectionOperation, { rule: CollectionRuleKind; ownerColumn: string }>
	>({
		create: { rule: 'admin', ownerColumn: '' },
		read: { rule: 'admin', ownerColumn: '' },
		update: { rule: 'admin', ownerColumn: '' },
		delete: { rule: 'admin', ownerColumn: '' }
	});
	let loading = $state(true);
	let busy = $state(false);
	let error = $state('');
	let savedOperation = $state<CollectionOperation | null>(null);
	let candidateColumns = $derived(columns.filter((column) => column.name !== 'id'));

	$effect(() => {
		load();
	});

	async function load() {
		loading = true;
		try {
			for (const item of await api.getRules(table)) {
				rules[item.operation] = { rule: item.rule, ownerColumn: item.owner_column ?? '' };
			}
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
		} finally {
			loading = false;
		}
	}

	async function saveRule(operation: CollectionOperation) {
		error = '';
		busy = true;
		savedOperation = null;
		const value = rules[operation];
		try {
			await api.setRule(
				table,
				operation,
				value.rule,
				value.rule === 'owner' ? value.ownerColumn : undefined
			);
			savedOperation = operation;
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
		} finally {
			busy = false;
		}
	}
</script>

<Modal title={`Permissions · "${table}"`} {onclose} width="max-w-xl">
	<div class="space-y-5">
		<p class="text-sm text-gray-500">
			Collection access is independent from project authentication. Choose whether each operation is
			public, available to any project user, restricted to the record owner, or admin-only.
		</p>
		{#if loading}
			<p class="text-sm text-gray-400">Loading permissions...</p>
		{:else}
			<div class="space-y-2">
				{#each COLLECTION_OPERATIONS as operation (operation)}
					<div class="flex items-center gap-2 rounded-lg border border-gray-200 p-2.5">
						<span class="w-16 text-sm font-medium text-gray-700 capitalize">{operation}</span>
						<select
							bind:value={rules[operation].rule}
							class="rounded-lg border border-gray-300 px-2 py-1.5 text-sm"
						>
							{#each COLLECTION_RULE_KINDS as kind (kind)}<option value={kind}>{kind}</option
								>{/each}
						</select>
						{#if rules[operation].rule === 'owner'}
							<select
								bind:value={rules[operation].ownerColumn}
								class="min-w-0 flex-1 rounded-lg border border-gray-300 px-2 py-1.5 text-sm"
							>
								<option value="">owner column…</option>
								{#each candidateColumns as column (column.name)}<option value={column.name}
										>{column.name}</option
									>{/each}
							</select>
						{:else}<div class="flex-1"></div>{/if}
						<button
							type="button"
							onclick={() => saveRule(operation)}
							disabled={busy ||
								(rules[operation].rule === 'owner' && !rules[operation].ownerColumn)}
							class="rounded-lg border border-gray-300 px-2.5 py-1.5 text-xs font-medium hover:bg-gray-50 disabled:opacity-50"
						>
							{savedOperation === operation ? 'Saved' : 'Save'}
						</button>
					</div>
				{/each}
			</div>
			<div class="rounded-lg bg-gray-50 p-3 text-xs leading-5 text-gray-500">
				<strong>authenticated</strong> accepts any active project user. <strong>owner</strong>
				compares the configured column with that user's UUID. <strong>admin</strong> requires the dashboard
				administrator session.
			</div>
		{/if}
		{#if error}<p class="rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</p>{/if}
	</div>
</Modal>
