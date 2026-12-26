<script lang="ts">
	import * as api from '../lib/api';
	import { Copier } from '../lib/copier.svelte';
	import { downloadBlob } from '../lib/download';
	import { errorMessage } from '../lib/errors';
	import { onOpen } from '../lib/onOpen.svelte';
	import { RequestSequence } from '../lib/requestSequence';
	import { studio } from '../lib/studioState.svelte';
	import type { DiagnosticsReport } from '../lib/types';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';

	const copier = new Copier();

	let report = $state.raw<DiagnosticsReport | null>(null);
	let loadError = $state('');
	let saveError = $state('');
	let savedTo = $state('');
	let saving = $state(false);
	// A load still under way from an earlier opening is out of date.
	const loads = new RequestSequence();

	async function load(): Promise<void> {
		const ticket = loads.begin();
		report = null;
		loadError = '';
		saveError = '';
		savedTo = '';
		copier.reset();
		try {
			const loaded = await api.getDiagnosticsReport();
			if (loads.isLatest(ticket)) report = loaded;
		} catch (err) {
			if (loads.isLatest(ticket)) loadError = errorMessage(err);
		}
	}

	onOpen(
		() => studio.diagnosticsOpen,
		() => void load(),
	);

	async function save(): Promise<void> {
		if (!report || saving) return;
		saveError = '';
		if (!studio.hasDesktop) {
			downloadBlob(new Blob([report.text], { type: 'text/plain' }), report.filename);
			savedTo = `Downloaded ${report.filename}`;
			return;
		}
		saving = true;
		try {
			const saved = await api.saveDiagnostics(report.id);
			if (!saved.cancelled) savedTo = `Saved to ${saved.path}`;
		} catch (err) {
			saveError = errorMessage(err);
		} finally {
			saving = false;
		}
	}

	function close(): void {
		studio.diagnosticsOpen = false;
	}
</script>

<DialogShell
	bind:open={studio.diagnosticsOpen}
	title="Diagnostics"
	width="w-[48rem]"
	draggable
	resizable
	storageKey="diagnostics"
	onclose={close}
>
	<div class="flex flex-1 flex-col gap-2 text-xs">
		<p class="opacity-75">Your home folder is shown as ~. This stays on your computer until you share it.</p>
		{#if loadError}
			<Alert variant="error">
				{#snippet action()}
					<button type="button" class="btn btn-ghost btn-xs" onclick={() => void load()}>Try Again</button>
				{/snippet}
				{loadError}
			</Alert>
		{:else if report}
			<!-- svelte-ignore a11y_no_noninteractive_tabindex (so that the keyboard can scroll it) -->
			<pre
				class="min-h-[min(24rem,calc(100vh-17rem))] flex-1 basis-0 overflow-auto rounded-box border border-base-300 bg-base-200 p-2.5 font-mono text-2xs break-all whitespace-pre-wrap select-text"
				role="region"
				aria-label="Diagnostics report"
				tabindex="0">{report.text}</pre>
		{:else}
			<p class="flex items-center gap-2" role="status">
				<span class="loading loading-xs loading-spinner"></span>
				Gathering diagnostics…
			</p>
		{/if}
	</div>

	{#snippet footer()}
		{#if saveError}
			<Alert variant="error" compact class="mb-2">{saveError}</Alert>
		{/if}
		<div class="flex items-center justify-end gap-2">
			<span class="hint mr-auto min-w-0 break-all select-text" aria-live="polite">{savedTo}</span>
			<button type="button" class="btn btn-ghost btn-sm" onclick={close}>Close</button>
			<button
				type="button"
				class="btn btn-ghost btn-sm"
				disabled={!report}
				onclick={() => report && void copier.copy(report.text)}
			>
				{copier.copied ? 'Copied' : 'Copy'}
			</button>
			<button
				type="button"
				class="btn btn-primary btn-sm"
				disabled={!report || saving}
				onclick={() => void save()}
			>
				Save…
			</button>
		</div>
	{/snippet}
</DialogShell>
