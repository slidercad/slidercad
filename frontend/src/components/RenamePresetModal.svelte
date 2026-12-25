<script lang="ts">
	import { untrack } from 'svelte';
	import { errorMessage } from '../lib/errors';
	import { BASE_DEFAULT_LABEL, BASE_PRESET_KEY, isCustomBaseLabel } from '../lib/presetSelection';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';

	/** Renames one preset and edits its description, from the Explorer's preset menu. */
	const formId = $props.id();

	let nameInputEl: HTMLInputElement | undefined = $state();
	let label = $state('');
	let description = $state('');
	let saving = $state(false);
	let formError = $state('');

	let preset = $derived(studio.presetForAction('rename'));
	let open = $derived(preset !== null);
	// The base preset may go unnamed, which shows it under its default name.
	let isBase = $derived(preset?.key === BASE_PRESET_KEY);
	let initialLabel = $derived(preset ? (isBase && !isCustomBaseLabel(preset.label) ? '' : preset.label) : '');
	let cleanLabel = $derived(label.replace(/\s+/g, ' ').trim());
	let isDirty = $derived(
		Boolean(preset && (cleanLabel !== initialLabel || description.trim() !== preset.description)),
	);
	let canSubmit = $derived(!saving && isDirty && (isBase || cleanLabel.length > 0));

	let wasOpen = false;
	$effect(() => {
		if (open && !wasOpen) {
			wasOpen = true;
			untrack(() => {
				label = initialLabel;
				description = preset?.description ?? '';
				formError = '';
			});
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
		studio.presetActionTarget = null;
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!preset || !canSubmit) return;
		saving = true;
		formError = '';
		try {
			await studio.renamePreset(preset.key, preset.source, cleanLabel, description.trim());
			studio.presetActionTarget = null;
		} catch (err) {
			formError = errorMessage(err);
		} finally {
			saving = false;
		}
	}
</script>

<DialogShell
	{open}
	title="Rename Preset"
	subtitle={studio.activeModel?.name ?? ''}
	busy={saving}
	width="w-[28rem]"
	draggable
	onclose={closeModal}
>
	<form id={formId} class="space-y-4" onsubmit={handleSubmit}>
		<FormField
			label="Preset Name"
			for="rename-preset-name"
			help={isBase ? `Leave empty to call it "${BASE_DEFAULT_LABEL}".` : undefined}
		>
			<input
				id="rename-preset-name"
				bind:this={nameInputEl}
				type="text"
				bind:value={label}
				disabled={saving}
				maxlength="120"
				class="input-bordered input w-full text-xs input-sm"
				placeholder={isBase ? BASE_DEFAULT_LABEL : 'Preset name'}
			/>
		</FormField>

		<FormField label="Description" for="rename-preset-description" help="Shown when you hover over the preset.">
			<textarea
				id="rename-preset-description"
				bind:value={description}
				disabled={saving}
				rows="2"
				class="textarea-bordered textarea w-full resize-none text-xs leading-snug"></textarea>
		</FormField>

		{#if formError}
			<Alert variant="error">{formError}</Alert>
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={saving} onclick={closeModal}>Cancel</button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={!canSubmit}>
				{saving ? 'Saving…' : 'Save'}
			</button>
		</div>
	{/snippet}
</DialogShell>
