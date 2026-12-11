<script lang="ts">
	import type { Snippet } from 'svelte';
	import { onMount, tick } from 'svelte';
	import { goto, afterNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { auth } from '$lib/auth.svelte';
	import { collections } from '$lib/collections.svelte';
	import { api } from '$lib/api';
	import ThemeToggle from '$lib/components/ThemeToggle.svelte';
	import BrandMark from '$lib/components/BrandMark.svelte';
	import Icon from '$lib/components/Icon.svelte';
	import NewCollectionModal from '$lib/components/NewCollectionModal.svelte';
	import HealthIndicator from '$lib/components/HealthIndicator.svelte';
	let { children }: { children: Snippet } = $props();
	let search = $state(''),
		showNewCollection = $state(false),
		mobileOpen = $state(false),
		projectName = $state('Cyan Backend'),
		compact = $state(false);
	let sidebar = $state<HTMLElement>();
	function closeNavigation() {
		mobileOpen = false;
		document.querySelector<HTMLButtonElement>('.mobile-menu')?.focus();
	}
	function navigationKeydown(event: KeyboardEvent) {
		if (!mobileOpen || !compact || !sidebar || event.key !== 'Tab') return;
		const elements = Array.from(sidebar.querySelectorAll<HTMLElement>('a[href],button,input'));
		const first = elements[0],
			last = elements[elements.length - 1];
		if (event.shiftKey && document.activeElement === first) {
			event.preventDefault();
			last?.focus();
		} else if (!event.shiftKey && document.activeElement === last) {
			event.preventDefault();
			first?.focus();
		}
	}
	$effect(() => {
		if (mobileOpen && compact) {
			tick().then(() => sidebar?.querySelector<HTMLElement>('a[href]')?.focus());
		}
	});
	const navigation = [
		{ href: '/', label: 'Overview', icon: 'overview' },
		{ href: '/authentication', label: 'Authentication', icon: 'shield' },
		{ href: '/files', label: 'Files', icon: 'folder' }
	];
	const systemNavigation = [
		{ href: '/logs', label: 'Error Logs', icon: 'activity' },
		{ href: '/settings', label: 'Settings', icon: 'gear' }
	];
	const authNavigation = [
		{ href: '/authentication', label: 'Overview' },
		{ href: '/authentication/users', label: 'Users' },
		{ href: '/authentication/sessions', label: 'Sessions' },
		{ href: '/authentication/settings', label: 'Sign-in Settings' }
	];
	const active = (href: string) =>
		href === '/' ? page.url.pathname === '/' : page.url.pathname.startsWith(href);
	let section = $derived(
		page.url.pathname.startsWith('/collections/')
			? 'Database'
			: page.url.pathname.startsWith('/authentication')
				? 'Authentication'
				: page.url.pathname === '/files'
					? 'Storage'
					: page.url.pathname === '/settings'
						? 'Configuration'
						: page.url.pathname === '/logs'
							? 'Monitoring'
							: 'Workspace'
	);
	let filtered = $derived(
		collections.tables.filter((t) => t.toLowerCase().includes(search.toLowerCase()))
	);
	$effect(() => {
		(async () => {
			if (!auth.checked) await auth.check();
			if (!auth.admin) {
				await goto('/login');
				return;
			}
			if (!collections.loaded) await collections.refresh();
		})();
	});
	onMount(() => {
		const media = window.matchMedia('(max-width:760px)');
		const update = () => {
			compact = media.matches;
			if (!compact) mobileOpen = false;
		};
		update();
		media.addEventListener('change', update);
		api
			.projectSettings()
			.then((data) => (projectName = data.settings.name))
			.catch(() => {});
		return () => media.removeEventListener('change', update);
	});
	afterNavigate(() => (mobileOpen = false));
	async function logout() {
		await auth.logout();
		await goto('/login');
	}
</script>

<svelte:window
	onkeydown={(event) => {
		if (event.key === 'Escape' && mobileOpen) closeNavigation();
		navigationKeydown(event);
	}}
/>
{#if auth.admin}
	<a href="#main-content" class="skip-link">Skip to content</a>
	<div class="workspace">
		{#if mobileOpen}<button
				class="sidebar-scrim"
				aria-label="Close navigation"
				onclick={closeNavigation}
			></button>{/if}
		<aside
			bind:this={sidebar!}
			inert={compact && !mobileOpen}
			aria-hidden={compact && !mobileOpen}
			class:open={mobileOpen}
			class="workspace-sidebar"
			aria-label="Workspace navigation"
		>
			<a href="/" class="brand"
				><span class="brand-mark"><BrandMark /></span><span
					><strong>Cyan</strong><span class="brand-caption">Backend</span></span
				></a
			>
			<button
				class="icon-button mobile-close"
				aria-label="Close navigation"
				onclick={closeNavigation}><Icon name="close" class="h-4 w-4" /></button
			>
			<div class="project-switcher">
				<span class="project-avatar">{projectName.slice(0, 1).toUpperCase()}</span>
				<div class="project-copy"><strong>{projectName}</strong><span>Local workspace</span></div>
			</div>
			<nav aria-label="Main navigation" class="primary-navigation">
				{#each navigation as item}<a
						href={item.href}
						class:active={active(item.href)}
						aria-current={active(item.href) ? 'page' : undefined}
						><Icon name={item.icon} class="h-[18px] w-[18px]" /><span>{item.label}</span
						>{#if item.href === '/authentication'}<Icon
								name="chevronRight"
								class="ml-auto h-3 w-3"
							/>{/if}</a
					>{#if item.href === '/authentication' && active(item.href)}<div class="nested-navigation">
							{#each authNavigation as child}<a
									href={child.href}
									class:active={page.url.pathname === child.href}
									aria-current={page.url.pathname === child.href ? 'page' : undefined}
									>{child.label}</a
								>{/each}
						</div>{/if}{/each}
			</nav>
			<section class="collections-navigation" aria-label="Collections">
				<div class="nav-section-heading">
					<span>Collections</span><button
						class="small-action"
						title="New collection"
						aria-label="New collection"
						onclick={() => (showNewCollection = true)}
						><Icon name="plus" class="h-3.5 w-3.5" /></button
					>
				</div>
				<div class="sidebar-search">
					<Icon name="search" class="h-3.5 w-3.5" /><input
						aria-label="Find a collection"
						bind:value={search}
						placeholder="Find a collection"
					/>
				</div>
				<nav aria-label="Collection navigation" class="collection-list">
					{#each filtered as table}<a
							href={`/collections/${encodeURIComponent(table)}`}
							class:active={page.params.name === table}
							aria-current={page.params.name === table ? 'page' : undefined}
							><Icon name="database" class="h-4 w-4" /><span>{table}</span></a
						>{:else}<p>
							{search ? 'No collections found' : 'Your collections appear here.'}
						</p>{/each}
				</nav>
				<button class="new-collection" onclick={() => (showNewCollection = true)}
					><Icon name="plus" class="h-3.5 w-3.5" />New Collection</button
				>
			</section>
			<div class="sidebar-bottom">
				<nav aria-label="System navigation">
					{#each systemNavigation as item}<a
							href={item.href}
							class:active={active(item.href)}
							aria-current={active(item.href) ? 'page' : undefined}
							><Icon name={item.icon} class="h-[18px] w-[18px]" />{item.label}</a
						>{/each}
				</nav>
				<div class="account">
					<span class="account-avatar">{auth.admin.email.slice(0, 1).toUpperCase()}</span>
					<div class="account-copy">
						<strong>Administrator</strong><span>{auth.admin.email}</span>
					</div>
					<button class="small-action" onclick={logout} title="Sign out" aria-label="Sign out"
						><Icon name="logout" class="h-4 w-4" /></button
					>
				</div>
			</div>
		</aside>
		<div class="workspace-main" inert={compact && mobileOpen}>
			<header class="workspace-toolbar">
				<div class="toolbar-location">
					<button
						class="icon-button mobile-menu"
						aria-label="Open navigation"
						aria-expanded={mobileOpen}
						onclick={() => (mobileOpen = !mobileOpen)}
						><Icon name="sidebar" class="h-5 w-5" /></button
					><span class="toolbar-project">{projectName}</span><span class="toolbar-divider">/</span
					><span>{section}</span>
				</div>
				<div class="toolbar-controls"><HealthIndicator /><ThemeToggle /></div>
			</header>
			<main id="main-content" class="app-content" tabindex="-1">{@render children()}</main>
			<footer class="workspace-footer">
				<span>Cyan Backend</span><span>Your infrastructure. Your control.</span>
			</footer>
		</div>
	</div>
	{#if showNewCollection}<NewCollectionModal
			onclose={() => (showNewCollection = false)}
			oncreated={(name) => {
				showNewCollection = false;
				goto(`/collections/${encodeURIComponent(name)}`);
			}}
		/>{/if}
{:else}<div class="session-loading">
		<span class="brand-mark">C</span>
		<p>Opening your workspace…</p>
	</div>{/if}

<style>
	.toolbar-controls {
		display: flex;
		align-items: center;
		gap: 16px;
	}
	.workspace {
		display: flex;
		min-height: 100dvh;
	}
	.workspace-sidebar {
		overflow-y: auto;
		position: fixed;
		inset: 0 auto 0 0;
		width: 256px;
		display: flex;
		flex-direction: column;
		background: var(--sidebar);
		border-right: 1px solid var(--separator);
		padding: 24px 16px 16px;
		z-index: var(--z-modal);
	}
	.brand {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 0 10px 24px;
	}
	.brand-mark {
		display: grid;
		place-items: center;
		background: transparent;
		color: var(--color-fg);
		width: 36px;
		height: 36px;
		border-radius: var(--radius-lg);
		flex-shrink: 0;
	}
	.brand-mark :global(svg) {
		width: 25px;
		height: 25px;
	}
	.brand strong {
		font-size: 1.375rem;
		letter-spacing: -0.06em;
		font-weight: 650;
	}
	.brand-caption {
		font-size: var(--text-xs);
		color: var(--secondary);
		margin-left: 7px;
		font-weight: 450;
	}
	.project-switcher {
		display: flex;
		align-items: center;
		gap: 12px;
		background: var(--surface);
		border: 1px solid var(--separator);
		border-radius: var(--radius-lg);
		padding: 11px;
		margin-bottom: 24px;
	}
	.project-avatar,
	.account-avatar {
		display: grid;
		place-items: center;
		width: 29px;
		height: 29px;
		border-radius: var(--radius-md);
		background: var(--surface-secondary);
		font-size: var(--text-xs);
		font-weight: 600;
		flex-shrink: 0;
	}
	.project-copy,
	.account-copy {
		min-width: 0;
		flex: 1;
	}
	.project-copy strong,
	.account-copy strong {
		display: block;
		font-size: var(--text-xs);
		font-weight: 600;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.project-copy span,
	.account-copy span {
		display: block;
		font-size: var(--text-xs);
		color: var(--secondary);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	nav a {
		display: flex;
		align-items: center;
		gap: 12px;
		min-height: 38px;
		padding: 8px 12px;
		border-radius: var(--radius-md);
		font-size: var(--text-sm);
		color: var(--secondary);
		transition:
			background 0.15s,
			color 0.15s;
	}
	nav a:hover {
		background: color-mix(in srgb, var(--label) 5%, transparent);
		color: var(--label);
	}
	nav a.active {
		background: var(--color-subtle);
		color: var(--color-fg);
		font-weight: 550;
	}
	.nested-navigation {
		margin: 4px 0 10px 20px;
		padding-left: 12px;
		border-left: 1px solid var(--separator);
	}
	.nested-navigation a {
		font-size: var(--text-xs);
		min-height: 33px;
		padding: 6px 10px;
	}
	.collections-navigation {
		margin-top: 32px;
		flex: 1;
		display: flex;
		flex-direction: column;
		min-height: 80px;
	}
	.nav-section-heading {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding: 0 10px 10px;
		color: var(--secondary);
		font-size: var(--text-xs);
		font-weight: 600;
	}
	.small-action {
		display: grid;
		place-items: center;
		width: 28px;
		min-height: 28px;
		border-radius: 6px;
		color: var(--secondary);
	}
	.small-action:hover {
		background: var(--surface-secondary);
		color: var(--label);
	}
	.sidebar-search {
		position: relative;
		display: flex;
		align-items: center;
		gap: 8px;
		margin: 0 4px 10px;
		color: var(--secondary);
	}
	.sidebar-search input {
		padding: 5px 8px 5px 28px;
		background: transparent;
		border-color: transparent;
		width: 100%;
		min-height: 30px;
		font-size: var(--text-xs);
	}
	.sidebar-search :global(svg) {
		position: absolute;
		left: 8px;
		pointer-events: none;
	}
	.sidebar-search input:focus {
		background: var(--surface);
	}
	.collection-list {
		overflow-y: auto;
		max-height: 35vh;
	}
	.collection-list a span {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.collection-list p {
		padding: 10px 12px;
		font-size: var(--text-xs);
		color: var(--secondary);
	}
	.new-collection {
		display: flex;
		align-items: center;
		gap: 8px;
		padding: 8px 12px;
		margin-top: 7px;
		min-height: 34px;
		font-size: var(--text-xs);
		color: var(--secondary);
		border-radius: var(--radius-md);
	}
	.new-collection:hover {
		background: var(--surface-secondary);
		color: var(--accent);
	}
	.sidebar-bottom {
		padding-top: 16px;
	}
	.account {
		display: flex;
		gap: 8px;
		align-items: center;
		border-top: 1px solid var(--separator);
		padding: 18px 2px 0;
		margin-top: 18px;
	}
	.account-avatar {
		border-radius: 50%;
		background: var(--surface);
	}
	.account-copy strong {
		font-weight: 500;
	}
	.workspace-main {
		margin-left: 256px;
		width: calc(100% - 256px);
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	.workspace-toolbar {
		min-height: 65px;
		position: sticky;
		top: 0;
		z-index: var(--z-sticky);
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding: 0 36px;
		background: var(--toolbar);
		border-bottom: 1px solid var(--separator);
	}
	.toolbar-location {
		display: flex;
		align-items: center;
		gap: 16px;
		font-size: var(--text-xs);
		color: var(--secondary);
	}
	.toolbar-project {
		font-weight: 500;
		color: var(--label);
	}
	.toolbar-divider {
		opacity: 0.55;
	}
	.app-content {
		flex: 1;
		min-width: 0;
		outline: none;
	}
	.workspace-footer {
		display: flex;
		justify-content: space-between;
		padding: 18px 40px;
		border-top: 1px solid var(--separator);
		font-size: var(--text-xs);
		color: var(--secondary);
	}
	.mobile-menu,
	.mobile-close,
	.sidebar-scrim {
		display: none;
	}
	.session-loading {
		min-height: 100vh;
		display: grid;
		place-content: center;
		justify-items: center;
		gap: 20px;
		color: var(--secondary);
		font-size: var(--text-sm);
	}
	@media (max-width: 980px) {
		.workspace-sidebar {
			width: 224px;
			padding: 24px 12px 12px;
		}
		.workspace-main {
			margin-left: 224px;
			width: calc(100% - 224px);
		}
		.workspace-toolbar {
			padding: 0 24px;
		}
	}
	@media (max-width: 760px) {
		.workspace-sidebar {
			transform: translateX(-100%);
			transition: transform 0.22s;
			width: 272px;
			padding-top: 24px;
		}
		.workspace-sidebar.open {
			transform: translateX(0);
		}
		.workspace-main {
			margin: 0;
			width: 100%;
		}
		.workspace-toolbar {
			padding: 8px 16px;
			min-height: 62px;
		}
		.mobile-menu {
			display: inline-flex;
		}
		.mobile-close {
			display: inline-flex;
			position: absolute;
			top: 21px;
			right: 12px;
		}
		.toolbar-location {
			gap: 8px;
		}
		.toolbar-project {
			max-width: 130px;
			overflow: hidden;
			text-overflow: ellipsis;
			white-space: nowrap;
		}
		.sidebar-scrim {
			display: block;
			position: fixed;
			inset: 0;
			background: var(--color-overlay);
			z-index: calc(var(--z-modal) - 1);
		}
		.workspace-footer {
			padding: 18px 20px;
		}
		.workspace-footer span:last-child {
			display: none;
		}
		nav a {
			min-height: 44px;
		}
		.collection-list {
			max-height: 32vh;
		}
		.small-action {
			width: 44px;
			min-height: 44px;
		}
		.sidebar-search input {
			min-height: 40px;
		}
		.new-collection {
			min-height: 44px;
		}
	}
	@media (prefers-reduced-transparency: reduce) {
		.workspace-toolbar {
			background: var(--surface);
			backdrop-filter: none;
		}
		.sidebar-scrim {
			backdrop-filter: none;
		}
	}
</style>
