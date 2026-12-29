<script module lang="ts">
	import type { ExplorerItem } from '../lib/explorerDrag';

	export type CopyableItem = Extract<ExplorerItem, { kind: 'model' | 'helper' }>;
</script>

<script lang="ts">
	import { errorMessage } from '../lib/errors';
	import { onOpen } from '../lib/onOpen.svelte';
	import { pathBasename } from '../lib/paths';
	import { pythonStem, pythonStemError, snakeCaseStem } from '../lib/pythonFileName';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';
	import PathInput from './PathInput.svelte';

	interface Props {
		target: CopyableItem | null;
		onClose: () => void;
	}

	let { target, onClose }: Props = $props();

	const formId = $props.id();
	const displayNameId = `${formId}-display-name`;
	const fileStemId = `${formId}-file-stem`;

	let nameInputEl: HTMLInputElement | undefined = $state();

	let modelName = $state('');
	let fileStem = $state('');
	let fileStemEdited = $state(false);
	let copying = $state(false);
	let formError = $state('');

	let isModel = $derived(target?.kind === 'model');
	let sourceRelPath = $derived(
		target ? (target.kind === 'model' ? target.model.rel_path : target.helper.rel_path) : '',
	);
	let oldStem = $derived(pythonStem(pathBasename(sourceRelPath)));

	let cleanName = $derived(modelName.trim());
	let cleanStem = $derived(pythonStem(fileStem));

	let nameError = $derived(isModel && !cleanName ? 'Model name is required.' : '');
	let stemError = $derived.by(() => {
		const err = pythonStemError(cleanStem);
		if (err) return err;
		if (cleanStem === oldStem) return 'Choose a different file name.';
		return '';
	});

	let targetPathPreview = $derived.by(() => {
		if (!target || !cleanStem || stemError) return '';
		const segments = sourceRelPath.split('/').filter(Boolean);
		const isCanonicalFolder =
			target.kind === 'model' && segments.length >= 2 && segments[segments.length - 2] === oldStem;
		const parentDirs = isCanonicalFolder ? segments.slice(0, -2) : segments.slice(0, -1);
		return isCanonicalFolder
			? [...parentDirs, cleanStem, `${cleanStem}.py`].join('/')
			: [...parentDirs, `${cleanStem}.py`].join('/');
	});

	let canSubmit = $derived(Boolean(target && !copying && !nameError && !stemError));

	onOpen(
		() => target !== null,
		() => {
			formError = '';
			fileStemEdited = false;
			if (!target) return;
			if (target.kind === 'model') {
				const initialName = `${target.model.name} Copy`;
				modelName = initialName;
				fileStem = snakeCaseStem(initialName) || `${oldStem}_copy`;
				queueMicrotask(() => {
					nameInputEl?.focus();
					nameInputEl?.select();
				});
			} else {
				modelName = '';
				fileStem = `${oldStem}_copy`;
				queueMicrotask(() => document.querySelector<HTMLInputElement>(`#${CSS.escape(fileStemId)}`)?.select());
			}
		},
	);

	function handleModelNameInput() {
		if (formError) formError = '';
		if (!fileStemEdited) {
			fileStem = snakeCaseStem(modelName);
		}
	}

	function handleFileStemInput() {
		fileStemEdited = true;
		if (formError) formError = '';
	}

	function closeModal() {
		if (!copying) onClose();
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!target || !canSubmit) return;

		copying = true;
		formError = '';
		try {
			if (target.kind === 'model') {
				await studio.copyItem(target.model.library_id, {
					kind: 'model',
					target: target.model.id,
					new_name: cleanStem,
					name: cleanName,
				});
			} else {
				await studio.copyItem(target.helper.library_id, {
					kind: 'helper',
					target: target.helper.rel_path,
					new_name: cleanStem,
				});
			}
			onClose();
		} catch (err) {
			formError = errorMessage(err);
		} finally {
			copying = false;
		}
	}
</script>

<DialogShell
	open={target !== null}
	title={isModel ? 'Copy Model' : 'Copy Helper'}
	busy={copying}
	width="w-[32rem]"
	draggable
	onclose={closeModal}
>
	<form id={formId} class="space-y-4" onsubmit={handleSubmit}>
		{#if isModel}
			<FormField label="Model Name" for={displayNameId}>
				<input
					id={displayNameId}
					bind:this={nameInputEl}
					type="text"
					bind:value={modelName}
					oninput={handleModelNameInput}
					disabled={copying}
					maxlength="120"
					class="input-bordered input w-full text-xs input-sm"
					placeholder="e.g. RC Battery Caddy Copy"
				/>
				{#if nameError}
					<span class="hint hint--error mt-1">{nameError}</span>
				{:else}
					<span class="hint mt-1">
						Stored as <code>MODEL_NAME</code> in the copied script.
					</span>
				{/if}
			</FormField>
		{/if}

		<FormField label="File Name" for={fileStemId}>
			<PathInput
				bind:value={fileStem}
				id={fileStemId}
				placeholder="e.g. rc_battery_caddy_copy"
				disabled={copying}
				suffix=".py"
				oninput={handleFileStemInput}
			/>
			{#if stemError}
				<span class="hint hint--error mt-1">{stemError}</span>
			{:else if targetPathPreview}
				<span class="hint mt-1">
					Creates <code class="font-mono break-all">{targetPathPreview}</code>
				</span>
			{/if}
		</FormField>

		{#if formError}
			<Alert variant="error">{formError}</Alert>
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={copying} onclick={closeModal}> Cancel </button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={!canSubmit}>
				{copying ? 'Copying…' : 'Copy'}
			</button>
		</div>
	{/snippet}
</DialogShell>
