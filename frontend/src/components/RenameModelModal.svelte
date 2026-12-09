<script lang="ts">
	import { untrack } from 'svelte';
	import { pathBasename } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import type { ModelInfo } from '../lib/types';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';

	interface Props {
		open: boolean;
		model: ModelInfo | null;
		onClose: () => void;
	}

	let { open, model, onClose }: Props = $props();

	const formId = $props.id();

	let nameInputEl: HTMLInputElement | undefined = $state();

	let modelName = $state('');
	let fileStem = $state('');
	let saving = $state(false);
	let formError = $state('');

	const VALID_STEM_RE = /^[a-zA-Z_][a-zA-Z0-9_]*$/;

	let initialStem = $derived.by(() => {
		if (!model) return '';
		const base = pathBasename(model.rel_path || model.path);
		return base.toLowerCase().endsWith('.py') ? base.slice(0, -3) : base;
	});

	let cleanName = $derived(modelName.trim());
	let cleanStem = $derived.by(() => {
		const trimmed = fileStem.trim();
		return trimmed.toLowerCase().endsWith('.py') ? trimmed.slice(0, -3).trim() : trimmed;
	});

	let nameChanged = $derived(Boolean(model && cleanName !== model.name));
	let stemChanged = $derived(Boolean(model && cleanStem !== initialStem));

	let stemError = $derived.by(() => {
		if (!cleanStem) return 'File name is required.';
		if (!VALID_STEM_RE.test(cleanStem) || cleanStem === '__init__' || cleanStem === 'params') {
			return 'Use letters, digits, and underscores (cannot start with a digit).';
		}
		return '';
	});

	let previewRelPath = $derived.by(() => {
		if (!model) return '';
		const rel = model.rel_path || '';
		const stem = cleanStem || initialStem || '<name>';
		const parts = rel.split('/').filter(Boolean);
		if (parts.length >= 2 && parts[parts.length - 2] === initialStem) {
			// Canonical <name>/<name>.py folder layout
			parts[parts.length - 2] = stem;
			parts[parts.length - 1] = `${stem}.py`;
			return parts.join('/');
		}
		if (parts.length >= 1) {
			parts[parts.length - 1] = `${stem}.py`;
			return parts.join('/');
		}
		return `${stem}.py`;
	});

	let canSubmit = $derived(
		Boolean(model && !saving && cleanName.length > 0 && !stemError && (nameChanged || stemChanged)),
	);

	function initializeForm() {
		modelName = model?.name ?? '';
		fileStem = initialStem;
		formError = '';
	}

	let wasOpen = false;
	$effect(() => {
		if (open && !wasOpen) {
			wasOpen = true;
			untrack(() => initializeForm());
			queueMicrotask(() => {
				nameInputEl?.focus();
				nameInputEl?.select();
			});
		} else if (!open && wasOpen) {
			wasOpen = false;
		}
	});

	function closeModal() {
		if (saving) return;
		onClose();
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!model || !canSubmit) return;

		saving = true;
		formError = '';
		try {
			await studio.renameModel(model.id, {
				...(nameChanged ? { name: cleanName } : {}),
				...(stemChanged ? { file_stem: cleanStem } : {}),
			});
			onClose();
		} catch (err) {
			formError = err instanceof Error ? err.message : String(err);
		} finally {
			saving = false;
		}
	}
</script>

<DialogShell {open} title="Rename Model" busy={saving} width="w-[28rem]" draggable onclose={closeModal}>
	<form id={formId} class="space-y-4" onsubmit={handleSubmit}>
		<div class="form-control">
			<label class="label py-1" for="rename-model-display-name">
				<span class="label-text text-xs font-semibold">Model Name</span>
			</label>
			<input
				id="rename-model-display-name"
				bind:this={nameInputEl}
				type="text"
				bind:value={modelName}
				disabled={saving}
				maxlength="120"
				class="input-bordered input w-full text-xs input-sm"
				placeholder="e.g. RC Battery Caddy"
			/>
			<span class="mt-1 text-[11px] opacity-60">
				Stored as <code>MODEL_NAME</code> in the source script.
			</span>
		</div>

		<div class="form-control">
			<label class="label py-1" for="rename-model-file-stem">
				<span class="label-text text-xs font-semibold">File Name</span>
			</label>
			<div class="join w-full">
				<input
					id="rename-model-file-stem"
					type="text"
					bind:value={fileStem}
					disabled={saving}
					class="input-bordered input join-item w-full font-mono text-xs input-sm"
					placeholder="e.g. rc_battery_caddy"
				/>
				<span
					class="btn pointer-events-none join-item border border-base-300 btn-ghost font-mono text-xs opacity-70 btn-sm"
				>
					.py
				</span>
			</div>
			{#if stemError}
				<span class="mt-1 text-[11px] text-error">{stemError}</span>
			{:else if previewRelPath}
				<span class="mt-1 text-[11px] opacity-60">
					Path: <code class="font-mono break-all">{previewRelPath}</code>
				</span>
			{/if}
		</div>

		{#if formError}
			<Alert variant="error">{formError}</Alert>
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={saving} onclick={closeModal}> Cancel </button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={!canSubmit}>
				{saving ? 'Renaming…' : 'Rename'}
			</button>
		</div>
	{/snippet}
</DialogShell>
