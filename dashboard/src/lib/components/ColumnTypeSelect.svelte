<script lang="ts">
	import { FIXED_COLUMN_TYPES, SIZED_COLUMN_TYPES } from '$lib/types';

	let { value = $bindable('TEXT'), disabled = false }: { value: string; disabled?: boolean } = $props();

	function parseKind(v: string): string {
		const paren = v.indexOf('(');
		return paren === -1 ? v : v.slice(0, paren);
	}
	function parseArgs(v: string): string {
		const match = v.match(/\(([^)]*)\)/);
		return match ? match[1] : '';
	}

	let kind = $state(parseKind(value));
	let args = $state(parseArgs(value));

	$effect(() => {
		value = args ? `${kind}(${args})` : kind;
	});
</script>

<div class="flex gap-2">
	<select
		bind:value={kind}
		disabled={disabled}
		class="rounded-lg border border-gray-300 px-2 py-1.5 text-sm focus:border-gray-900 focus:outline-none"
	>
		{#each FIXED_COLUMN_TYPES as type (type)}
			<option value={type}>{type}</option>
		{/each}
		{#each SIZED_COLUMN_TYPES as type (type)}
			<option value={type}>{type}</option>
		{/each}
	</select>

	{#if kind === 'VARCHAR'}
		<input
			type="text"
			bind:value={args}
			disabled={disabled}
			placeholder="255"
			class="w-20 rounded-lg border border-gray-300 px-2 py-1.5 text-sm focus:border-gray-900 focus:outline-none"
		/>
	{:else if kind === 'NUMERIC'}
		<input
			type="text"
			bind:value={args}
			disabled={disabled}
			placeholder="10,2"
			class="w-20 rounded-lg border border-gray-300 px-2 py-1.5 text-sm focus:border-gray-900 focus:outline-none"
		/>
	{/if}
</div>
