<script lang="ts">
	import type { Snippet } from 'svelte';
	import { onMount } from 'svelte';
	import Icon from './Icon.svelte';
	let {
		title,
		onclose,
		children,
		width = 'max-w-md'
	}: { title: string; onclose: () => void; children: Snippet; width?: string } = $props();
	let dialog: HTMLDialogElement;
	onMount(() => {
		const before = document.activeElement as HTMLElement | null;
		dialog.showModal();
		dialog.querySelector<HTMLInputElement>('input:not([type=hidden]),textarea')?.focus();
		const oldOverflow = document.body.style.overflow;
		document.body.style.overflow = 'hidden';
		return () => {
			document.body.style.overflow = oldOverflow;
			before?.focus();
		};
	});
</script>

<dialog
	bind:this={dialog!}
	class={`cyan-dialog ${width}`}
	aria-label={title}
	oncancel={(event) => {
		event.preventDefault();
		onclose();
	}}
	onclick={(event) => {
		if (event.target === dialog) {
			const r = dialog.getBoundingClientRect();
			if (
				event.clientX < r.left ||
				event.clientX > r.right ||
				event.clientY < r.top ||
				event.clientY > r.bottom
			)
				onclose();
		}
	}}
	{onclose}
>
	<div class="dialog-header">
		<h2>{title}</h2>
		<button class="icon-button" onclick={onclose} aria-label="Close dialog"
			><Icon name="close" class="h-4 w-4" /></button
		>
	</div>
	<div class="dialog-body">{@render children()}</div>
</dialog>

<style>
	.cyan-dialog {
		padding: 0;
		border: 1px solid var(--separator);
		border-radius: var(--radius-lg);
		width: calc(100% - 40px);
		max-height: 85dvh;
		background: var(--surface);
		color: var(--label);
		margin: auto;
		box-shadow: var(--shadow-lg);
		overflow: hidden;
	}
	.cyan-dialog::backdrop {
		background: var(--color-overlay);
	}
	.dialog-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding: 18px 24px;
		border-bottom: 1px solid var(--separator);
	}
	.dialog-header h2 {
		font-size: 1rem;
		font-weight: 600;
	}
	.dialog-body {
		padding: 24px;
		overflow: auto;
		max-height: calc(85dvh - 78px);
	}
	@media (max-width: 760px) {
		.cyan-dialog {
			border-radius: var(--radius-lg);
			width: calc(100% - 24px);
			max-height: 90dvh;
		}
		.dialog-body {
			padding: 20px;
			max-height: calc(90dvh - 82px);
		}
		.dialog-header {
			padding: 14px 20px;
		}
	}
	@media (prefers-reduced-transparency: reduce) {
		.cyan-dialog::backdrop {
			background: var(--color-overlay);
			backdrop-filter: none;
		}
	}
</style>
