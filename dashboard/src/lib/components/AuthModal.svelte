<script lang="ts">
	import Modal from './Modal.svelte';
	import Icon from './Icon.svelte';
	import { api, ApiError } from '$lib/api';
	import { COLLECTION_OPERATIONS, COLLECTION_RULE_KINDS } from '$lib/types';
	import type { Column, CollectionOperation, CollectionRule, CollectionRuleKind } from '$lib/types';

	let {
		table,
		columns,
		onclose
	}: {
		table: string;
		columns: Column[];
		onclose: () => void;
	} = $props();

	// undefined = still checking, null = not enabled, string = identity column
	let identityColumn = $state<string | null | undefined>(undefined);
	let selectedIdentityColumn = $state('');
	let rules = $state<
		Record<CollectionOperation, { rule: CollectionRuleKind; ownerColumn: string }>
	>({
		create: { rule: 'authenticated', ownerColumn: '' },
		read: { rule: 'public', ownerColumn: '' },
		update: { rule: 'owner', ownerColumn: '' },
		delete: { rule: 'owner', ownerColumn: '' }
	});

	let loading = $state(true);
	let busy = $state(false);
	let error = $state('');
	let savedOperation = $state<CollectionOperation | null>(null);

	let candidateColumns = $derived(columns.filter((c) => c.name !== 'id'));

	$effect(() => {
		load();
	});

	async function load() {
		loading = true;
		error = '';
		try {
			const status = await api.getAuthStatus(table);
			identityColumn = status.identity_column;
			await loadRules();
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) {
				identityColumn = null;
				if (candidateColumns.length > 0) selectedIdentityColumn = candidateColumns[0].name;
			} else {
				error = err instanceof ApiError ? err.message : 'Something went wrong';
			}
		} finally {
			loading = false;
		}
	}

	async function loadRules() {
		const existing = await api.getRules(table);
		for (const r of existing) {
			rules[r.operation] = { rule: r.rule, ownerColumn: r.owner_column ?? '' };
		}
	}

	async function enable() {
		if (!selectedIdentityColumn) return;
		error = '';
		busy = true;
		try {
			await api.enableAuth(table, selectedIdentityColumn);
			identityColumn = selectedIdentityColumn;
			await loadRules();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
		} finally {
			busy = false;
		}
	}

	async function saveRule(operation: CollectionOperation) {
		error = '';
		busy = true;
		savedOperation = null;
		const { rule, ownerColumn } = rules[operation];
		try {
			await api.setRule(table, operation, rule, rule === 'owner' ? ownerColumn : undefined);
			savedOperation = operation;
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Something went wrong';
		} finally {
			busy = false;
		}
	}
</script>

<Modal title={`Auth · "${table}"`} {onclose} width="max-w-lg">
	<div class="space-y-5">
		<p class="text-sm text-gray-500">
			End-user login for rows in this table &mdash; separate from your own admin login. Enabling it
			lets rows in <span class="font-medium text-gray-700">{table}</span> register and log in to get a
			per-row access token, and lets you control which operations require it.
		</p>

		{#if loading}
			<p class="text-sm text-gray-400">Loading...</p>
		{:else if identityColumn === null}
			<div class="space-y-3 rounded-lg border border-gray-200 p-4">
				<div class="flex items-center gap-2 text-sm font-medium text-gray-900">
					<Icon name="lock" class="h-4 w-4 text-gray-400" /> Auth is not enabled for this collection
				</div>
				<label class="block text-sm text-gray-700">
					Identity column
					<span class="block text-xs font-normal text-gray-400">
						Used as the login username/email. A <code>password_hash</code> column is added automatically.
					</span>
					<select
						bind:value={selectedIdentityColumn}
						class="mt-1 w-full rounded-lg border border-gray-300 px-3 py-1.5 text-sm focus:border-gray-900 focus:outline-none"
					>
						{#each candidateColumns as col (col.name)}
							<option value={col.name}>{col.name}</option>
						{/each}
					</select>
				</label>
				<button
					type="button"
					onclick={enable}
					disabled={busy || !selectedIdentityColumn}
					class="flex items-center gap-1.5 rounded-lg bg-primary px-3 py-1.5 text-sm font-medium text-primary-fg hover:bg-primary-hover disabled:opacity-50"
				>
					<Icon name="lock" class="h-4 w-4" /> Enable auth
				</button>
			</div>
		{:else}
			<div class="rounded-lg border border-gray-200 p-4">
				<div class="flex items-center gap-2 text-sm font-medium text-gray-900">
					<Icon name="check" class="h-4 w-4 text-green-600" /> Auth enabled &mdash; identity column
					<code class="rounded bg-gray-100 px-1.5 py-0.5">{identityColumn}</code>
				</div>
				<p class="mt-1 text-xs text-gray-400">
					End users log in at <code>POST /api/{table}/auth/login</code> and register at
					<code>POST /api/{table}/auth/register</code>.
				</p>
			</div>

			<div>
				<span class="mb-2 block text-sm font-medium text-gray-700">Access rules</span>
				<div class="space-y-2">
					{#each COLLECTION_OPERATIONS as operation (operation)}
						<div class="flex items-center gap-2">
							<span class="w-16 text-sm text-gray-700 capitalize">{operation}</span>
							<select
								bind:value={rules[operation].rule}
								class="rounded-lg border border-gray-300 px-2 py-1.5 text-sm focus:border-gray-900 focus:outline-none"
							>
								{#each COLLECTION_RULE_KINDS as kind (kind)}
									<option value={kind}>{kind}</option>
								{/each}
							</select>
							{#if rules[operation].rule === 'owner'}
								<select
									bind:value={rules[operation].ownerColumn}
									class="flex-1 rounded-lg border border-gray-300 px-2 py-1.5 text-sm focus:border-gray-900 focus:outline-none"
								>
									<option value="">owner column&hellip;</option>
									{#each candidateColumns as col (col.name)}
										<option value={col.name}>{col.name}</option>
									{/each}
								</select>
							{:else}
								<div class="flex-1"></div>
							{/if}
							<button
								type="button"
								onclick={() => saveRule(operation)}
								disabled={busy ||
									(rules[operation].rule === 'owner' && !rules[operation].ownerColumn)}
								class="rounded-lg border border-gray-300 px-2.5 py-1.5 text-xs font-medium text-gray-700 hover:bg-gray-50 disabled:opacity-50"
							>
								{savedOperation === operation ? 'Saved' : 'Save'}
							</button>
						</div>
					{/each}
				</div>
				<p class="mt-2 text-xs text-gray-400">
					<span class="font-medium">public</span>: anyone.
					<span class="font-medium">authenticated</span>: any logged-in row from this collection.
					<span class="font-medium">owner</span>: only the row whose owner column matches the
					caller.
				</p>
			</div>
		{/if}

		{#if error}
			<p class="rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700">{error}</p>
		{/if}
	</div>
</Modal>
