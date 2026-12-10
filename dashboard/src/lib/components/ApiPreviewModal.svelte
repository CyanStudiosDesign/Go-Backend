<script lang="ts">
	import Modal from './Modal.svelte';

	let { collection, onclose }: { collection: string; onclose: () => void } = $props();

	const base =
		import.meta.env.VITE_API_BASE ??
		(typeof window === 'undefined' ? 'http://127.0.0.1:8080' : window.location.origin);

	const snippets = [
		// svelte-ignore state_referenced_locally
		{
			label: 'List records (paginated)',
			code: `curl -b cookies.txt "${base}/api/${collection}?envelope=true&page=1&perPage=20&sort=-id"`
		},
		// svelte-ignore state_referenced_locally
		{
			label: 'Application-user request',
			code: `curl "${base}/api/${collection}" -H "Authorization: Bearer $ACCESS_TOKEN"`
		},
		// svelte-ignore state_referenced_locally
		{ label: 'Get one record', code: `curl -b cookies.txt ${base}/api/${collection}/1` },
		{
			label: 'Create a record',
			// svelte-ignore state_referenced_locally
			code: `curl -b cookies.txt -X POST ${base}/api/${collection} \\\n  -H "Content-Type: application/json" \\\n  -d '{"...": "..."}'`
		},
		{
			label: 'Update a record',
			// svelte-ignore state_referenced_locally
			code: `curl -b cookies.txt -X PATCH ${base}/api/${collection}/1 \\\n  -H "Content-Type: application/json" \\\n  -d '{"...": "..."}'`
		},
		// svelte-ignore state_referenced_locally
		{ label: 'Delete a record', code: `curl -b cookies.txt -X DELETE ${base}/api/${collection}/1` }
	];
</script>

<Modal title="API Preview" {onclose} width="max-w-lg">
	<div class="space-y-4">
		{#each snippets as snippet (snippet.label)}
			<div>
				<p class="mb-1 text-xs font-medium text-gray-500">{snippet.label}</p>
				<pre class="overflow-x-auto rounded-lg bg-gray-900 p-3 text-xs text-gray-100"><code
						>{snippet.code}</code
					></pre>
			</div>
		{/each}
		<p class="text-xs text-gray-400">
			Admin examples use a session cookie from /auth/login. Application users use bearer tokens from
			/api/auth/login and follow collection permissions. Lists default to 50 records, with a maximum
			page size of 200.
		</p>
	</div>
</Modal>
