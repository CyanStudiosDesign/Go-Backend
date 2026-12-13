<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import type { Role, Membership, AuthUser } from '$lib/types';
	let roles = $state<Role[]>([]),
		members = $state<Membership[]>([]),
		users = $state<AuthUser[]>([]),
		error = $state(''),
		busy = $state(false),
		roleID = $state(''),
		roleName = $state(''),
		user = $state(''),
		role = $state(''),
		scope = $state(''),
		q = $state('');
	async function load() {
		try {
			[roles, members, users] = await Promise.all([
				api.roles(),
				api.memberships(),
				api.getAuthUsers(q)
			]);
		} catch (e) {
			error = e instanceof Error ? e.message : 'Load failed';
		}
	}
	onMount(load);
	async function action(fn: () => Promise<unknown>) {
		busy = true;
		error = '';
		try {
			await fn();
			await load();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Operation failed';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Roles & memberships · Cyan</title></svelte:head>
<div class="page-container editor-stack">
	<header class="page-header">
		<div>
			<p class="eyebrow">Access control</p>
			<h1 class="page-title mt-2">Roles & memberships</h1>
			<p class="page-description">Assign global roles or limit access to a team or project.</p>
		</div>
	</header>
	{#if error}<p class="notice" role="alert">{error}</p>{/if}
	<section class="editor-section">
		<h3>Custom roles</h3>
		<div class="editor-grid">
			<label class="editor-label"
				>Identifier<input bind:value={roleID} placeholder="editor" /></label
			><label class="editor-label"
				>Display name<input bind:value={roleName} placeholder="Editor" /></label
			>
		</div>
		<div class="editor-actions">
			<button
				class="btn"
				disabled={busy || !roleID || !roleName}
				onclick={() =>
					action(async () => {
						await api.saveRole(roleID, roleName);
						roleID = '';
						roleName = '';
					})}>Create role</button
			>
		</div>
		{#each roles as item}<div class="flex items-center justify-between rounded border p-3">
				<span class="text-sm"
					>{item.name} <code class="ml-2 text-xs text-gray-500">{item.id}</code></span
				><button
					class="text-xs text-red-600"
					disabled={busy}
					onclick={() => {
						if (confirm(`Delete ${item.name} and its memberships and grants?`))
							action(() => api.deleteRole(item.id));
					}}>Delete</button
				>
			</div>{/each}
	</section>
	<section class="editor-section">
		<h3>Assign access</h3>
		<p>
			Leave scope empty for a global role. For team/project membership, enter the exact value stored
			in that collection’s membership scope column.
		</p>
		<div class="flex gap-2">
			<input
				class="min-w-0 flex-1 rounded border p-2 text-sm"
				aria-label="Search users"
				bind:value={q}
				placeholder="Find user by email"
			/><button class="btn" onclick={load}>Find users</button>
		</div>
		<div class="editor-grid">
			<label class="editor-label"
				>User<select bind:value={user}
					><option value="">Choose user</option>{#each users as u}<option value={u.id}
							>{u.email}</option
						>{/each}</select
				></label
			><label class="editor-label"
				>Role<select bind:value={role}
					><option value="">Choose role</option>{#each roles as item}<option value={item.id}
							>{item.name}</option
						>{/each}</select
				></label
			><label class="editor-label"
				>Team / project scope<input
					bind:value={scope}
					placeholder="Global role, or e.g. team UUID"
				/></label
			>
		</div>
		<div class="editor-actions">
			<button
				class="btn primary"
				disabled={busy || !user || !role}
				onclick={() =>
					action(async () => {
						await api.saveMembership({ user_id: user, role_id: role, scope });
						scope = '';
					})}>Assign role</button
			>
		</div>
	</section>
	<section class="panel overflow-x-auto">
		<table class="data-grid">
			<thead><tr><th>User</th><th>Role</th><th>Scope</th><th>Action</th></tr></thead><tbody
				>{#each members as m}<tr
						><td>{m.email}</td><td>{m.role_id}</td><td>{m.scope || 'Global'}</td><td
							><button
								class="text-red-600"
								disabled={busy}
								onclick={() =>
									action(() =>
										api.saveMembership(
											{ user_id: m.user_id, role_id: m.role_id, scope: m.scope },
											true
										)
									)}>Revoke</button
							></td
						></tr
					>{/each}</tbody
			>
		</table>
		{#if !members.length}<p class="p-6 text-sm text-gray-500">
				No assignments yet. Configure each collection’s permission grid after assigning roles.
			</p>{/if}
	</section>
</div>
