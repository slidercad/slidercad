<script lang="ts">
	import { untrack } from 'svelte';
	import { studio } from '../lib/studioState.svelte';
	import { appendTags, normalizeTags, tagsEqual } from '../lib/tags';
	import type { ModelInfo } from '../lib/types';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';
	import TagInput from './TagInput.svelte';

	interface Props {
		open: boolean;
		model: ModelInfo | null;
		onClose: () => void;
	}

	let { open, model, onClose }: Props = $props();

	const formId = $props.id();

	let tags = $state<string[]>([]);
	let tagDraft = $state('');
	let saving = $state(false);
	let formError = $state('');

	const isReadOnlyLibrary = $derived(Boolean(model && studio.readOnlyLibraryIds.has(model.library_id)));
	const projectTags = $derived(model?.project_tags ?? []);
	const userTags = $derived(model?.user_tags ?? []);
	const lockedTags = $derived(isReadOnlyLibrary ? projectTags : []);
	const initialTags = $derived(normalizeTags(isReadOnlyLibrary ? userTags : [...projectTags, ...userTags]));
	const effectiveTags = $derived(appendTags(tags, tagDraft, lockedTags));
	const isDirty = $derived(Boolean(model && !tagsEqual(effectiveTags, initialTags)));
	const modelPath = $derived(
		model?.rel_path ? (model.library_name ? `${model.library_name}/${model.rel_path}` : model.rel_path) : '',
	);

	function initializeForm() {
		tags = [...initialTags];
		tagDraft = '';
		formError = '';
	}

	let wasOpen = false;
	$effect(() => {
		if (open && !wasOpen) {
			wasOpen = true;
			untrack(() => initializeForm());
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
		if (!model) return;
		if (!isDirty) {
			onClose();
			return;
		}

		saving = true;
		formError = '';
		try {
			const scope = isReadOnlyLibrary ? 'user' : 'project';
			await studio.setModelTags(model.id, effectiveTags, scope);
			if (scope === 'project' && userTags.length > 0) {
				await studio.setModelTags(model.id, [], 'user');
			}
			onClose();
		} catch (err) {
			formError = err instanceof Error ? err.message : String(err);
		} finally {
			saving = false;
		}
	}
</script>

<DialogShell
	{open}
	title="Edit Model Tags"
	subtitle={model?.name ?? ''}
	subtitleMono={modelPath}
	busy={saving}
	width="w-[30rem]"
	draggable
	onclose={closeModal}
>
	{#if model}
		<form id={formId} class="space-y-3" onsubmit={handleSubmit}>
			<FormField
				label={isReadOnlyLibrary ? 'Tags' : 'Model Tags'}
				for="edit-model-tags-input"
				help={isReadOnlyLibrary
					? 'Library tags are read-only; tags you add are saved locally on this device.'
					: 'Inherited by all presets for this model.'}
			>
				<TagInput id="edit-model-tags-input" bind:tags bind:draft={tagDraft} {lockedTags} disabled={saving} />
			</FormField>

			{#if formError}
				<Alert variant="error" compact>{formError}</Alert>
			{/if}
		</form>
	{/if}

	{#snippet footer()}
		<div class="flex items-center justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={saving} onclick={closeModal}>
				{isDirty ? 'Cancel' : 'Close'}
			</button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={saving || !isDirty}>
				{#if saving}
					<span class="loading loading-xs loading-spinner"></span>
				{:else}
					Save
				{/if}
			</button>
		</div>
	{/snippet}
</DialogShell>
