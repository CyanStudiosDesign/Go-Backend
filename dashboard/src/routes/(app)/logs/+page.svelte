<script lang="ts">
	import Icon from '$lib/components/Icon.svelte';
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	let logs = $state<Record<string, unknown>[]>([]),
		error = $state(''),
		busy = $state(false);
	async function load() {
		busy = true;
		error = '';
		try {
			logs = (await api.projectLogs()).reverse();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Load failed';
		} finally {
			busy = false;
		}
	}
	onMount(() => {
		load();
	});
</script>

<svelte:head><title>Error Logs · Cyan</title></svelte:head>
<div class="page-container">
	<header class="page-header">
		<div>
			<p class="eyebrow">Monitoring</p>
			<h1 class="page-title mt-2">Error Logs</h1>
			<p class="page-description">See what happened. Find what needs attention.</p>
		</div>
		<button class="btn" disabled={busy} onclick={load}
			><Icon name="refresh" class="h-4 w-4" />Refresh</button
		>
	</header>
	{#if error}<p class="notice mb-5" role="alert">{error}</p>{/if}
	<section class="panel">
		<div class="panel-heading">
			<h2>Recent Errors</h2>
			<span class="badge">{logs.length} retained</span>
		</div>
		{#each logs as entry}<details class="log-entry">
				<summary
					><span class="log-symbol"><Icon name="alert" class="h-4 w-4" /></span>
					<div>
						<strong>{String(entry.msg ?? 'Request failed')}</strong><span
							>{entry.method ? String(entry.method) : 'Server'}{entry.status
								? ' · ' + String(entry.status)
								: ''}</span
						>
					</div>
					<time>{new Date(String(entry.time ?? '')).toLocaleString()}</time><Icon
						name="chevronDown"
						class="h-3.5 w-3.5"
					/></summary
				>
				<pre>{JSON.stringify(entry, null, 2)}</pre>
			</details>{:else}<div class="empty-state">
				<span class="empty-icon"><Icon name="check" class="h-6 w-6" /></span>
				<h2>{busy ? 'Checking your backend…' : 'All clear.'}</h2>
				<p>No errors in your retained logs.</p>
			</div>{/each}
	</section>
	<p class="mt-5 text-xs text-gray-500">
		Showing up to 200 retained errors. Request bodies, tokens, and query strings stay private.
	</p>
</div>

<style>
	.log-entry {
		border-bottom: 1px solid var(--separator);
	}
	.log-entry:last-child {
		border-bottom: 0;
	}
	.log-entry summary {
		display: flex;
		align-items: center;
		gap: 16px;
		padding: 18px 24px;
		list-style: none;
		font-weight: 400;
	}
	.log-entry summary::-webkit-details-marker {
		display: none;
	}
	.log-symbol {
		display: grid;
		place-items: center;
		width: 32px;
		height: 32px;
		border-radius: var(--radius-md);
		color: var(--danger);
		background: var(--danger-soft);
		flex-shrink: 0;
	}
	.log-entry summary > div {
		flex: 1;
		min-width: 0;
	}
	.log-entry strong {
		display: block;
		font-size: var(--text-sm);
		font-weight: 550;
	}
	.log-entry summary div > span {
		display: block;
		font-size: var(--text-xs);
		color: var(--secondary);
		margin-top: 3px;
	}
	.log-entry time {
		font-size: var(--text-xs);
		color: var(--secondary);
	}
	.log-entry pre {
		margin: 0 24px 24px;
		overflow: auto;
		background: var(--canvas);
		line-height: 1.7;
	}
	.log-entry summary > :global(svg) {
		color: var(--secondary);
	}
	@media (max-width: 760px) {
		.log-entry summary {
			padding: 18px;
			flex-wrap: wrap;
		}
		.log-entry time {
			margin-left: 46px;
			width: calc(100% - 70px);
			margin-top: -7px;
		}
		.log-entry pre {
			margin: 0 18px 18px;
		}
	}
</style>
