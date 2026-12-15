<script lang="ts">
	import { tick, untrack } from 'svelte';
	import {
		collectComponentFields,
		extractComponentPresetSelections,
		normalizeComponentPresetsForSave,
		paramsEqual,
		presetValues,
	} from '../lib/params';
	import { normalizePresetLabel, slugifyPresetLabel, suggestNewPresetName } from '../lib/presetNaming';
	import { pathBasename } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import { appendTags } from '../lib/tags';
	import type { Preset, PresetVerification } from '../lib/types';
	import { getPresetVerification } from '../lib/verification';
	import { PRESET_SOURCE_BADGES } from '../lib/statusBadges';
	import Alert from './Alert.svelte';
	import Badge from './Badge.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';
	import TagInput from './TagInput.svelte';

	const formId = $props.id();

	let nameInputEl: HTMLInputElement | undefined = $state();

	let saveMode = $state<'update' | 'new'>('new');
	let label = $state('');
	let description = $state('');
	let tags = $state<string[]>([]);
	let tagDraft = $state('');
	let scope = $state<'user' | 'project'>('user');
	let sparseOnly = $state(true);
	let setAsPreferred = $state(false);
	let advancedOpen = $state(false);

	let saving = $state(false);
	let formError = $state('');

	const savedPresets = $derived(
		studio.presets.filter((p) => p.key !== 'base' && (p.source === 'user' || p.source === 'project')),
	);

	const activeSavedPreset = $derived.by<Preset | null>(() => {
		const cur = studio.presets.find((p) => p.key === studio.selectedPresetKey);
		if (!cur || cur.key === 'base' || (cur.source !== 'user' && cur.source !== 'project')) {
			return null;
		}
		return cur;
	});

	const canUpdateActive = $derived(
		Boolean(
			activeSavedPreset
			&& !(studio.activeLibraryReadOnly && activeSavedPreset.source === 'project')
			&& studio.paramsModified,
		),
	);

	const activeScopeLabel = $derived(activeSavedPreset?.source === 'project' ? 'Project' : 'User');

	const canUpdateSource = $derived(
		Boolean(studio.activeModel?.parametric && !studio.activeModelIsSpec && !studio.activeLibraryReadOnly),
	);

	const activePresetVerification = $derived(activeSavedPreset ? getPresetVerification(activeSavedPreset) : null);

	const willResetVerification = $derived(
		Boolean(activePresetVerification && activePresetVerification.status !== 'unverified'),
	);

	const showUpdateAdvanced = $derived(!studio.activeModelIsSpec || canUpdateSource);

	const effectiveScope = $derived<'user' | 'project'>(
		saveMode === 'update' && activeSavedPreset
			? activeSavedPreset.source === 'project'
				? 'project'
				: 'user'
			: scope,
	);

	const matchingExisting = $derived.by<Preset | null>(() => {
		const trimmed = label.trim();
		if (!trimmed) return null;
		const norm = normalizePresetLabel(trimmed);
		const slug = slugifyPresetLabel(trimmed);

		const sameScope = savedPresets.filter((p) => p.source === scope);
		const otherScope = savedPresets.filter((p) => p.source !== scope);

		return (
			sameScope.find((p) => normalizePresetLabel(p.label) === norm)
			?? sameScope.find((p) => p.key === slug)
			?? otherScope.find((p) => normalizePresetLabel(p.label) === norm)
			?? otherScope.find((p) => p.key === slug)
			?? null
		);
	});

	const isSavingFromBase = $derived(studio.selectedPresetKey === 'base');

	type MatchKind = 'overwrite' | 'override-local' | 'replace-project' | null;

	const matchKind = $derived.by<MatchKind>(() => {
		if (!matchingExisting) return null;
		if (matchingExisting.source === scope) return 'overwrite';
		if (matchingExisting.source === 'project' && scope === 'user') return 'override-local';
		return 'replace-project';
	});

	const matchedByKeyOnly = $derived(
		Boolean(matchingExisting && normalizePresetLabel(matchingExisting.label) !== normalizePresetLabel(label)),
	);

	const matchingParamsChanged = $derived.by(() => {
		if (!matchingExisting) return false;
		const existingParams = presetValues(matchingExisting, studio.defaults);
		const existingCompPresets = normalizeComponentPresetsForSave(
			extractComponentPresetSelections(matchingExisting, studio.fields),
			existingParams,
			studio.defaults,
			studio.fields,
		);
		return (
			!paramsEqual(studio.params, existingParams)
			|| !paramsEqual(studio.effectiveComponentPresets, existingCompPresets)
		);
	});

	const userScopedComponentWarnings = $derived.by<string[]>(() => {
		if (effectiveScope !== 'project') return [];
		const warnings: string[] = [];
		const activeRefs = studio.effectiveComponentPresets;
		for (const f of collectComponentFields(studio.fields)) {
			const refKey = activeRefs[f.path];
			if (!refKey || refKey === 'base' || !f.component_id) continue;
			const bundle = studio.components[f.component_id];
			const matched = bundle?.presets.find((p) => p.key === refKey);
			if (matched && matched.source === 'user') {
				const kind = f.component_role === 'spec' ? 'spec' : 'component';
				warnings.push(
					`${f.label} references a user-only ${kind} preset ("${matched.label}") that isn't saved in the project folder.`,
				);
			}
		}
		return warnings;
	});

	const isAlreadyPreferred = $derived(Boolean(matchingExisting && studio.preferredKey === matchingExisting.key));

	const overwriteNotice = $derived.by<{
		variant: 'info' | 'warning' | 'error';
		title: string;
		detail: string;
	} | null>(() => {
		if (!matchingExisting || !matchKind) return null;
		const targetName = matchingExisting.label;
		if (matchKind === 'overwrite') {
			const scopeLabel = scope === 'project' ? 'project' : 'user';
			return {
				variant: scope === 'project' ? 'error' : 'warning',
				title: `Existing ${scopeLabel} preset will be overwritten`,
				detail: matchedByKeyOnly
					? `Maps to the same preset key as "${targetName}". Change the name to save as a new preset.`
					: 'Change the name to save as a new preset.',
			};
		}
		if (matchKind === 'override-local') {
			return {
				variant: 'info',
				title: 'Existing project preset will be overridden',
				detail: matchedByKeyOnly
					? `Maps to the same preset key as "${targetName}" on this device. Change the name to save as a new preset.`
					: 'Saves a local override on this device without modifying the project preset. Change the name to save as a new preset.',
			};
		}
		return {
			variant: 'error',
			title: 'Existing user preset will be replaced',
			detail: matchedByKeyOnly
				? `Maps to the same preset key as "${targetName}" and will remove your local user copy. Change the name to save as a new preset.`
				: 'Removes your local user copy when saved as a Project preset. Change the name to save as a new preset.',
		};
	});

	const submitLabel = $derived.by(() => {
		if (canUpdateActive && saveMode === 'update') return 'Update';
		if (matchKind === 'override-local') return 'Save Override';
		if (matchKind === 'overwrite' || matchKind === 'replace-project') return 'Overwrite';
		return 'Save';
	});

	const nameDescribedBy = $derived(
		[overwriteNotice ? 'preset-name-match-notice' : '', formError ? 'save-preset-form-error' : '']
			.filter(Boolean)
			.join(' '),
	);

	function initializeForm() {
		formError = '';
		sparseOnly = true;
		setAsPreferred = false;
		advancedOpen = false;

		const cur = studio.presets.find((p) => p.key === studio.selectedPresetKey);
		saveMode = 'new';
		label = suggestNewPresetName({
			exportFilename: studio.defaultExportFilename,
			modelName: studio.activeModel?.name,
			modelRelPath: studio.activeModel?.rel_path,
			basePresetLabel: cur?.label,
			existingPresets: studio.presets,
		});
		description = '';
		tags = [];
		tagDraft = '';
		scope = studio.config.preset_save_scope === 'project' ? 'project' : 'user';
		// A read-only library takes no project presets; the user's own settings always can.
		if (studio.activeLibraryReadOnly) scope = 'user';
	}

	let isOpen = $derived(studio.savePresetModalOpen && Boolean(studio.activeModel));

	let wasOpen = false;
	$effect(() => {
		if (isOpen && !wasOpen) {
			wasOpen = true;
			untrack(() => initializeForm());
			if (saveMode === 'new') {
				queueMicrotask(() => {
					nameInputEl?.focus();
					if (label) {
						nameInputEl?.select();
					}
				});
			}
		} else if (!isOpen && wasOpen) {
			wasOpen = false;
		}
	});

	function selectMode(nextMode: 'update' | 'new') {
		if (saveMode === nextMode) return;
		saveMode = nextMode;
		formError = '';
		if (nextMode === 'new') {
			void tick().then(() => {
				nameInputEl?.focus();
				if (label) {
					nameInputEl?.select();
				}
			});
		}
	}

	function closeModal() {
		if (saving) return;
		studio.savePresetModalOpen = false;
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();

		if (canUpdateActive && saveMode === 'update' && activeSavedPreset) {
			const existingVer = getPresetVerification(activeSavedPreset);
			const nextVerification: PresetVerification = { status: 'unverified', note: existingVer.note };
			const targetScope = activeSavedPreset.source === 'project' ? 'project' : 'user';

			saving = true;
			formError = '';
			try {
				const saved = await studio.savePreset(
					activeSavedPreset.label,
					activeSavedPreset.description,
					targetScope,
					!sparseOnly,
					nextVerification,
					activeSavedPreset.tags,
				);
				if (saved) {
					saving = false;
					closeModal();
				}
			} catch (err) {
				formError = err instanceof Error ? err.message : String(err);
			} finally {
				saving = false;
			}
			return;
		}

		const trimmed = label.trim();
		if (!trimmed) {
			formError = 'Preset name is required.';
			nameInputEl?.focus();
			return;
		}

		let nextVerification: PresetVerification | null = null;
		if (matchingExisting) {
			const existingVer = getPresetVerification(matchingExisting);
			nextVerification = matchingParamsChanged
				? { status: 'unverified', note: existingVer.note }
				: { status: existingVer.status, note: existingVer.note };
		}

		saving = true;
		formError = '';
		try {
			const saved = await studio.savePreset(
				trimmed,
				description.trim(),
				scope,
				!sparseOnly,
				nextVerification,
				appendTags(tags, tagDraft),
			);
			if (saved) {
				if (setAsPreferred && !isAlreadyPreferred && saved.key) {
					await studio.setPreferredPreset(saved.key);
				}
				saving = false;
				closeModal();
			}
		} catch (err) {
			formError = err instanceof Error ? err.message : String(err);
		} finally {
			saving = false;
		}
	}
</script>

{#snippet sparseOnlyOption()}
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
					Uncheck to save every setting, preventing future model updates from affecting this preset.
				</span>
			</span>
		</label>
	{/if}
{/snippet}

{#snippet updateSourceOption(withDivider: boolean)}
	{#if canUpdateSource && studio.activeModel}
		<div class="flex items-center justify-between gap-3 {withDivider ? 'border-t border-base-300/70 pt-2.5' : ''}">
			<div class="min-w-0 leading-tight">
				<span class="block text-xs font-medium">Update source file</span>
				<span class="hint">
					Write current values back to
					<code class="font-mono">{pathBasename(studio.activeModel.rel_path)}</code> defaults.
				</span>
			</div>
			<button
				type="button"
				class="btn shrink-0 btn-outline btn-xs"
				disabled={saving}
				onclick={() => studio.openUpdateSourceModal()}
			>
				Update…
			</button>
		</div>
	{/if}
{/snippet}

<DialogShell
	open={isOpen}
	title="Save Preset"
	subtitle={studio.activeModel?.name ?? ''}
	busy={saving}
	width="w-[32rem]"
	draggable
	onclose={closeModal}
>
	{#if studio.activeModel}
		<form id={formId} class="space-y-3" aria-label="Save Preset" onsubmit={handleSubmit} novalidate>
			{#if canUpdateActive && activeSavedPreset}
				<div
					class="grid grid-cols-2 gap-1 rounded-box border border-base-300 bg-base-200/70 p-1"
					role="tablist"
				>
					<button
						type="button"
						role="tab"
						aria-selected={saveMode === 'new'}
						class="btn h-7 min-h-0 truncate text-xs btn-xs {saveMode === 'new'
							? 'btn-primary'
							: 'btn-ghost'}"
						onclick={() => selectMode('new')}
					>
						New Preset
					</button>
					<button
						type="button"
						role="tab"
						aria-selected={saveMode === 'update'}
						class="btn h-7 min-h-0 truncate text-xs btn-xs {saveMode === 'update'
							? 'btn-primary'
							: 'btn-ghost'}"
						onclick={() => selectMode('update')}
					>
						Update {activeScopeLabel} Preset
					</button>
				</div>
			{/if}

			{#if canUpdateActive && saveMode === 'update' && activeSavedPreset}
				<div class="space-y-1.5 rounded-box border border-base-300 bg-base-200/50 px-3 py-2.5">
					<div class="flex flex-wrap items-center gap-1.5">
						<span class="text-xs font-semibold">{activeSavedPreset.label}</span>
						<Badge
							tone={activeSavedPreset.source === 'project'
								? PRESET_SOURCE_BADGES.project.tone
								: PRESET_SOURCE_BADGES.user.tone}
						>
							{activeScopeLabel}
						</Badge>
					</div>
					<p class="hint">
						Updates parameter values for this preset while preserving its name, description, and tags.
					</p>
				</div>

				{#if activeSavedPreset.source === 'project'}
					<Alert variant="warning" title="Overwrites project preset">
						<p>
							Updates the preset saved in the project folder.
							{#if willResetVerification}
								Its verification status will reset to <strong>Unverified</strong> (any note is preserved).
							{/if}
						</p>
					</Alert>
				{:else if willResetVerification}
					<Alert variant="info" title="Resets verification status">
						<p>
							Updating parameter values will reset this preset's verification status to
							<strong>Unverified</strong> (any note is preserved).
						</p>
					</Alert>
				{/if}

				{#if userScopedComponentWarnings.length > 0}
					<Alert variant="warning" title="Local preset referenced">
						{#each userScopedComponentWarnings as msg (msg)}
							<p>{msg}</p>
						{/each}
					</Alert>
				{/if}

				{#if showUpdateAdvanced}
					<details bind:open={advancedOpen}>
						<summary class="cursor-pointer py-1 text-xs opacity-75 select-none hover:opacity-100">
							Advanced
						</summary>
						<div class="mt-2 space-y-2.5 rounded-box border border-base-300 bg-base-200/60 p-2.5">
							{@render sparseOnlyOption()}
							{@render updateSourceOption(!studio.activeModelIsSpec)}
						</div>
					</details>
				{/if}
			{:else}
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
							aria-invalid={formError ? 'true' : undefined}
							aria-describedby={nameDescribedBy || undefined}
							placeholder="e.g. Gridfinity Bin - 2x2x6U"
							class="input-bordered input w-full input-sm"
							class:input-error={Boolean(formError)}
						/>
						{#if overwriteNotice}
							<Alert
								id="preset-name-match-notice"
								variant={overwriteNotice.variant}
								role="status"
								title={overwriteNotice.title}
								class="mt-1"
							>
								<p>{overwriteNotice.detail}</p>
							</Alert>
						{:else if studio.activeModelIsSpec}
							<p class="hint">Saves every value as a new preset, leaving the others as they are.</p>
						{:else if isSavingFromBase}
							<p class="hint">
								Saves as a new preset without modifying
								<code class="font-mono">{pathBasename(studio.activeModel.rel_path)}</code>.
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

				{#if studio.activeLibraryReadOnly}
					<p class="hint">Saved locally on this device.</p>
				{:else}
					<fieldset class="space-y-1.5">
						<legend class="text-xs font-semibold">Preset Type</legend>
						<div class="grid grid-cols-2 gap-2">
							<label
								class={`flex cursor-pointer items-start gap-2 rounded-box border p-2.5 text-xs ${
									scope === 'user'
										? 'border-primary bg-primary/5'
										: 'border-base-300 bg-base-100 hover:border-base-content/25'
								}`}
							>
								<input
									type="radio"
									name="preset-scope"
									value="user"
									bind:group={scope}
									class="radio mt-0.5 radio-xs radio-primary"
								/>
								<span class="leading-tight">
									<span class="block font-medium">User</span>
									<span class="hint">Saved in your user settings on this device.</span>
								</span>
							</label>

							<label
								class={`flex cursor-pointer items-start gap-2 rounded-box border p-2.5 text-xs ${
									scope === 'project'
										? 'border-primary bg-primary/5'
										: 'border-base-300 bg-base-100 hover:border-base-content/25'
								}`}
							>
								<input
									type="radio"
									name="preset-scope"
									value="project"
									bind:group={scope}
									class="radio mt-0.5 radio-xs radio-primary"
								/>
								<span class="leading-tight">
									<span class="block font-medium">Project</span>
									<span class="hint">Saved in the project folder alongside the model.</span>
								</span>
							</label>
						</div>
					</fieldset>
				{/if}

				{#if userScopedComponentWarnings.length > 0}
					<Alert variant="warning" title="Local preset referenced">
						{#each userScopedComponentWarnings as msg (msg)}
							<p>{msg}</p>
						{/each}
					</Alert>
				{/if}

				<details bind:open={advancedOpen}>
					<summary class="cursor-pointer py-1 text-xs opacity-75 select-none hover:opacity-100">
						Advanced
					</summary>
					<div class="mt-2 space-y-2.5 rounded-box border border-base-300 bg-base-200/60 p-2.5">
						{@render sparseOnlyOption()}

						<label
							class="flex items-center gap-2 text-xs {isAlreadyPreferred
								? 'cursor-default opacity-70'
								: 'cursor-pointer'}"
						>
							<input
								type="checkbox"
								name="set-as-preferred"
								checked={isAlreadyPreferred || setAsPreferred}
								disabled={saving || isAlreadyPreferred}
								onchange={(e) => {
									setAsPreferred = e.currentTarget.checked;
								}}
								class="checkbox checkbox-xs checkbox-primary"
							/>
							<span class="font-medium">
								Set as preferred
								{#if isAlreadyPreferred}
									<span class="font-normal opacity-65">(currently preferred)</span>
								{/if}
							</span>
						</label>

						{@render updateSourceOption(true)}
					</div>
				</details>
			{/if}

			{#if formError}
				<Alert id="save-preset-form-error" variant="error">
					{formError}
				</Alert>
			{/if}
		</form>
	{/if}

	{#snippet footer()}
		<div class="flex items-center justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={saving} onclick={closeModal}>Cancel</button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={saving}>
				{#if saving}
					<span class="loading loading-xs loading-spinner"></span>
				{:else}
					{submitLabel}
				{/if}
			</button>
		</div>
	{/snippet}
</DialogShell>
