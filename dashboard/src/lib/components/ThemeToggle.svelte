<script lang="ts">
	import { appearance } from '$lib/theme.svelte';
</script>

<button
	class="theme-toggle focus-ring-visible"
	type="button"
	onclick={() => appearance.toggle()}
	aria-label={`Switch to ${appearance.current === 'dark' ? 'light' : 'dark'} mode`}
	title={`Switch to ${appearance.current === 'dark' ? 'light' : 'dark'} mode`}
>
	{#if appearance.current === 'dark'}<svg
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="1.6"
			aria-hidden="true"
			><circle cx="12" cy="12" r="4" /><path
				d="M12 2v2m0 16v2M2 12h2m16 0h2M4.9 4.9l1.4 1.4m11.4 11.4 1.4 1.4M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"
			/></svg
		>{:else}<svg
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="1.6"
			aria-hidden="true"><path d="M20.5 14A9 9 0 0 1 10 3.5 9 9 0 1 0 20.5 14Z" /></svg
		>{/if}</button
>

<style>
	.theme-toggle {
		display: inline-grid;
		place-items: center;
		width: 40px;
		min-width: 40px;
		height: 40px;
		min-height: 40px;
		border: 1px solid var(--color-border);
		border-radius: var(--radius-lg);
		color: var(--color-fg-muted);
		background: var(--color-surface);
	}
	.theme-toggle:hover {
		background: var(--color-subtle);
		color: var(--color-fg);
	}
	.theme-toggle svg {
		width: 20px;
		height: 20px;
	}
	@media (max-width: 760px) {
		.theme-toggle {
			min-width: 44px;
			width: 44px;
			height: 44px;
		}
	}
</style>
