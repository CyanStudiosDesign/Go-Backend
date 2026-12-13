<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import Modal from '$lib/components/Modal.svelte';
	import type { StorageBucket, BucketObject } from '$lib/types';
	let buckets = $state<StorageBucket[]>([]),
		objects = $state<BucketObject[]>([]),
		selected = $state(''),
		page = $state(1),
		busy = $state(false),
		error = $state(''),
		message = $state(''),
		creating = $state(false),
		file = $state<File | null>(null);
	let draft = $state<StorageBucket>({
		id: '',
		public: false,
		provider: 'local',
		max_bytes: 5242880,
		mime_types: ['image/png', 'image/jpeg', 'application/pdf', 'text/plain']
	});
	let mimes = $state('image/png\nimage/jpeg\napplication/pdf\ntext/plain');
	async function load() {
		try {
			buckets = await api.buckets();
			if (selected) objects = await api.bucketObjects(selected, page);
		} catch (e) {
			error = e instanceof Error ? e.message : 'Storage failed';
		}
	}
	onMount(load);
	async function action(fn: () => Promise<unknown>) {
		busy = true;
		error = '';
		try {
			await fn();
			await load();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Storage action failed';
		} finally {
			busy = false;
		}
	}
	async function create(e: SubmitEvent) {
		e.preventDefault();
		await action(async () => {
			await api.createBucket({
				...draft,
				mime_types: mimes
					.split('\n')
					.map((s) => s.trim())
					.filter(Boolean)
			});
			selected = draft.id;
			creating = false;
		});
	}
	async function signed(id: string) {
		await action(async () => {
			const value = await api.signBucketObject(id);
			await navigator.clipboard.writeText(new URL(value.path, location.origin).href);
			message = 'Signed link copied. It expires in 60 seconds.';
		});
	}
</script>

<svelte:head><title>Storage Buckets · Cyan</title></svelte:head>
<div class="page-container editor-stack">
	<header class="page-header">
		<div>
			<p class="eyebrow">Independent storage</p>
			<h1 class="page-title mt-2">Storage Buckets</h1>
			<p class="page-description">
				Store independent objects locally or in S3. Private objects require their owner, an
				administrator, or a signed link.
			</p>
		</div>
		<button class="btn primary" onclick={() => (creating = true)}>Create bucket</button>
	</header>
	{#if error}<p class="notice" role="alert">{error}</p>{/if}{#if message}<p role="status">
			{message}
		</p>{/if}
	<section class="panel editor-stack p-6">
		<label class="editor-label"
			>Bucket<select
				bind:value={selected}
				onchange={() => {
					page = 1;
					load();
				}}
				><option value="">Choose bucket</option>{#each buckets as b}<option value={b.id}
						>{b.id} · {b.provider} · {b.public ? 'Public' : 'Private'}</option
					>{/each}</select
			></label
		>{#if selected}{@const bucket = buckets.find((b) => b.id === selected)}<label
				class="editor-checks"
				><input
					type="checkbox"
					role="switch"
					class="switch"
					checked={bucket?.public}
					onchange={(e) => action(() => api.setBucketPublic(selected, e.currentTarget.checked))}
				/>Public downloads</label
			>
			<div class="editor-grid">
				<label class="editor-label"
					>Upload object<input
						type="file"
						onchange={(e) => (file = e.currentTarget.files?.[0] ?? null)}
					/></label
				><button
					class="btn"
					disabled={busy || !file}
					onclick={() =>
						action(async () => {
							await api.uploadBucket(selected, file!);
							file = null;
						})}>Upload</button
				>
			</div>
			<p class="field-help">
				S3 uses server environment settings. Upload MIME and size limits are enforced by this
				bucket.
			</p>{/if}
	</section>
	{#if selected}<section class="panel overflow-x-auto">
			<table class="data-grid">
				<thead><tr><th>File</th><th>Size</th><th>Object ID</th><th>Actions</th></tr></thead><tbody
					>{#each objects as o}<tr
							><td
								>{o.filename}
								<p class="field-help">{o.mime_type}</p></td
							><td>{o.size_bytes} bytes</td><td><code class="text-xs select-all">{o.id}</code></td
							><td
								><div class="flex gap-3">
									<a class="text-link" href={api.bucketDownload(o.id)} download>Download</a><button
										disabled={busy}
										onclick={() => signed(o.id)}>Signed link</button
									><button
										class="text-red-600"
										disabled={busy}
										onclick={() => {
											if (confirm('Delete this object?'))
												action(() => api.deleteBucketObject(o.id));
										}}>Delete</button
									>
								</div></td
							></tr
						>{/each}</tbody
				>
			</table>
			{#if !objects.length}<p class="field-help p-6">No objects on this page.</p>{/if}
			<div class="editor-actions p-4">
				<button
					class="btn"
					disabled={page === 1 || busy}
					onclick={() => {
						page--;
						load();
					}}>Previous</button
				><span>Page {page}</span><button
					class="btn"
					disabled={objects.length < 50 || busy}
					onclick={() => {
						page++;
						load();
					}}>Next</button
				>
			</div>
		</section>{/if}
</div>
{#if creating}<Modal
		title="Create storage bucket"
		onclose={() => (creating = false)}
		width="max-w-xl"
		><form class="editor-stack" onsubmit={create}>
			<label class="editor-label"
				>Bucket identifier<input
					bind:value={draft.id}
					pattern={'[a-z0-9][a-z0-9_-]{0,62}'}
					required
				/></label
			><label class="editor-label"
				>Provider<select bind:value={draft.provider}
					><option value="local">Local disk</option><option value="s3">S3-compatible</option
					></select
				></label
			><label class="editor-label"
				>Maximum file bytes<input
					type="number"
					min="1"
					max="52428800"
					bind:value={draft.max_bytes}
				/></label
			><label class="editor-label"
				>Allowed MIME types<textarea rows="5" bind:value={mimes}></textarea></label
			><label class="editor-checks"
				><input type="checkbox" bind:checked={draft.public} />Public downloads</label
			>
			<p class="field-help">
				Configure GB_S3_BUCKET, GB_S3_REGION and credentials before choosing S3. Existing
				record-associated FILE fields continue using their original storage.
			</p>
			{#if error}<p class="notice" role="alert">{error}</p>{/if}<button
				class="btn primary"
				disabled={busy}>Create bucket</button
			>
		</form></Modal
	>{/if}
