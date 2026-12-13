<script lang="ts">
	import { api } from '$lib/api';
	let sql = $state('SELECT now() AS server_time;'),
		allowWrite = $state(false),
		busy = $state(false),
		error = $state('');
	let result = $state<Awaited<ReturnType<typeof api.sql>> | null>(null);
	async function run() {
		busy = true;
		error = '';
		result = null;
		try {
			result = await api.sql(sql, allowWrite);
		} catch (e) {
			error = e instanceof Error ? e.message : 'SQL failed';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>SQL Editor · Cyan</title></svelte:head>
<div class="page-container editor-stack">
	<header>
		<p class="eyebrow">Database tools</p>
		<h1 class="page-title mt-2">SQL Editor</h1>
		<p class="page-description">Run one statement against this project’s PostgreSQL database.</p>
	</header>
	<section class="panel editor-stack p-6">
		<p class="notice">
			Administrator access. SQL bypasses generated API permissions, validation and Go hooks. Use
			schema tools for managed migrations and back up before changing data.
		</p>
		<label class="editor-label"
			>SQL statement<textarea class="font-mono" rows="10" bind:value={sql} spellcheck="false"
			></textarea></label
		>
		<div class="editor-actions">
			<label class="editor-checks"
				><input type="checkbox" bind:checked={allowWrite} />Allow writes and schema changes</label
			><button class="btn primary" disabled={busy || !sql.trim()} onclick={run}
				>{busy ? 'Running…' : allowWrite ? 'Run SQL with writes' : 'Run read-only SQL'}</button
			>
		</div>
		<p class="field-help">
			5-second statement timeout · 1,000 displayed rows · transaction-control statements are
			disabled.
		</p>
		{#if error}<p class="notice" role="alert">{error}</p>{/if}
	</section>
	{#if result}<section class="panel overflow-x-auto">
			<div class="p-4 text-sm">
				{result.rows.length} rows · {result.duration_ms} ms {result.truncated
					? '· Results truncated'
					: ''}
			</div>
			{#if result.columns.length}<table class="data-grid">
					<thead
						><tr
							>{#each result.columns as c}<th>{c}</th>{/each}</tr
						></thead
					><tbody
						>{#each result.rows as row}<tr
								>{#each result.columns as c}<td class="font-mono text-xs"
										>{row[c] === null
											? 'NULL'
											: typeof row[c] === 'object'
												? JSON.stringify(row[c])
												: String(row[c] ?? '')}</td
									>{/each}</tr
							>{/each}</tbody
					>
				</table>{:else}<p class="p-6">Statement completed.</p>{/if}
		</section>{/if}
</div>
