<script lang="ts">
	import { errorMessage } from '../lib/errors';
	import { onOpen } from '../lib/onOpen.svelte';
	import { pathBasename } from '../lib/paths';
	import { pythonStem, pythonStemError } from '../lib/pythonFileName';
	import { RefactorDraft } from '../lib/refactorDraft.svelte';
	import { studio } from '../lib/studioState.svelte';
	import type { ModelInfo } from '../lib/types';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';
	import PathInput from './PathInput.svelte';
	import RefactorPreviewSummary from './RefactorPreviewSummary.svelte';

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
	let savingName = $state(false);
	let formError = $state('');

	let initialStem = $derived(pythonStem(pathBasename(model?.rel_path ?? '')));

	let cleanName = $derived(modelName.trim());
	let cleanStem = $derived(pythonStem(fileStem));

	let nameChanged = $derived(Boolean(model && cleanName !== model.name));
	let stemChanged = $derived(Boolean(model && cleanStem !== initialStem));

	let stemError = $derived(pythonStemError(cleanStem));

	const draft = new RefactorDraft(
		() =>
			open && model && cleanName && stemChanged && !stemError
				? {
						libraryId: model.library_id,
						change: {
							kind: 'model',
							model_id: model.id,
							...(nameChanged ? { name: cleanName } : {}),
							new_name: cleanStem,
						},
					}
				: null,
		200,
	);

	let saving = $derived(savingName || draft.applying);
	let canSubmit = $derived(
		stemChanged ? draft.canApply : Boolean(model && !saving && cleanName && !stemError && nameChanged),
	);

	function initializeForm() {
		modelName = model?.name ?? '';
		fileStem = initialStem;
		formError = '';
	}

	onOpen(
		() => open,
		() => {
			initializeForm();
			queueMicrotask(() => {
				nameInputEl?.focus();
				nameInputEl?.select();
			});
		},
	);

	function closeModal() {
		if (saving) return;
		onClose();
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!model || !canSubmit) return;

		if (stemChanged) {
			if (await draft.apply()) onClose();
			return;
		}
		savingName = true;
		formError = '';
		try {
			await studio.renameModel(model.id, cleanName);
			onClose();
		} catch (err) {
			formError = errorMessage(err);
		} finally {
			savingName = false;
		}
	}
</script>

<DialogShell {open} title="Rename Model" busy={saving} width="w-[32rem]" draggable onclose={closeModal}>
	<form id={formId} class="space-y-4" onsubmit={handleSubmit}>
		<FormField label="Model Name" for="rename-model-display-name">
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
			<span class="hint mt-1">
				Stored as <code>MODEL_NAME</code> in the source script.
			</span>
		</FormField>

		<FormField label="File Name" for="rename-model-file-stem">
			<PathInput
				bind:value={fileStem}
				id="rename-model-file-stem"
				placeholder="e.g. rc_battery_caddy"
				disabled={saving}
				suffix=".py"
			/>
			{#if stemError}
				<span class="hint hint--error mt-1">{stemError}</span>
			{:else if model && !stemChanged}
				<span class="hint mt-1">
					Path: <code class="font-mono break-all">{model.rel_path}</code>
				</span>
			{/if}
		</FormField>

		{#if model}
			<RefactorPreviewSummary {draft} libraryId={model.library_id} />
		{/if}

		{#if formError}
			<Alert variant="error">{formError}</Alert>
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={saving} onclick={closeModal}> Cancel </button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={!canSubmit}>
				{saving ? 'Renaming…' : draft.updatesImports ? 'Rename & Update Imports' : 'Rename'}
			</button>
		</div>
	{/snippet}
</DialogShell>
