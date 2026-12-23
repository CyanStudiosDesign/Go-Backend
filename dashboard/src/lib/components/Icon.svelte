<script lang="ts">
	const paths: Record<string, string> = {
		document: 'M6 3h8l4 4v14H6V3Zm8 0v5h4M9 12h6M9 16h6',
		download: 'M12 3v12m-5-5 5 5 5-5M4 17v4h16v-4',
		alert:
			'M12 8v5m0 4h.01M10.3 3.8 2.1 18a2 2 0 0 0 1.7 3h16.4a2 2 0 0 0 1.7-3L13.7 3.8a2 2 0 0 0-3.4 0Z',
		filter: 'M4 6h16M7 12h10M10 18h4',
		chevronLeft: 'm15 6-6 6 6 6',
		overview: 'M3 3h7v7H3V3Zm11 0h7v7h-7V3ZM3 14h7v7H3v-7Zm11 0h7v7h-7v-7Z',
		database:
			'M20 6c0 2-3.6 3.5-8 3.5S4 8 4 6s3.6-3.5 8-3.5S20 4 20 6ZM4 6v12c0 2 3.6 3.5 8 3.5s8-1.5 8-3.5V6M4 12c0 2 3.6 3.5 8 3.5s8-1.5 8-3.5',
		folder: 'M3 7a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v10H3V7Z',
		chevronDown: 'm6 9 6 6 6-6',
		chevronRight: 'm9 6 6 6-6 6',
		sidebar: 'M3 4h18v16H3V4Zm6 0v16',
		search: 'M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16Zm10 2-5.6-5.6',
		plus: 'M12 5v14M5 12h14',
		gear: 'M12.00 2.00 L13.95 2.19 L14.91 4.98 L16.22 5.68 L19.07 4.93 L20.31 6.44 L19.02 9.09 L19.45 10.52 L22.00 12.00 L21.81 13.95 L19.02 14.91 L18.32 16.22 L19.07 19.07 L17.56 20.31 L14.91 19.02 L13.48 19.45 L12.00 22.00 L10.05 21.81 L9.09 19.02 L7.78 18.32 L4.93 19.07 L3.69 17.56 L4.98 14.91 L4.55 13.48 L2.00 12.00 L2.19 10.05 L4.98 9.09 L5.68 7.78 L4.93 4.93 L6.44 3.69 L9.09 4.98 L10.52 4.55 Z M15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z',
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
		play: 'm8 5 11 7-11 7V5Z',
		logout: 'M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9'
	};

	let { name, class: className = 'h-4 w-4' }: { name: keyof typeof paths; class?: string } =
		$props();
</script>

<svg
	aria-hidden="true"
	viewBox="0 0 24 24"
	fill="none"
	stroke="currentColor"
	stroke-width="1.65"
	stroke-linecap="round"
	stroke-linejoin="round"
	class={className}
>
	<path d={paths[name]} />
</svg>
