<script lang="ts">
	import { untrack } from 'svelte';
	import { errorMessage } from '../lib/errors';
	import { appendTags, tagsEqual } from '../lib/tags';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';
	import TagInput from './TagInput.svelte';

	/**
	 * Edits one set of tags, a model's or a preset's: the caller says what they
	 * belong to and how to save them.
	 */
	interface Props {
		open: boolean;
		title: string;
		subtitle?: string;
		subtitleMono?: string;
		label: string;
		help: string;
		/** The tags as they are; the user edits a copy. */
		tags: readonly string[];
		/** Tags shown but not removable, such as a read-only library's own. */
		lockedTags?: readonly string[];
		onSave: (tags: string[]) => Promise<void>;
		onClose: () => void;
	}

	let { open, title, subtitle, subtitleMono, label, help, tags, lockedTags = [], onSave, onClose }: Props = $props();

	const formId = $props.id();

	let draftTags = $state<string[]>([]);
	let tagDraft = $state('');
	let saving = $state(false);
	let formError = $state('');

	const effectiveTags = $derived(appendTags(draftTags, tagDraft, lockedTags));
	const isDirty = $derived(!tagsEqual(effectiveTags, tags));

	let wasOpen = false;
	$effect(() => {
		if (open && !wasOpen) {
			wasOpen = true;
			untrack(() => {
				draftTags = [...tags];
				tagDraft = '';
				formError = '';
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
		if (!isDirty) {
			onClose();
			return;
		}
		saving = true;
		formError = '';
		try {
			await onSave(effectiveTags);
			onClose();
		} catch (err) {
			formError = errorMessage(err);
		} finally {
			saving = false;
		}
	}
</script>

<DialogShell {open} {title} {subtitle} {subtitleMono} busy={saving} width="w-[30rem]" draggable onclose={closeModal}>
	<form id={formId} class="space-y-3" onsubmit={handleSubmit}>
		<FormField {label} for="{formId}-tags" {help}>
			<TagInput
				id="{formId}-tags"
				bind:tags={draftTags}
				bind:draft={tagDraft}
				{lockedTags}
				disabled={saving}
				autofocus
			/>
		</FormField>

		{#if formError}
			<Alert variant="error" compact>{formError}</Alert>
		{/if}
	</form>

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
