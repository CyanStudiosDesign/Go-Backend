<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	let label = $state('Checking connection'),
		healthy = $state(false);
	async function check() {
		try {
			healthy = (await api.projectHealth()).database === 'connected';
			label = healthy ? 'Database connected' : 'Database disconnected';
		} catch {
			healthy = false;
			label = 'Connection unavailable';
		}
	}
	onMount(() => {
		check();
		const interval = setInterval(check, 30000);
		return () => clearInterval(interval);
	});
</script>

<a href="/settings" class="connection-state" title={label}
	><span class:healthy aria-hidden="true"></span><span>{label}</span></a
>

<style>
	.connection-state {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		font-size: var(--text-xs);
		color: var(--secondary);
		padding: 6px 0;
		white-space: nowrap;
	}
	.connection-state > span:first-child {
		width: 6px;
		height: 6px;
		border-radius: 50%;
		background: var(--danger);
	}
	.connection-state > span.healthy {
		background: var(--success);
	}
	@media (max-width: 500px) {
		.connection-state {
			font-size: var(--text-xs);
		}
		.connection-state > span:last-child {
			max-width: 95px;
			white-space: normal;
			line-height: 1.3;
		}
	}
</style>
