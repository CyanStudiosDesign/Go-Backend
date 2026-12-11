<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	let label = $state('Checking database');
	let healthy = $state(false);
	async function check() {
		try {
			const health = await api.projectHealth();
			healthy = health.database === 'connected';
			label = healthy ? 'Database connected' : 'Database disconnected';
		} catch {
			healthy = false;
			label = 'Backend or database unavailable';
		}
	}
	onMount(() => {
		check();
		const interval = setInterval(check, 30000);
		return () => clearInterval(interval);
	});
</script>

<a href="/settings" title={label} aria-label={label} class="grid h-9 w-9 place-items-center"
	><span class={`h-3 w-3 rounded-full ${healthy ? 'bg-green-500' : 'bg-red-500'}`}></span></a
>
