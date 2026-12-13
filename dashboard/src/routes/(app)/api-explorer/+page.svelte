<script lang="ts">
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	let method = $state('GET'),
		path = $state('/api/'),
		mode = $state('admin'),
		token = $state(''),
		body = $state('{}'),
		busy = $state(false),
		error = $state(''),
		response = $state(''),
		status = $state('');
	onMount(() => {
		path = page.url.searchParams.get('path') ?? '/api/';
		method = page.url.searchParams.get('method') ?? 'GET';
	});
	async function run() {
		busy = true;
		error = '';
		response = '';
		status = '';
		const controller = new AbortController();
		const timer = setTimeout(() => controller.abort(), 15000);
		try {
			const url = new URL(path, window.location.origin);
			if (
				!path.startsWith('/api/') ||
				url.origin !== window.location.origin ||
				url.hash ||
				url.username ||
				url.password
			)
				throw Error('Use a local /api/ path. Replace {id} before running.');
			if (path.includes('{')) throw Error('Replace path placeholders first.');
			const headers: Record<string, string> = {};
			if (mode === 'user') {
				if (!token.trim()) throw Error('Enter an application-user access token.');
				headers.Authorization = `Bearer ${token.trim()}`;
			}
			let data: string | undefined;
			if (method !== 'GET' && method !== 'HEAD') {
				JSON.parse(body);
				headers['Content-Type'] = 'application/json';
				data = body;
			}
			const start = performance.now();
			const res = await fetch(url, {
				method,
				body: data,
				headers,
				credentials: mode === 'admin' ? 'include' : 'omit',
				redirect: 'error',
				signal: controller.signal
			});
			status = `${res.status} ${res.statusText} · ${Math.round(performance.now() - start)} ms`;
			const reader = res.body?.getReader();
			let text = '',
				length = 0;
			if (reader) {
				const decoder = new TextDecoder();
				while (true) {
					const item = await reader.read();
					if (item.done) break;
					length += item.value.length;
					if (length > 1048576) {
						await reader.cancel();
						text += '\n[Response truncated at 1 MiB]';
						break;
					}
					text += decoder.decode(item.value, { stream: true });
				}
			}
			try {
				response = JSON.stringify(JSON.parse(text), null, 2);
			} catch {
				response = text;
			}
		} catch (e) {
			error = e instanceof Error ? e.message : 'Request failed';
		} finally {
			clearTimeout(timer);
			busy = false;
		}
	}
</script>

<svelte:head><title>API Explorer · Cyan</title></svelte:head>
<div class="page-container editor-stack">
	<header>
		<p class="eyebrow">Developer tools</p>
		<h1 class="page-title mt-2">API Explorer</h1>
		<p class="page-description">
			Test generated and custom APIs with administrator, user, or anonymous access.
		</p>
	</header>
	<form
		class="panel editor-stack p-6"
		onsubmit={(e) => {
			e.preventDefault();
			run();
		}}
	>
		<div class="editor-grid">
			<label class="editor-label"
				>Method<select bind:value={method}
					>{#each ['GET', 'POST', 'PATCH', 'PUT', 'DELETE'] as m}<option>{m}</option>{/each}</select
				></label
			><label class="editor-label"
				>Authentication<select bind:value={mode}
					><option value="admin">Administrator session</option><option value="user"
						>Application user token</option
					><option value="anonymous">Anonymous</option></select
				></label
			>
		</div>
		<label class="editor-label"
			>API path and query<input
				class="font-mono"
				bind:value={path}
				placeholder="/api/products?perPage=20"
			/></label
		>
		{#if mode === 'user'}<label class="editor-label"
				>Access token<input type="password" bind:value={token} autocomplete="off" /><span
					class="field-help">Used for this request only; never saved to browser storage.</span
				></label
			>{/if}
		{#if method !== 'GET'}<label class="editor-label"
				>JSON body<textarea class="font-mono" rows="8" bind:value={body} spellcheck="false"
				></textarea></label
			>{/if}
		<p class="field-help">
			Requests use the live project. Create, update and delete requests change real data.
			Administrator mode bypasses application-user permissions.
		</p>
		<div class="editor-actions">
			<button class="btn primary" disabled={busy}>{busy ? 'Sending…' : 'Run request'}</button>
		</div>
		{#if error}<p class="notice" role="alert">{error}</p>{/if}
	</form>
	{#if status}<section class="panel editor-stack p-6">
			<strong>{status}</strong>
			<pre class="overflow-auto font-mono text-sm break-all whitespace-pre-wrap">{response}</pre>
		</section>{/if}
</div>
