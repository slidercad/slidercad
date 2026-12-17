<script lang="ts">
	import { untrack } from 'svelte';
	import { BASE_PRESET_KEY, isCustomBaseLabel } from '../lib/presetSelection';
	import { studio } from '../lib/studioState.svelte';
	import { appendTags, normalizeTags, tagsEqual } from '../lib/tags';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';
	import TagInput from './TagInput.svelte';

	/** Edits one preset's tags, from the Explorer's preset menu. */
	const formId = $props.id();

	let tags = $state<string[]>([]);
	let tagDraft = $state('');
	let saving = $state(false);
	let formError = $state('');

	let preset = $derived(studio.presetForAction('tags'));
	let open = $derived(preset !== null);
	let initialTags = $derived(normalizeTags(preset?.tags));
	let effectiveTags = $derived(appendTags(tags, tagDraft));
	let isDirty = $derived(Boolean(preset && !tagsEqual(effectiveTags, initialTags)));

	let wasOpen = false;
	$effect(() => {
		if (open && !wasOpen) {
			wasOpen = true;
			untrack(() => {
				tags = [...initialTags];
				tagDraft = '';
				formError = '';
			});
		} else if (!open && wasOpen) {
			wasOpen = false;
		}
	});

	function closeModal() {
		if (saving) return;
		studio.presetActionTarget = null;
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!preset) return;
		if (!isDirty) {
			closeModal();
			return;
		}
		saving = true;
		formError = '';
		try {
			// Tags are saved with the name and description; an unnamed base preset stays unnamed.
			const label = preset.key === BASE_PRESET_KEY && !isCustomBaseLabel(preset.label) ? '' : preset.label;
			await studio.renamePreset(preset.key, preset.source, label, preset.description, effectiveTags);
			studio.presetActionTarget = null;
		} catch (err) {
			formError = err instanceof Error ? err.message : String(err);
		} finally {
			saving = false;
		}
	}
</script>

<DialogShell
	{open}
	title="Edit Preset Tags"
	subtitle={preset?.label ?? ''}
	busy={saving}
	width="w-[30rem]"
	draggable
	onclose={closeModal}
>
	{#if preset}
		<form id={formId} class="space-y-3" onsubmit={handleSubmit}>
			<FormField
				label="Preset Tags"
				for="edit-preset-tags-input"
				help="Added to the model's own tags when you search or filter."
			>
				<TagInput id="edit-preset-tags-input" bind:tags bind:draft={tagDraft} disabled={saving} autofocus />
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
