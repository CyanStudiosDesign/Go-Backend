<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { collections } from '$lib/collections.svelte';
	import { api } from '$lib/api';
	import Icon from '$lib/components/Icon.svelte';
	import NewCollectionModal from '$lib/components/NewCollectionModal.svelte';
	let newCollection = $state(false),
		name = $state('Your workspace'),
		users = $state<number | null>(null),
		files = $state<number | null>(null),
		bytes = $state(0),
		health = $state('Checking connection'),
		maintenance = $state(false);
	onMount(() => {
		api
			.projectSettings()
			.then((d) => {
				name = d.settings.name;
				maintenance = d.settings.maintenance_mode;
			})
			.catch(() => {});
		api
			.getAuthOverview()
			.then((d) => (users = d.total_users))
			.catch(() => {});
		api
			.managedFiles()
			.then((d) => {
				files = d.totalItems;
				bytes = d.totalBytes;
			})
			.catch(() => {});
		api
			.projectHealth()
			.then((d) => (health = d.database === 'connected' ? 'Connected' : 'Disconnected'))
			.catch(() => (health = 'Unavailable'));
	});
	const destinations = [
		{
			href: '/authentication',
			icon: 'shield',
			title: 'Authentication',
			description: 'Manage users and sign-in settings.'
		},
		{
			href: '/files',
			icon: 'folder',
			title: 'File Storage',
			description: 'Browse the files behind your records.'
		},
		{
			href: '/settings',
			icon: 'gear',
			title: 'Project Settings',
			description: 'Make this backend work your way.'
		}
	];
</script>

<svelte:head
	><title>Overview · Cyan</title><meta
		name="description"
		content="Your Cyan backend workspace."
	/></svelte:head
>
<div class="page-container overview-page">
	<div class="overview-heading">
		<div>
			<p class="eyebrow">Workspace overview</p>
			<h1>{name}</h1>
			<p class="page-description">Everything behind your application. All in one place.</p>
		</div>
		<button class="btn primary" onclick={() => (newCollection = true)}
			><Icon name="plus" class="h-4 w-4" />New Collection</button
		>
	</div>
	<div class="summary-strip">
		<div>
			<span>Collections</span><strong>{collections.loaded ? collections.tables.length : '—'}</strong
			>
			<p>Your application’s data</p>
		</div>
		<a href="/authentication/users"
			><span>App Users</span><strong>{users ?? '—'}</strong>
			<p>People using your application</p></a
		><a href="/files"
			><span>File Storage</span><strong>{files ?? '—'}<small> files</small></strong>
			<p>{(bytes / 1048576).toFixed(1)} MB of stored files</p></a
		><a href="/settings"
			><span>Database</span><strong class="status-value"
				><span class:connected={health === 'Connected'}></span>{health}</strong
			>
			<p>{maintenance ? 'Maintenance mode is on' : 'PostgreSQL · Ready when you are'}</p></a
		>
	</div>
	<section class="panel collection-panel">
		<div class="panel-heading">
			<div>
				<h2>Collections</h2>
				<p class="section-caption">The foundation of your application.</p>
			</div>
			<span class="badge">{collections.tables.length} total</span>
		</div>
		{#if collections.tables.length}<div class="overview-collections">
				{#each collections.tables as table}<a href={`/collections/${encodeURIComponent(table)}`}
						><span class="collection-glyph"><Icon name="database" class="h-5 w-5" /></span>
						<div><strong>{table}</strong><span>View records and manage schema</span></div>
						<Icon name="chevronRight" class="h-4 w-4" /></a
					>{/each}
			</div>{:else}<div class="empty-state">
				<span class="empty-icon"><Icon name="database" class="h-6 w-6" /></span>
				<h2>A place for your data.</h2>
				<p>Create a collection to start building your application.</p>
				<button class="btn" onclick={() => (newCollection = true)}
					>Create Your First Collection</button
				>
			</div>{/if}
	</section>
	<div class="destination-grid">
		{#each destinations as item}<a href={item.href}
				><Icon name={item.icon} class="h-5 w-5" />
				<h2>{item.title}</h2>
				<p>{item.description}</p>
				<span>Open <Icon name="arrowRight" class="h-3.5 w-3.5" /></span></a
			>{/each}
	</div>
	<div class="local-note">
		<Icon name="lock" class="h-4 w-4" /><span
			>Built on your infrastructure. Your data stays where you put it.</span
		>
	</div>
</div>
{#if newCollection}<NewCollectionModal
		onclose={() => (newCollection = false)}
		oncreated={(name) => {
			newCollection = false;
			goto(`/collections/${encodeURIComponent(name)}`);
		}}
	/>{/if}

<style>
	.overview-page {
		padding-top: 55px;
		max-width: 1300px;
	}
	.overview-heading {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 24px;
		margin-bottom: 39px;
	}
	.overview-heading h1 {
		font-size: 2.6rem;
		letter-spacing: -0.05em;
		font-weight: 650;
		margin-top: 12px;
	}
	.overview-heading .page-description {
		margin-top: 12px;
	}
	.summary-strip {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		border: 1px solid var(--separator);
		background: var(--surface);
		border-radius: var(--radius-lg);
		padding: 26px 0;
		margin-bottom: 32px;
	}
	.summary-strip > div,
	.summary-strip > a {
		padding: 0 26px;
		min-width: 0;
		border-right: 1px solid var(--separator);
	}
	.summary-strip > :last-child {
		border: 0;
	}
	.summary-strip span {
		font-size: var(--text-xs);
		color: var(--secondary);
	}
	.summary-strip strong {
		display: block;
		margin: 11px 0 5px;
		font-size: 2rem;
		font-weight: 550;
		letter-spacing: -0.04em;
		line-height: 1.3;
	}
	.summary-strip small {
		margin-left: 4px;
		font-size: var(--text-sm);
		letter-spacing: 0;
		color: var(--secondary);
		font-weight: 400;
	}
	.summary-strip p {
		font-size: var(--text-xs);
		color: var(--secondary);
	}
	.summary-strip .status-value {
		font-size: 1.0625rem;
		margin: 20px 0 16px;
		letter-spacing: -0.02em;
		display: flex;
		align-items: center;
		gap: 8px;
	}
	.status-value > span {
		width: 7px;
		height: 7px;
		border-radius: 50%;
		background: var(--danger);
		flex-shrink: 0;
	}
	.status-value > span.connected {
		background: var(--success);
	}
	.section-caption {
		font-size: var(--text-xs);
		color: var(--secondary);
		margin-top: 4px;
	}
	.overview-collections {
		display: grid;
		grid-template-columns: 1fr 1fr;
	}
	.overview-collections > a {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 22px 24px;
		border-bottom: 1px solid var(--separator);
		transition: background 0.15s;
	}
	.overview-collections > a:nth-child(odd) {
		border-right: 1px solid var(--separator);
	}
	.overview-collections > a:hover {
		background: var(--surface-secondary);
	}
	.collection-glyph {
		width: 39px;
		height: 39px;
		border-radius: var(--radius-lg);
		display: grid;
		place-items: center;
		background: var(--accent-soft);
		color: var(--accent);
		flex-shrink: 0;
	}
	.overview-collections strong {
		display: block;
		font-size: var(--text-sm);
		font-weight: 550;
	}
	.overview-collections div > span {
		font-size: var(--text-xs);
		color: var(--secondary);
		display: block;
		margin-top: 3px;
	}
	.overview-collections > a > :global(svg) {
		margin-left: auto;
		color: var(--secondary);
	}
	.destination-grid {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 16px;
		margin-top: 24px;
	}
	.destination-grid > a {
		padding: 24px;
		border: 1px solid var(--separator);
		border-radius: var(--radius-lg);
		background: var(--surface);
		transition:
			box-shadow 0.2s,
			border-color 0.2s;
	}
	.destination-grid > a:hover {
		border-color: var(--accent);
		box-shadow: var(--shadow);
	}
	.destination-grid > a > :global(svg) {
		color: var(--secondary);
		margin-bottom: 18px;
	}
	.destination-grid h2 {
		font-size: var(--text-sm);
		font-weight: 600;
	}
	.destination-grid p {
		font-size: var(--text-xs);
		color: var(--secondary);
		margin-top: 6px;
		line-height: 1.6;
	}
	.destination-grid span {
		display: flex;
		align-items: center;
		gap: 6px;
		font-size: var(--text-xs);
		color: var(--accent);
		margin-top: 22px;
	}
	.local-note {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 8px;
		color: var(--secondary);
		font-size: var(--text-xs);
		margin-top: 37px;
	}
	@media (max-width: 1100px) {
		.summary-strip > div,
		.summary-strip > a {
			padding: 0 18px;
		}
		.summary-strip p {
			line-height: 1.5;
		}
		.summary-strip .status-value {
			font-size: var(--text-sm);
		}
		.overview-heading h1 {
			font-size: 2.2rem;
		}
	}
	@media (max-width: 760px) {
		.overview-page {
			padding-top: 30px;
		}
		.overview-heading {
			flex-wrap: wrap;
			margin-bottom: 28px;
		}
		.overview-heading h1 {
			font-size: 2.1rem;
		}
		.summary-strip {
			grid-template-columns: 1fr 1fr;
			padding: 0;
		}
		.summary-strip > div,
		.summary-strip > a {
			padding: 22px;
			border-bottom: 1px solid var(--separator);
		}
		.summary-strip > :nth-child(even) {
			border-right: 0;
		}
		.summary-strip > :nth-last-child(-n + 2) {
			border-bottom: 0;
		}
		.overview-collections {
			grid-template-columns: 1fr;
		}
		.overview-collections > a:nth-child(odd) {
			border-right: 0;
		}
		.destination-grid {
			grid-template-columns: 1fr;
		}
		.destination-grid > a {
			padding: 20px;
			display: grid;
			grid-template-columns: 28px 1fr;
			column-gap: 12px;
		}
		.destination-grid > a > :global(svg) {
			grid-row: 1/3;
			margin: 0;
		}
		.destination-grid p {
			margin-top: 3px;
		}
		.destination-grid span {
			grid-column: 2;
			margin-top: 12px;
		}
		.local-note {
			align-items: flex-start;
			text-align: center;
			line-height: 1.6;
		}
	}
</style>
