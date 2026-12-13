<script lang="ts">
	import Modal from './Modal.svelte';
	let {
		collection,
		columns = [],
		onclose
	}: {
		collection: string;
		columns?: import('$lib/types').Column[];
		onclose: () => void;
	} = $props();
	let endpoints = $derived([
		{ method: 'GET', label: 'List records', path: `/api/${collection}` },
		{ method: 'POST', label: 'Create record', path: `/api/${collection}` },
		{ method: 'GET', label: 'Get record', path: `/api/${collection}/{id}` },
		{ method: 'PATCH', label: 'Update record', path: `/api/${collection}/{id}` },
		{ method: 'DELETE', label: 'Delete record', path: `/api/${collection}/{id}` },
		{ method: 'POST', label: 'Bulk CRUD', path: `/api/${collection}/bulk` },
		{
			method: 'POST',
			label: 'Read, update or delete by primary key',
			path: `/api/${collection}/by-key`
		},
		{ method: 'POST', label: 'Upsert record', path: `/api/${collection}/upsert` },
		{ method: 'GET', label: 'Realtime event stream', path: `/api/${collection}/realtime` },
		...columns
			.filter((c) => c.type === 'FILE')
			.flatMap((c) =>
				['GET', 'POST', 'DELETE'].map((method) => ({
					method,
					label: `${c.name} file`,
					path: `/api/${collection}/{id}/files/${c.name}`
				}))
			)
	]);
</script>

<Modal title="API Preview" {onclose} width="max-w-lg">
	<div class="space-y-3">
		{#each endpoints as endpoint (endpoint.method + endpoint.path)}
			<div class="rounded-lg border border-gray-200 p-3">
				<div class="mb-1 flex gap-2 text-xs">
					<strong>{endpoint.method}</strong><span class="text-gray-500">{endpoint.label}</span>
				</div>
				<code class="text-sm break-all">{endpoint.path}</code><a
					class="mt-2 block text-sm text-link"
					href={`/api-explorer?method=${endpoint.method}&path=${encodeURIComponent(endpoint.path)}`}
					>Try request →</a
				>
			</div>
		{/each}
	</div>
</Modal>
