<script lang="ts">
	const paths: Record<string, string> = {
		search: 'M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16Zm10 2-5.6-5.6',
		plus: 'M12 5v14M5 12h14',
		gear: 'M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6Zm8.4-3a7.5 7.5 0 0 0-.14-1.44l1.86-1.45-2-3.46-2.2.88a7.6 7.6 0 0 0-1.25-.73L16.3 3.6h-4l-.37 2.2a7.6 7.6 0 0 0-1.25.73l-2.2-.88-2 3.46 1.86 1.45A7.5 7.5 0 0 0 8.2 12c0 .49.05.97.14 1.44l-1.86 1.45 2 3.46 2.2-.88c.39.29.81.53 1.25.73l.37 2.2h4l.37-2.2c.44-.2.86-.44 1.25-.73l2.2.88 2-3.46-1.86-1.45c.09-.47.14-.95.14-1.44Z',
		refresh: 'M4 4v5h5M20 20v-5h-5M4.5 9a8 8 0 0 1 14.3-3.5M19.5 15a8 8 0 0 1-14.3 3.5',
		arrowRight: 'M5 12h14M13 6l6 6-6 6',
		trash: 'M4 7h16M9 7V4h6v3m-8 0 1 13h8l1-13',
		lock: 'M6 11V7a6 6 0 0 1 12 0v4M5 11h14v10H5V11Z',
		shield: 'M12 3 4.5 6v5.5c0 4.7 3.2 8 7.5 9.5 4.3-1.5 7.5-4.8 7.5-9.5V6L12 3Z',
		users:
			'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8Zm8-1a4 4 0 0 1 0 7.75M22 21v-2a4 4 0 0 0-3-3.87',
		activity: 'M3 12h4l3-8 4 16 3-8h4',
		key: 'M21 2l-2 2m-3 3 2-2m-4.4 4.4A5 5 0 1 1 6.5 16.5a5 5 0 0 1 7.1-7.1ZM10 14l-7 7',
		close: 'M6 6l12 12M18 6 6 18',
		check: 'M5 13l4 4L19 7',
		code: 'm9 8-4 4 4 4m6-8 4 4-4 4',
		logout: 'M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9'
	};

	let { name, class: className = 'h-4 w-4' }: { name: keyof typeof paths; class?: string } =
		$props();
</script>

<svg
	viewBox="0 0 24 24"
	fill="none"
	stroke="currentColor"
	stroke-width="2"
	stroke-linecap="round"
	stroke-linejoin="round"
	class={className}
>
	<path d={paths[name]} />
</svg>
