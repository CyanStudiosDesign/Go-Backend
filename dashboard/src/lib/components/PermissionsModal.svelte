<script lang="ts">
	import { onMount } from 'svelte';
	import Modal from './Modal.svelte';
	import { api } from '$lib/api';
	import { COLLECTION_OPERATIONS } from '$lib/types';
	import type { Column, Role, RolePolicy, CollectionOperation } from '$lib/types';
	let { table, columns, onclose }: { table: string; columns: Column[]; onclose: () => void } =
		$props();
	let roles = $state<Role[]>([]),
		policies = $state<RolePolicy[]>([]),
		busy = $state(true),
		error = $state(''),
		saved = $state(false);
	let conditionDrafts = $state<Record<string, string>>({});
	let roleID = $state(''),
		roleName = $state('');
	const builtins = [
		{ id: 'public', name: 'Public' },
		{ id: 'authenticated', name: 'Authenticated' }
	];
	function cell(role: string, operation: CollectionOperation) {
		return policies.find((p) => p.role === role && p.operation === operation)!;
	}
	async function load() {
		busy = true;
		policies = [];
		try {
			roles = await api.roles();
			const existing = await api.policies(table);
			policies = [...builtins, ...roles].flatMap((role) =>
				COLLECTION_OPERATIONS.map(
					(operation) =>
						existing.find((p) => p.role === role.id && p.operation === operation) ?? {
							role: role.id,
							operation,
							mode: 'none' as const,
							column: ''
						}
				)
			);
			conditionDrafts = Object.fromEntries(
				policies.map((p) => [
					p.role + ':' + p.operation,
					JSON.stringify(p.condition ?? {}, null, 2)
				])
			);
			if (!existing.length) {
				for (const rule of await api.getRules(table)) {
					const role = rule.rule === 'public' ? 'public' : 'authenticated';
					if (rule.rule === 'admin') continue;
					const p = cell(role, rule.operation);
					p.mode = rule.rule === 'owner' ? 'owner' : 'all';
					p.column = rule.owner_column ?? '';
				}
			}
		} catch (e) {
			error = e instanceof Error ? e.message : 'Unable to load permissions';
		} finally {
			busy = false;
		}
	}
	onMount(load);
	async function save() {
		busy = true;
		error = '';
		saved = false;
		try {
			for (const p of policies) {
				const parsed = JSON.parse(conditionDrafts[p.role + ':' + p.operation] || '{}');
				if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed))
					throw Error('Conditions must be JSON filter objects');
				p.condition = parsed;
			}
			await api.savePolicies(
				table,
				policies.map((p) => ({
					...p,
					column: p.mode === 'owner' || p.mode === 'member' ? p.column : ''
				}))
			);
			saved = true;
		} catch (e) {
			error = e instanceof Error ? e.message : 'Save failed';
		} finally {
			busy = false;
		}
	}
	async function addRole() {
		try {
			const draft = structuredClone($state.snapshot(policies));
			const conditions = { ...conditionDrafts };
			await api.saveRole(roleID, roleName);
			roleID = '';
			roleName = '';
			await load();
			conditionDrafts = { ...conditionDrafts, ...conditions };
			for (const previous of draft) {
				const index = policies.findIndex(
					(p) => p.role === previous.role && p.operation === previous.operation
				);
				if (index >= 0) policies[index] = previous;
			}
		} catch (e) {
			error = e instanceof Error ? e.message : 'Role creation failed';
		}
	}
</script>

<Modal title={`Permissions · ${table}`} {onclose} width="max-w-5xl">
	<div class="editor-stack">
		<p class="field-help">
			Grant access per role and operation. Unspecified access is denied. Matching grants combine;
			field restrictions still apply. Administrators retain full access.
		</p>
		{#if error}<p class="notice" role="alert">{error}</p>{/if}
		{#if busy && !policies.length}<p>Loading permissions…</p>{:else}
			<div class="overflow-x-auto">
				<table class="data-grid">
					<thead
						><tr
							><th>Role</th>{#each COLLECTION_OPERATIONS as op}<th class="capitalize">{op}</th
								>{/each}</tr
						></thead
					><tbody>
						<tr
							><td><strong>Administrator</strong></td>{#each COLLECTION_OPERATIONS as op}<td
									><span class="field-help">Full access</span></td
								>{/each}</tr
						>
						{#each [...builtins, ...roles] as role}<tr
								><td
									><strong>{role.name}</strong>
									<p class="field-help">{role.id}</p></td
								>
								{#each COLLECTION_OPERATIONS as op}{@const p = cell(role.id, op)}<td
										><label class="editor-label"
											><span class="sr-only">{role.name} {op} access</span><select
												bind:value={p.mode}
												onchange={() => (saved = false)}
											>
												<option value="none">No access</option><option value="all"
													>All records</option
												>{#if role.id !== 'public'}<option value="owner">Own records</option><option
														value="member">Team / project members</option
													>{/if}</select
											></label
										>
										{#if p.mode === 'owner' || p.mode === 'member'}<label class="editor-label mt-2"
												><span class="field-help"
													>{p.mode === 'owner'
														? 'User UUID column'
														: 'Membership scope column'}</span
												><select bind:value={p.column}
													><option value="">Choose column</option
													>{#each columns.filter((c) => c.name !== 'id') as c}<option value={c.name}
															>{c.name}</option
														>{/each}</select
												></label
											>{/if}
										<details class="mt-2">
											<summary class="text-xs">Custom condition</summary><label class="editor-label"
												><span class="sr-only">{role.name} {op} condition</span><textarea
													rows="4"
													class="font-mono text-xs"
													value={conditionDrafts[role.id + ':' + op] ?? '{}'}
													oninput={(e) => {
														conditionDrafts[role.id + ':' + op] = e.currentTarget.value;
														saved = false;
													}}></textarea></label
											>
											<p class="field-help">
												AND/OR filters; use $auth.id for the signed-in user. Applies to old and new
												rows on updates.
											</p>
										</details></td
									>{/each}
							</tr>{/each}</tbody
					>
				</table>
			</div>
			<p class="field-help">
				“All” and “Own” custom-role grants require a global role assignment. Membership grants match
				the record’s scope value against that user’s scoped role assignment. <a href="/roles"
					>Manage users and memberships →</a
				>
			</p>
			<div class="editor-section">
				<h3>Create a custom role</h3>
				<div class="editor-grid">
					<label class="editor-label"
						>Role identifier<input
							bind:value={roleID}
							placeholder="editor"
							pattern="[a-z][a-z0-9_]*"
						/></label
					><label class="editor-label"
						>Display name<input bind:value={roleName} placeholder="Editor" /></label
					>
				</div>
				<div class="editor-actions">
					<button class="btn" disabled={!roleID || !roleName || busy} onclick={addRole}
						>Add role</button
					>
				</div>
			</div>
			<div class="editor-actions">
				<span class="field-help">{saved ? 'Permissions saved' : ''}</span><button
					class="btn"
					onclick={onclose}>Close</button
				><button
					class="btn primary"
					disabled={busy ||
						policies.some((p) => (p.mode === 'owner' || p.mode === 'member') && !p.column)}
					onclick={save}>{busy ? 'Saving…' : 'Save permissions'}</button
				>
			</div>
		{/if}
	</div>
</Modal>
