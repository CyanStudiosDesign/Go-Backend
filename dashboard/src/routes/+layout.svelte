<script lang="ts">
	import './layout.css';
	import { onMount } from 'svelte';
	import { appearance } from '$lib/theme.svelte';
	onMount(() => appearance.init());
	import favicon from '$lib/assets/favicon.svg';

	let { children } = $props();
</script>

<svelte:head><link rel="icon" href={favicon} /></svelte:head>
{@render children()}
