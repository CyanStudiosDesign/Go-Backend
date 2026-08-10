<script lang="ts">
	import { goto } from '$app/navigation';
	import { collections } from '$lib/collections.svelte';

	$effect(() => {
		if (collections.loaded && collections.tables.length > 0) {
			goto(`/collections/${encodeURIComponent(collections.tables[0])}`, { replaceState: true });
		}
	});
</script>

<svelte:head><title>Collections · Go-Backend Admin</title></svelte:head>

<div class="flex h-full items-center justify-center">
	<p class="text-sm text-gray-400">
		{collections.loaded && collections.tables.length === 0
			? 'No collections yet — create one to get started.'
			: 'Loading...'}
	</p>
</div>
