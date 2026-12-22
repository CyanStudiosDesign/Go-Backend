<script lang="ts">
	import { api } from '$lib/api';
	import Icon from '$lib/components/Icon.svelte';

	let source = $state(`{
  "version": 1,
  "collections": [],
  "roles": []
}`);
	let plan = $state<{ current_hash: string; changes: string[]; destructive: boolean; warnings: string[] } | null>(null);
	let error = $state('');
	let message = $state('');
	let busy = $state(false);
	let allowDestructive = $state(false);

	function parse() {
		try {
			const value = JSON.parse(source);
			if (!value || typeof value !== 'object') throw new Error('Schema must be a JSON object.');
			return value;
		} catch (e) {
			throw new Error(e instanceof Error ? e.message : 'Invalid JSON schema.');
		}
	}

	async function preview() {
		busy = true;
		error = '';
		message = '';
		try {
			plan = await api.schemaPlan(parse());
			message = 'Schema validated. Review the plan before applying it.';
		} catch (e) {
			plan = null;
			error = e instanceof Error ? e.message : 'Schema validation failed.';
		} finally {
			busy = false;
		}
	}

	async function apply() {
		if (!plan) return;
		busy = true;
		error = '';
		message = '';
		try {
			const result = await api.schemaApply(parse(), plan.current_hash, allowDestructive);
			plan = { ...plan, ...result };
			message = 'Schema applied successfully.';
		} catch (e) {
			error = e instanceof Error ? e.message : 'Schema apply failed.';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Schema Builder · Harbour</title></svelte:head>

<div class="page-container schema-page">
	<header class="page-header">
		<div>
			<p class="eyebrow">Database design</p>
			<h1 class="page-title mt-2">Schema Builder</h1>
			<p class="page-description">Paste an AI-generated schema, review the migration, then apply it to Harbour.</p>
		</div>
	</header>

	{#if error}<p class="notice error" role="alert">{error}</p>{/if}
	{#if message}<p class="notice success" aria-live="polite">{message}</p>{/if}

	<div class="schema-grid">
		<section class="panel editor-panel">
			<div class="panel-heading">
				<div><h2>Schema definition</h2><p>JSON is accepted. Include collections, relationships, roles, and permissions.</p></div>
				<Icon name="code" class="h-4 w-4 text-gray-500" />
			</div>
			<textarea aria-label="Schema JSON" bind:value={source} spellcheck="false"></textarea>
			<div class="editor-actions"><button class="btn secondary" disabled={busy} onclick={preview}>{busy ? 'Checking…' : 'Preview diff'}</button></div>
		</section>

		<section class="panel plan-panel">
			<div class="panel-heading"><div><h2>Review plan</h2><p>Nothing changes until you apply an approved plan.</p></div><Icon name="document" class="h-4 w-4 text-gray-500" /></div>
			{#if plan}
				{#if plan.changes.length}<ul class="changes">{#each plan.changes as change}<li>{change}</li>{/each}</ul>{:else}<p class="empty">No changes detected.</p>{/if}
				{#if plan.warnings.length}<div class="warnings"><strong>Warnings</strong><ul>{#each plan.warnings as warning}<li>{warning}</li>{/each}</ul></div>{/if}
				<label class="destructive"><input type="checkbox" bind:checked={allowDestructive} /> Allow destructive changes</label>
				<button class="btn primary apply" disabled={busy || (plan.destructive && !allowDestructive)} onclick={apply}>{busy ? 'Applying…' : 'Apply schema'}</button>
			{:else}<p class="empty">Paste a schema and choose Preview diff to generate a safe migration plan.</p>{/if}
		</section>
	</div>
</div>

<style>
	.schema-page { max-width: 1180px; }
	.schema-grid { display: grid; grid-template-columns: minmax(0, 1.1fr) minmax(320px, .9fr); gap: 20px; }
	.panel-heading p { margin-top: 5px; color: var(--secondary); font-size: var(--text-xs); line-height: 1.5; }
	textarea { min-height: 520px; width: 100%; resize: vertical; padding: 20px 24px; border: 0; border-top: 1px solid var(--separator); background: var(--canvas); color: var(--primary); font: 13px/1.7 var(--font-mono); outline: none; }
	.editor-actions { display: flex; justify-content: flex-end; padding: 16px 20px; border-top: 1px solid var(--separator); }
	.plan-panel { min-height: 300px; }
	.empty { padding: 24px; color: var(--secondary); font-size: var(--text-sm); line-height: 1.6; }
	.changes { margin: 0; padding: 20px 28px 12px 42px; font: 12px/1.7 var(--font-mono); }
	.warnings { margin: 12px 20px; padding: 14px 16px; border: 1px solid color-mix(in srgb, var(--warning) 40%, transparent); border-radius: 10px; color: var(--warning); font-size: var(--text-xs); }
	.warnings ul { margin: 8px 0 0; padding-left: 18px; }
	.destructive { display: flex; align-items: center; gap: 9px; margin: 18px 20px; font-size: var(--text-sm); }
	.apply { margin: 0 20px 20px; }
	.notice.error { color: var(--danger); }
	.notice.success { color: var(--success); }
	@media (max-width: 880px) { .schema-grid { grid-template-columns: 1fr; } textarea { min-height: 360px; } }
</style>
