<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import Modal from '$lib/components/Modal.svelte';
	import { collections } from '$lib/collections.svelte';
	import type { Integration } from '$lib/types';
	let handlers = $state<string[]>([]);
	onMount(async () => {
		try {
			handlers = await api.jobHandlers();
		} catch {}
	});
	let items = $state<Integration[]>([]),
		jobs = $state<Record<string, unknown>[]>([]),
		editing = $state<Integration | null>(null),
		error = $state(''),
		busy = $state(false),
		runAt = $state('');
	const blank = (): Integration => ({
		name: '',
		enabled: false,
		collection: '',
		events: ['create'],
		kind: 'webhook',
		config: {},
		interval_seconds: 0,
		cron_expression: '',
		timezone: 'UTC',
		next_run: null
	});
	async function load() {
		try {
			[items, jobs] = await Promise.all([api.integrations(), api.jobs()]);
		} catch (e) {
			error = e instanceof Error ? e.message : 'Load failed';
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
			error = e instanceof Error ? e.message : 'Operation failed';
		} finally {
			busy = false;
		}
	}
	function edit(item: Integration) {
		error = '';
		editing = structuredClone($state.snapshot(item));
		runAt = item.next_run ? new Date(item.next_run).toISOString().slice(0, 16) : '';
	}
	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!editing) return;
		await action(async () => {
			await api.saveIntegration({
				...editing!,
				next_run: runAt ? new Date(runAt + 'Z').toISOString() : null
			});
			editing = null;
		});
	}
</script>

<svelte:head><title>Automations · Cyan</title></svelte:head>
<div class="page-container editor-stack">
	<header class="page-header">
		<div>
			<p class="eyebrow">Background work</p>
			<h1 class="page-title mt-2">Automations</h1>
			<p class="page-description">
				React to record changes, schedule reminders and connect services.
			</p>
		</div>
		<button class="btn primary" onclick={() => edit(blank())}>New automation</button>
	</header>
	{#if error}<p class="notice" role="alert">{error}</p>{/if}
	<section class="panel overflow-x-auto">
		<table class="data-grid">
			<thead
				><tr><th>Name</th><th>Trigger</th><th>Delivery</th><th>Status</th><th>Actions</th></tr
				></thead
			><tbody
				>{#each items as item}<tr
						><td
							><strong>{item.name}</strong><span class="ml-2 text-xs text-gray-500">#{item.id}</span
							></td
						><td
							>{item.collection
								? `${item.collection} · ${item.events.join(', ')}`
								: 'Manual / schedule'}{#if item.cron_expression}<p class="field-help">
									{item.cron_expression} · {item.timezone ?? 'UTC'}
								</p>{/if}{#if item.interval_seconds}<p class="field-help">
									Every {item.interval_seconds}s
								</p>{/if}</td
						><td>{item.kind}</td><td>{item.enabled ? 'Enabled' : 'Disabled'}</td><td
							><div class="flex gap-3">
								<button onclick={() => edit(item)}>Edit</button><button
									disabled={busy || !item.enabled}
									onclick={() => action(() => api.runIntegration(item.id!))}>Run now</button
								><button
									class="text-red-600"
									onclick={() => {
										if (confirm('Delete automation and its jobs?'))
											action(() => api.deleteIntegration(item.id!));
									}}>Delete</button
								>
							</div></td
						></tr
					>{/each}</tbody
			>
		</table>
		{#if !items.length}<p class="p-8 text-sm text-gray-500">
				Create an automation to send a webhook, deliver email, or run a registered Go task.
			</p>{/if}
	</section>
	<section class="editor-section">
		<div class="flex items-center justify-between">
			<h3>Recent jobs</h3>
			<button class="btn" onclick={load}>Refresh</button>
		</div>
		<div class="overflow-x-auto">
			<table class="data-grid">
				<thead
					><tr><th>Job</th><th>Automation</th><th>Status</th><th>Attempts</th><th>Result</th></tr
					></thead
				><tbody
					>{#each jobs as job}<tr
							><td>#{job.id}</td><td>{job.name}</td><td>{job.status}</td><td>{job.attempts}</td><td
								>{job.last_error}{#if job.status === 'failed'}<button
										class="ml-3"
										disabled={busy}
										onclick={() => action(() => api.retryJob(Number(job.id)))}>Retry</button
									>{/if}</td
							></tr
						>{/each}</tbody
				>
			</table>
		</div>
		<p class="field-help">
			Delivery is at least once. Jobs retry up to five attempts. Use the X-Cyan-Delivery header to
			deduplicate webhook requests.
		</p>
	</section>
</div>
{#if editing}<Modal
		title={editing.id ? 'Edit automation' : 'New automation'}
		onclose={() => (editing = null)}
		width="max-w-2xl"
		><form class="editor-stack" onsubmit={save}>
			{#if error}<p class="notice" role="alert">{error}</p>{/if}
			<div class="editor-grid">
				<label class="editor-label">Name<input bind:value={editing.name} required /></label><label
					class="editor-label"
					>Action<select bind:value={editing.kind} onchange={() => (editing!.config = {})}
						><option value="webhook">Send webhook</option><option value="email">Send email</option
						><option value="task">Run registered Go task</option></select
					></label
				>
			</div>
			<label class="editor-checks"
				><input class="switch" type="checkbox" role="switch" bind:checked={editing.enabled} /> Enable
				automation</label
			>
			<section class="editor-section">
				<h3>When to run</h3>
				<div class="editor-grid">
					<label class="editor-label"
						>Cron expression<input
							bind:value={editing.cron_expression}
							oninput={(e) => {
								if (e.currentTarget.value.trim()) {
									editing!.interval_seconds = 0;
									runAt = '';
								}
							}}
							placeholder="0 9 * * 1-5"
						/><span class="field-help"
							>Five fields: minute hour day month weekday. Set interval to 0 when using cron.</span
						></label
					><label class="editor-label"
						>Time zone<input bind:value={editing.timezone} placeholder="UTC" /><span
							class="field-help">IANA name, e.g. Asia/Kolkata.</span
						></label
					>
				</div>
				<label class="editor-label"
					>Collection changes<select bind:value={editing.collection}
						><option value="">No record trigger</option>{#each collections.tables as t}<option
								>{t}</option
							>{/each}</select
					></label
				>{#if editing.collection}<div class="editor-checks">
						{#each ['create', 'update', 'delete'] as event}<label
								><input
									type="checkbox"
									checked={editing.events.includes(event)}
									onchange={(e) => {
										editing!.events = e.currentTarget.checked
											? [...editing!.events, event]
											: editing!.events.filter((v) => v !== event);
									}}
								/>{event}</label
							>{/each}
					</div>{/if}
				<div class="editor-grid">
					<label class="editor-label"
						>Repeat every (seconds)<input
							type="number"
							min="0"
							bind:value={editing.interval_seconds}
							disabled={!!editing.cron_expression}
						/><span class="field-help">0 disables repetition; minimum interval is 10 seconds.</span
						></label
					><label class="editor-label"
						>Next run (UTC)<input
							type="datetime-local"
							bind:value={runAt}
							disabled={!!editing.cron_expression}
						/><span class="field-help"
							>Leave blank for interval scheduling or manual/event-only execution.</span
						></label
					>
				</div>
			</section>
			{#if editing.kind === 'webhook'}<label class="editor-label"
					>Destination URL<input
						type="url"
						bind:value={editing.config.url}
						required
						placeholder="https://example.com/webhooks/cyan"
					/></label
				><label class="editor-label"
					>Signing-secret environment variable<input
						bind:value={editing.config.secret_env}
						placeholder="MY_WEBHOOK_SECRET"
					/><span class="field-help"
						>Use an environment variable name, not the secret itself. Private network destinations
						are blocked unless explicitly enabled on the server.</span
					></label
				>
			{:else if editing.kind === 'email'}<label class="editor-label"
					>Recipient<input
						bind:value={editing.config.to}
						required
						placeholder={'{{after.email}}'}
					/></label
				><label class="editor-label"
					>Subject<input bind:value={editing.config.subject} required /></label
				><label class="editor-label"
					>Message<textarea bind:value={editing.config.body} rows="4"></textarea></label
				>
				<p class="field-help">
					Use placeholders such as {'{{after.name}}'}, {'{{before.name}}'} and {'{{collection}}'}.
					SMTP must be configured.
				</p>
			{:else}<label class="editor-label"
					>Registered task name<input
						bind:value={editing.config.task}
						required
						list="registered-tasks"
					/><datalist id="registered-tasks"
						>{#each handlers as name}<option value={name}></option>{/each}</datalist
					></label
				>
				<p class="field-help">Tasks are registered in a custom Go server through pkg/jobs.</p>{/if}
			<div class="editor-actions">
				<button type="button" class="btn" onclick={() => (editing = null)}>Cancel</button><button
					type="submit"
					class="btn primary"
					disabled={busy}>{busy ? 'Saving…' : 'Save automation'}</button
				>
			</div>
		</form></Modal
	>{/if}
