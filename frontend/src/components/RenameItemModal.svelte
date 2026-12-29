<script lang="ts">
	import { refactorSubject, type MovableItem } from '../lib/explorerDrag';
	import { onOpen } from '../lib/onOpen.svelte';
	import { pathBasename } from '../lib/paths';
	import { pythonStem, pythonStemError } from '../lib/pythonFileName';
	import { RefactorDraft } from '../lib/refactorDraft.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';
	import PathInput from './PathInput.svelte';
	import RefactorPreviewSummary from './RefactorPreviewSummary.svelte';

	/** Renames a folder, or a helper's file. */
	interface Props {
		/** Open while given. */
		target: MovableItem | null;
		onClose: () => void;
	}

	let { target, onClose }: Props = $props();

	const formId = $props.id();
	const inputId = `${formId}-name`;

	let name = $state('');

	let isHelper = $derived(target?.kind === 'helper');
	let fileName = $derived(pathBasename(target?.relPath ?? ''));
	let currentName = $derived(isHelper ? pythonStem(fileName) : fileName);
	let newName = $derived(isHelper ? pythonStem(name) : name.trim());
	let nameError = $derived(isHelper ? pythonStemError(newName) : newName ? '' : 'Name is required.');

	const draft = new RefactorDraft(
		() =>
			target && !nameError && newName !== currentName
				? { libraryId: target.libraryId, change: { ...refactorSubject(target), new_name: newName } }
				: null,
		200,
	);

	onOpen(
		() => target !== null,
		() => {
			name = currentName;
			queueMicrotask(() => document.querySelector<HTMLInputElement>(`#${CSS.escape(inputId)}`)?.select());
		},
	);

	function closeModal() {
		if (!draft.applying) onClose();
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (await draft.apply()) onClose();
	}
</script>

<DialogShell
	open={target !== null}
	title={isHelper ? 'Rename Helper' : 'Rename Folder'}
	busy={draft.applying}
	width="w-[32rem]"
	draggable
	onclose={closeModal}
>
	<form id={formId} class="space-y-4" onsubmit={handleSubmit}>
		<FormField label={isHelper ? 'File Name' : 'Name'} for={inputId}>
			<PathInput bind:value={name} id={inputId} disabled={draft.applying} suffix={isHelper ? '.py' : undefined} />
			{#if nameError}
				<span class="hint hint--error mt-1">{nameError}</span>
			{/if}
		</FormField>

		{#if target}
			<RefactorPreviewSummary {draft} libraryId={target.libraryId} />
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={draft.applying} onclick={closeModal}>
				Cancel
			</button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={!draft.canApply}>
				{draft.applying ? 'Renaming…' : draft.updatesImports ? 'Rename & Update Imports' : 'Rename'}
			</button>
		</div>
	{/snippet}
</DialogShell>
