<script lang="ts">
	import { untrack } from 'svelte';
	import { normalizePresetLabel, slugifyPresetLabel, suggestNewPresetName } from '../lib/presetNaming';
	import { pathBasename } from '../lib/paths';
	import { READ_ONLY_LIBRARY_HINT, studio, type PresetScope } from '../lib/studioState.svelte';
	import { appendTags } from '../lib/tags';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';
	import PresetScopeField from './PresetScopeField.svelte';
	import TagInput from './TagInput.svelte';

	/** Create (Ctrl+Shift+S): saves the current values as a new preset. Updating one is UpdatePresetModal's job. */
	const formId = $props.id();

	let nameInputEl: HTMLInputElement | undefined = $state();

	let label = $state('');
	let description = $state('');
	let tags = $state<string[]>([]);
	let tagDraft = $state('');
	let scope = $state<PresetScope>('user');
	let sparseOnly = $state(true);
	let setAsPreferred = $state(false);
	let advancedOpen = $state(false);

	let saving = $state(false);
	let formError = $state('');

	/** A preset already using this name, or the key it would get, in either scope. */
	const takenBy = $derived.by(() => {
		const trimmed = label.trim();
		if (!trimmed) return null;
		const norm = normalizePresetLabel(trimmed);
		const slug = slugifyPresetLabel(trimmed);
		return studio.presets.find((p) => normalizePresetLabel(p.label) === norm || p.key === slug) ?? null;
	});

	const userScopedComponentWarnings = $derived(scope === 'library' ? studio.userComponentPresetWarnings : []);

	const submitLabel = $derived(scope === 'library' ? 'Create Library Preset' : 'Create User Preset');
	const scriptFile = $derived(pathBasename(studio.activeModel?.rel_path ?? ''));

	function initializeForm() {
		formError = '';
		sparseOnly = true;
		setAsPreferred = false;
		advancedOpen = false;
		label = suggestNewPresetName({
			exportFilename: studio.defaultExportFilename,
			modelName: studio.activeModel?.name,
			modelRelPath: studio.activeModel?.rel_path,
			basePresetLabel: studio.selectedPreset?.label,
			existingPresets: studio.presets,
		});
		description = '';
		tags = [];
		tagDraft = '';
		// A read-only library takes no library presets; the user's own settings always can.
		scope = studio.config.preset_save_scope === 'library' && !studio.activeLibraryReadOnly ? 'library' : 'user';
	}

	let isOpen = $derived(studio.createPresetModalOpen && Boolean(studio.activeModel));

	$effect(() => {
		if (studio.createPresetModalOpen && !studio.activeModel && !saving) {
			studio.createPresetModalOpen = false;
		}
	});

	let wasOpen = false;
	$effect(() => {
		if (isOpen && !wasOpen) {
			wasOpen = true;
			untrack(() => initializeForm());
			queueMicrotask(() => {
				nameInputEl?.focus();
				nameInputEl?.select();
			});
		} else if (!isOpen && wasOpen) {
			wasOpen = false;
		}
	});

	function closeModal() {
		if (saving) return;
		studio.createPresetModalOpen = false;
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		const trimmed = label.trim();
		if (!trimmed || takenBy) {
			formError = trimmed ? '' : 'Preset name is required.';
			nameInputEl?.focus();
			return;
		}
		saving = true;
		formError = '';
		let key = '';
		try {
			key = await studio.createPreset(
				trimmed,
				description.trim(),
				scope,
				!sparseOnly,
				appendTags(tags, tagDraft),
			);
		} catch (err) {
			formError = err instanceof Error ? err.message : String(err);
			return;
		} finally {
			saving = false;
		}
		closeModal();
		if (setAsPreferred && key) {
			try {
				await studio.setPreferredPreset(key);
			} catch (err) {
				const error = err instanceof Error ? err.message : String(err);
				studio.status = { kind: 'error', action: 'Preferred preset failed', error };
			}
		}
	}
</script>

<DialogShell
	open={isOpen}
	title="Create Preset"
	subtitle={studio.activeModel?.name ?? ''}
	busy={saving}
	width="w-[32rem]"
	draggable
	onclose={closeModal}
>
	{#if studio.activeModel}
		<form id={formId} class="space-y-3" aria-label="Create Preset" onsubmit={handleSubmit} novalidate>
			<div class="space-y-2.5">
				<FormField label="Name" for="preset-name-input" inline>
					<!-- svelte-ignore a11y_autofocus -->
					<input
						bind:this={nameInputEl}
						id="preset-name-input"
						name="preset-name"
						type="text"
						required
						autofocus
						bind:value={label}
						oninput={() => {
							if (formError) formError = '';
						}}
						aria-invalid={formError || takenBy ? 'true' : undefined}
						aria-describedby={takenBy ? 'preset-name-taken' : undefined}
						placeholder="e.g. Gridfinity Bin - 2x2x6U"
						class="input-bordered input w-full input-sm"
						class:input-error={Boolean(formError || takenBy)}
					/>
					{#if takenBy}
						<p id="preset-name-taken" class="hint hint--error">
							"{takenBy.label}" already exists. Choose another name, or select that preset and update it.
						</p>
					{:else if studio.activeModelIsSpec}
						<p class="hint">Saves every value as a new preset, leaving the others as they are.</p>
					{:else}
						<p class="hint">
							Saves as a new preset without modifying <code class="font-mono">{scriptFile}</code>.
						</p>
					{/if}
				</FormField>

				<FormField label="Description" for="preset-desc-input" inline>
					<input
						id="preset-desc-input"
						name="preset-description"
						type="text"
						bind:value={description}
						placeholder="Optional short note shown on hover"
						class="input-bordered input w-full input-sm"
					/>
				</FormField>

				<FormField label="Tags" for="preset-tags-input" inline>
					<TagInput
						id="preset-tags-input"
						bind:tags
						bind:draft={tagDraft}
						subtle
						disabled={saving}
						placeholder="Add tags…"
					/>
				</FormField>
			</div>

			<PresetScopeField
				bind:scope
				libraryBlocked={studio.activeLibraryReadOnly ? READ_ONLY_LIBRARY_HINT : ''}
				userHint="Your personal preset."
				libraryHint="Adds a preset to the library."
			/>

			{#if userScopedComponentWarnings.length > 0}
				<Alert variant="warning" title="Local preset referenced">
					{#each userScopedComponentWarnings as msg (msg)}
						<p>{msg}</p>
					{/each}
				</Alert>
			{/if}

			<details bind:open={advancedOpen}>
				<summary class="cursor-pointer py-1 text-xs opacity-75 select-none hover:opacity-100">Advanced</summary>
				<div class="mt-2 space-y-2.5 rounded-box border border-base-300 bg-base-200/60 p-2.5">
					{#if !studio.activeModelIsSpec}
						<label class="flex cursor-pointer items-start gap-2 text-xs">
							<input
								type="checkbox"
								name="sparse-only"
								bind:checked={sparseOnly}
								class="checkbox mt-0.5 checkbox-xs checkbox-primary"
							/>
							<span class="leading-tight">
								<span class="block font-medium">Save only changed parameters</span>
								<span class="hint">
									Uncheck to save every setting, preventing future model updates from affecting this
									preset.
								</span>
							</span>
						</label>
					{/if}
					<label class="flex cursor-pointer items-center gap-2 text-xs">
						<input
							type="checkbox"
							name="set-as-preferred"
							bind:checked={setAsPreferred}
							disabled={saving}
							class="checkbox checkbox-xs checkbox-primary"
						/>
						<span class="font-medium">Set as preferred</span>
					</label>
				</div>
			</details>

			{#if formError}
				<Alert variant="error">{formError}</Alert>
			{/if}
		</form>
	{/if}

	{#snippet footer()}
		<div class="flex items-center justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={saving} onclick={closeModal}>Cancel</button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={saving || Boolean(takenBy)}>
				{#if saving}
					<span class="loading loading-xs loading-spinner"></span>
				{:else}
					{submitLabel}
				{/if}
			</button>
		</div>
	{/snippet}
</DialogShell>
