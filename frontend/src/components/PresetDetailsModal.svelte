<script lang="ts">
	import { untrack } from 'svelte';
	import { studio } from '../lib/studioState.svelte';
	import type { VerificationStatus } from '../lib/types';
	import { VERIFICATION_STATUSES, getPresetVerification } from '../lib/verification';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import VerificationIcon from './VerificationIcon.svelte';

	const formId = $props.id();

	let draftLabel = $state('');
	let draftDescription = $state('');
	let draftStatus = $state<VerificationStatus>('unverified');
	let draftNote = $state('');
	let draftIsDefault = $state(false);
	let saving = $state(false);
	let formError = $state('');

	const model = $derived(studio.activeModel);
	const preset = $derived(studio.selectedPreset);
	const current = $derived(getPresetVerification(preset));
	const modified = $derived(studio.paramsModified);

	/** Library presets and the base preset's note are stored in a read-only library's files. */
	const locked = $derived(Boolean(preset && studio.activeLibraryReadOnly && preset.source !== 'user'));

	const canEditMeta = $derived(
		Boolean(
			preset && !locked && preset.key !== 'default' && (preset.source === 'project' || preset.source === 'user'),
		),
	);

	const isStartupDefault = $derived(
		Boolean(
			preset
			&& (studio.defaultPresetKey !== '' ? preset.key === studio.defaultPresetKey : preset.key === 'default'),
		),
	);
	const isBaseActiveDefault = $derived(Boolean(preset && preset.key === 'default' && isStartupDefault));

	const metaDirty = $derived(
		Boolean(
			preset
			&& canEditMeta
			&& (draftLabel.trim() !== preset.label || draftDescription.trim() !== preset.description),
		),
	);
	const verDirty = $derived(draftStatus !== current.status || draftNote.trim() !== current.note);
	const defaultDirty = $derived(draftIsDefault !== isStartupDefault);
	const isDirty = $derived(metaDirty || verDirty || defaultDirty);

	function initializeForm() {
		draftLabel = preset?.label ?? '';
		draftDescription = preset?.description ?? '';
		draftStatus = current.status;
		draftNote = current.note;
		draftIsDefault = isStartupDefault;
		formError = '';
	}

	let isOpen = $derived(studio.presetDetailsModalOpen && Boolean(model && preset));
	let modelPath = $derived(
		model?.rel_path ? (model.library_name ? `${model.library_name}/${model.rel_path}` : model.rel_path) : '',
	);

	let wasOpen = false;
	$effect(() => {
		if (isOpen && !wasOpen) {
			wasOpen = true;
			untrack(() => initializeForm());
		} else if (!isOpen && wasOpen) {
			wasOpen = false;
		}
	});

	// Close if active model or selected preset changes underneath while open
	let prevModelId = studio.activeModelId;
	let prevPresetKey = studio.selectedPresetKey;
	$effect(() => {
		const nextModelId = studio.activeModelId;
		const nextPresetKey = studio.selectedPresetKey;
		if (nextModelId !== prevModelId || nextPresetKey !== prevPresetKey) {
			prevModelId = nextModelId;
			prevPresetKey = nextPresetKey;
			if (!saving && studio.presetDetailsModalOpen) {
				studio.presetDetailsModalOpen = false;
			}
		}
	});

	function closeModal() {
		if (saving) return;
		studio.presetDetailsModalOpen = false;
	}

	async function handleSave(e: SubmitEvent) {
		e.preventDefault();
		if (!preset) return;
		if (canEditMeta && !draftLabel.trim()) {
			formError = 'Preset name is required.';
			return;
		}

		saving = true;
		formError = '';
		try {
			let targetKey = preset.key;
			if (metaDirty) {
				targetKey = await studio.renamePreset(
					targetKey,
					preset.source,
					draftLabel.trim(),
					draftDescription.trim(),
				);
				prevPresetKey = targetKey;
			}
			if (verDirty) {
				await studio.updatePresetVerification(targetKey, preset.source, draftStatus, draftNote);
			}
			if (defaultDirty) {
				if (draftIsDefault) {
					await studio.setDefaultPreset(targetKey === 'default' ? '' : targetKey);
				} else {
					await studio.setDefaultPreset('');
				}
			}
			studio.presetDetailsModalOpen = false;
		} catch (err) {
			formError = err instanceof Error ? err.message : String(err);
		} finally {
			saving = false;
		}
	}
</script>

<DialogShell
	open={isOpen}
	title="Preset Details"
	subtitle={model?.name ?? ''}
	subtitleMono={modelPath}
	busy={saving}
	width="w-[34rem]"
	draggable
	resizable
	storageKey="preset-details"
	onclose={closeModal}
>
	{#if model && preset}
		<form id={formId} class="space-y-3.5" onsubmit={handleSave} novalidate>
			{#if canEditMeta}
				<div>
					<div class="mb-1 flex items-center justify-between gap-2">
						<label for="preset-details-name" class="text-xs font-semibold">Preset Name</label>
						<div class="flex shrink-0 items-center gap-1">
							{#if preset.source === 'project'}
								<span class="badge badge-soft badge-xs">Project</span>
							{:else}
								<span class="badge badge-soft badge-xs">User</span>
							{/if}
							{#if isStartupDefault}
								<span class="badge badge-soft badge-xs badge-primary">Default</span>
							{/if}
							{#if modified}
								<span class="badge badge-soft badge-xs badge-warning">Modified</span>
							{/if}
						</div>
					</div>
					<input
						id="preset-details-name"
						type="text"
						required
						bind:value={draftLabel}
						oninput={() => {
							if (formError) formError = '';
						}}
						placeholder="Preset name"
						class="input-bordered input w-full text-xs input-sm"
						class:input-error={Boolean(formError && !draftLabel.trim())}
					/>
				</div>

				<div>
					<label for="preset-details-description" class="mb-1 block text-xs font-semibold">
						Description
					</label>
					<textarea
						id="preset-details-description"
						bind:value={draftDescription}
						rows="2"
						placeholder="Optional description for this preset..."
						class="textarea-bordered textarea w-full py-1.5 text-xs leading-relaxed"></textarea>
				</div>
			{:else}
				<div class="space-y-2">
					<div class="space-y-1.5 rounded-box border border-base-300/80 bg-base-200/50 px-3.5 py-2.5">
						<div class="flex flex-wrap items-center gap-1.5">
							<h3 class="text-sm leading-snug font-semibold break-words">{preset.label}</h3>
							{#if preset.key === 'default'}
								<span
									class="badge shrink-0 badge-soft badge-xs badge-secondary"
									title="Base defaults defined in the model's Python source file"
								>
									Base
								</span>
							{:else}
								<span class="badge shrink-0 badge-soft badge-xs">Project</span>
							{/if}
							{#if isStartupDefault}
								<span class="badge shrink-0 badge-soft badge-xs badge-primary">Default</span>
							{/if}
							{#if modified}
								<span class="badge shrink-0 badge-soft badge-xs badge-warning">Modified</span>
							{/if}
						</div>
						{#if preset.description}
							<p class="text-xs leading-relaxed break-words whitespace-pre-wrap opacity-80">
								{preset.description}
							</p>
						{/if}
					</div>

					{#if preset.key === 'default'}
						<div class="space-y-1">
							<Alert
								variant="info"
								title="Base model metadata and parameters are defined in the source code"
							/>
							{#if model.parametric && !studio.activeLibraryReadOnly}
								<div class="flex justify-end">
									<button
										type="button"
										class="btn h-6 min-h-0 btn-ghost px-2 text-[11px] font-normal opacity-70 btn-xs hover:opacity-100"
										disabled={saving}
										onclick={() => studio.openUpdateSourceModal('metadata')}
									>
										Update source file…
									</button>
								</div>
							{/if}
						</div>
					{/if}
				</div>
			{/if}

			{#if locked}
				<Alert variant="info" title="This library is read-only">
					<p>
						Its presets and verification notes cannot be changed here. Save your own copy as a preset, or
						turn off read-only in Manage Libraries.
					</p>
				</Alert>
			{/if}

			<fieldset class="space-y-1.5" disabled={locked}>
				<legend class="text-xs font-semibold">Verification Status</legend>
				{#if modified}
					<Alert variant="warning" title="Parameters modified from saved preset">
						<p>Save or reset them before setting verification status.</p>
					</Alert>
				{/if}
				<div class="grid grid-cols-2 gap-2">
					{#each VERIFICATION_STATUSES as opt (opt.value)}
						{@const active = draftStatus === opt.value}
						<button
							type="button"
							aria-pressed={active}
							class="flex cursor-pointer items-start gap-2 rounded-field border px-2.5 py-2 text-left focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary disabled:cursor-not-allowed disabled:opacity-60 {active
								? opt.selectedButtonClass
								: 'border-base-300 bg-base-100 enabled:hover:border-base-content/30'}"
							onclick={() => {
								draftStatus = opt.value;
							}}
						>
							<VerificationIcon status={opt.value} class="mt-0.5 h-3.5 w-3.5" />
							<div class="min-w-0 space-y-0.5">
								<div class="text-xs leading-tight {active ? 'font-semibold' : 'font-medium'}">
									{opt.label}
								</div>
								<div class="text-[10px] leading-tight opacity-65">{opt.hint}</div>
							</div>
						</button>
					{/each}
				</div>
			</fieldset>

			<div>
				<label for="preset-details-verification-note" class="mb-1 block text-xs font-semibold">
					Verification Notes
				</label>
				<textarea
					id="preset-details-verification-note"
					bind:value={draftNote}
					rows="3"
					disabled={locked}
					placeholder="Material, measurements, tolerances, fit feedback, or known issues..."
					class="textarea-bordered textarea w-full py-1.5 text-xs leading-relaxed"></textarea>
			</div>

			<label
				class="flex items-center gap-2 text-xs {isBaseActiveDefault
					? 'cursor-default opacity-70'
					: 'cursor-pointer'}"
			>
				<input
					type="checkbox"
					class="checkbox checkbox-xs checkbox-primary"
					bind:checked={draftIsDefault}
					disabled={saving || isBaseActiveDefault}
				/>
				<span class="font-medium">
					Set as model default
					{#if isBaseActiveDefault}
						<span class="font-normal opacity-65">(active default)</span>
					{:else if !isStartupDefault && preset.key === 'default'}
						<span class="font-normal opacity-65">(resets default to Base)</span>
					{:else if isStartupDefault}
						<span class="font-normal opacity-65">(uncheck to reset to Base)</span>
					{/if}
				</span>
			</label>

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
