<script lang="ts">
	import type { Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { auth } from '$lib/auth.svelte';
	import { collections } from '$lib/collections.svelte';
	import HealthIndicator from '$lib/components/HealthIndicator.svelte';
	import Icon from '$lib/components/Icon.svelte';
	import NewCollectionModal from '$lib/components/NewCollectionModal.svelte';

	let { children }: { children: Snippet } = $props();
	let search = $state('');
	let showNewCollection = $state(false);
	let inAuthentication = $derived(page.url.pathname.startsWith('/authentication'));

	const authNavigation = [
		{ href: '/authentication', label: 'Overview', icon: 'activity' },
		{ href: '/authentication/users', label: 'Users', icon: 'users' },
		{ href: '/authentication/sessions', label: 'Sessions', icon: 'key' },
		{ href: '/authentication/settings', label: 'Settings', icon: 'gear' }
	] as const;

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

	let filteredTables = $derived(
		collections.tables.filter((table) => table.toLowerCase().includes(search.toLowerCase()))
	);

	async function handleLogout() {
		await auth.logout();
		await goto('/login');
	}

	function collectionHref(name: string) {
		return `/collections/${encodeURIComponent(name)}`;
	}
</script>

{#if auth.admin}
	<div class="flex h-screen bg-gray-50 text-gray-900">
		<div class="flex w-16 flex-col items-center gap-3 border-r border-gray-200 bg-white py-4">
			<div
				class="mb-2 grid h-9 w-9 place-items-center rounded-lg bg-gray-900 text-xs font-bold text-white"
			>
				GB
			</div>
			<a
				href="/"
				class="grid h-9 w-9 place-items-center rounded-lg {inAuthentication
					? 'text-gray-400 hover:bg-gray-100 hover:text-gray-700'
					: 'bg-gray-100 text-gray-900'}"
				title="Collections"
				aria-label="Collections"
			>
				<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" class="h-5 w-5">
					<path
						stroke-linecap="round"
						stroke-linejoin="round"
						d="M4 7a2 2 0 0 1 2-2h3l2 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7Z"
					/>
				</svg>
			</a>
			<a
				href="/authentication"
				class="grid h-9 w-9 place-items-center rounded-lg {inAuthentication
					? 'bg-gray-100 text-gray-900'
					: 'text-gray-400 hover:bg-gray-100 hover:text-gray-700'}"
				title="Authentication"
				aria-label="Authentication"
			>
				<Icon name="shield" class="h-5 w-5" />
			</a>
			<a
				href="/files"
				title="File manager"
				aria-label="File manager"
				class="grid h-9 w-9 place-items-center rounded-lg text-xs hover:bg-gray-100">Files</a
			>
			<a
				href="/settings"
				title="Project settings"
				aria-label="Project settings"
				class="grid h-9 w-9 place-items-center rounded-lg hover:bg-gray-100"
				><Icon name="gear" class="h-5 w-5" /></a
			>
			<a
				href="/logs"
				title="Error logs"
				aria-label="Error logs"
				class="grid h-9 w-9 place-items-center rounded-lg text-xs hover:bg-gray-100">Logs</a
			>
			<HealthIndicator />
			<button
				onclick={handleLogout}
				class="mt-auto grid h-9 w-9 place-items-center rounded-lg text-gray-400 hover:bg-gray-100 hover:text-gray-700"
				title={`Log out ${auth.admin.email}`}
			>
				<Icon name="logout" class="h-5 w-5" />
			</button>
		</div>

		<div class="flex w-64 flex-col border-r border-gray-200 bg-white">
			{#if inAuthentication}
				<div class="border-b border-gray-100 px-5 py-5">
					<p class="text-xs font-medium tracking-wide text-gray-400 uppercase">Project</p>
					<h2 class="mt-1 text-base font-semibold text-gray-900">Authentication</h2>
				</div>
				<nav class="space-y-1 p-3">
					{#each authNavigation as item (item.href)}
						<a
							href={item.href}
							class="flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm {page.url.pathname ===
							item.href
								? 'bg-gray-100 font-medium text-gray-900'
								: 'text-gray-600 hover:bg-gray-50'}"
						>
							<Icon name={item.icon} class="h-4 w-4" />
							{item.label}
						</a>
					{/each}
				</nav>
			{:else}
				<div class="p-3">
					<div class="relative">
						<Icon
							name="search"
							class="pointer-events-none absolute top-1/2 left-2.5 h-4 w-4 -translate-y-1/2 text-gray-400"
						/>
						<input
							bind:value={search}
							placeholder="Search collections..."
							class="w-full rounded-lg border border-gray-200 bg-gray-50 py-1.5 pr-3 pl-8 text-sm focus:border-gray-900 focus:bg-white focus:outline-none"
						/>
					</div>
				</div>
				<div class="flex-1 overflow-y-auto px-2">
					{#each filteredTables as table (table)}
						<a
							href={collectionHref(table)}
							class="mb-0.5 flex items-center gap-2 rounded-lg px-3 py-2 text-sm {page.url
								.pathname === collectionHref(table)
								? 'bg-gray-100 font-medium text-gray-900'
								: 'text-gray-600 hover:bg-gray-50'}"
						>
							<svg
								viewBox="0 0 24 24"
								fill="none"
								stroke="currentColor"
								stroke-width="2"
								class="h-4 w-4 shrink-0"
								><path
									stroke-linecap="round"
									stroke-linejoin="round"
									d="M4 7a2 2 0 0 1 2-2h3l2 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7Z"
								/></svg
							>
							<span class="truncate">{table}</span>
						</a>
					{:else}
						{#if collections.loaded}<p class="px-3 py-2 text-sm text-gray-400">
								No collections yet
							</p>{/if}
					{/each}
				</div>
				<div class="border-t border-gray-200 p-3">
					<button
						onclick={() => (showNewCollection = true)}
						class="flex w-full items-center justify-center gap-1.5 rounded-lg border border-gray-900 px-3 py-2 text-sm font-medium text-gray-900 hover:bg-gray-50"
					>
						<Icon name="plus" class="h-4 w-4" /> New collection
					</button>
				</div>
			{/if}
		</div>

		<main class="flex-1 overflow-auto">{@render children()}</main>
	</div>

	{#if showNewCollection}
		<NewCollectionModal
			onclose={() => (showNewCollection = false)}
			oncreated={(name) => {
				showNewCollection = false;
				goto(collectionHref(name));
			}}
		/>
	{/if}
{/if}
