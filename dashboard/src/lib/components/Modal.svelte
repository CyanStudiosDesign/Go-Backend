<script lang="ts">
	import type { Snippet } from 'svelte';
	import Icon from './Icon.svelte';

	let {
		title,
		onclose,
		children,
		width = 'max-w-md'
	}: { title: string; onclose: () => void; children: Snippet; width?: string } = $props();

	function handleKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') onclose();
	}
</script>

<svelte:window onkeydown={handleKeydown} />

<!-- svelte-ignore a11y_click_events_have_key_events -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
	class="fixed inset-0 z-50 flex items-center justify-center bg-black/30 p-4"
	onclick={onclose}
	role="presentation"
>
	<div
		class={`w-full ${width} rounded-xl bg-white shadow-xl`}
		onclick={(event) => event.stopPropagation()}
		role="dialog"
		aria-modal="true"
	>
		<div class="flex items-center justify-between border-b border-gray-200 px-5 py-4">
			<h2 class="text-base font-semibold text-gray-900">{title}</h2>
			<button
				onclick={onclose}
				class="rounded p-1 text-gray-400 hover:bg-gray-100 hover:text-gray-700"
			>
				<Icon name="close" />
			</button>
		</div>
		<div class="max-h-[70vh] overflow-y-auto p-5">
			{@render children()}
		</div>
	</div>
</div>
