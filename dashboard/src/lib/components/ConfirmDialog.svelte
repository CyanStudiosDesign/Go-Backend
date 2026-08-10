<script lang="ts">
	import Modal from './Modal.svelte';

	let {
		title,
		message,
		confirmLabel = 'Delete',
		onconfirm,
		oncancel
	}: {
		title: string;
		message: string;
		confirmLabel?: string;
		onconfirm: () => void;
		oncancel: () => void;
	} = $props();

	let busy = $state(false);

	async function confirm() {
		busy = true;
		try {
			await onconfirm();
		} finally {
			busy = false;
		}
	}
</script>

<Modal {title} onclose={oncancel} width="max-w-sm">
	<p class="text-sm text-gray-600">{message}</p>
	<div class="mt-5 flex justify-end gap-2">
		<button
			onclick={oncancel}
			class="rounded-lg border border-gray-300 px-3 py-1.5 text-sm font-medium text-gray-700 hover:bg-gray-50"
		>
			Cancel
		</button>
		<button
			onclick={confirm}
			disabled={busy}
			class="rounded-lg bg-red-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-red-700 disabled:opacity-50"
		>
			{busy ? 'Working...' : confirmLabel}
		</button>
	</div>
</Modal>
