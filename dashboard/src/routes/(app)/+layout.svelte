<script lang="ts">
	import type { Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { auth } from '$lib/auth.svelte';
	import { collections } from '$lib/collections.svelte';
	import Icon from '$lib/components/Icon.svelte';
	import NewCollectionModal from '$lib/components/NewCollectionModal.svelte';

	let { children }: { children: Snippet } = $props();

	let search = $state('');
	let showNewCollection = $state(false);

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
		collections.tables.filter((t) => t.toLowerCase().includes(search.toLowerCase()))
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
		<!-- icon rail -->
		<div class="flex w-16 flex-col items-center gap-3 border-r border-gray-200 bg-white py-4">
			<div
				class="mb-2 grid h-9 w-9 place-items-center rounded-lg bg-gray-900 text-xs font-bold text-white"
			>
				GB
			</div>
			<div
				class="grid h-9 w-9 place-items-center rounded-lg bg-gray-100 text-gray-900"
				title="Collections"
			>
				<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" class="h-5 w-5">
					<path
						stroke-linecap="round"
						stroke-linejoin="round"
						d="M4 7a2 2 0 0 1 2-2h3l2 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7Z"
					/>
				</svg>
			</div>

			<button
				onclick={handleLogout}
				class="mt-auto grid h-9 w-9 place-items-center rounded-lg text-gray-400 hover:bg-gray-100 hover:text-gray-700"
				title={auth.admin.email}
			>
				<Icon name="logout" class="h-5 w-5" />
			</button>
		</div>

		<!-- collections sidebar -->
		<div class="flex w-64 flex-col border-r border-gray-200 bg-white">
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
						class="mb-0.5 flex items-center gap-2 rounded-lg px-3 py-2 text-sm {page.url.pathname ===
						collectionHref(table)
							? 'bg-gray-100 font-medium text-gray-900'
							: 'text-gray-600 hover:bg-gray-50'}"
					>
						<svg
							viewBox="0 0 24 24"
							fill="none"
							stroke="currentColor"
							stroke-width="2"
							class="h-4 w-4 shrink-0"
						>
							<path
								stroke-linecap="round"
								stroke-linejoin="round"
								d="M4 7a2 2 0 0 1 2-2h3l2 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7Z"
							/>
						</svg>
						<span class="truncate">{table}</span>
					</a>
				{:else}
					{#if collections.loaded}
						<p class="px-3 py-2 text-sm text-gray-400">No collections yet</p>
					{/if}
				{/each}
			</div>

			<div class="border-t border-gray-200 p-3">
				<button
					onclick={() => (showNewCollection = true)}
					class="flex w-full items-center justify-center gap-1.5 rounded-lg border border-gray-900 px-3 py-2 text-sm font-medium text-gray-900 hover:bg-gray-50"
				>
					<Icon name="plus" class="h-4 w-4" />
					New collection
				</button>
			</div>
		</div>

		<!-- main content -->
		<div class="flex-1 overflow-auto">
			{@render children()}
		</div>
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
