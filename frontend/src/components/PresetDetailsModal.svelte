<script lang="ts">
	import { untrack } from 'svelte';
	import { presetDisplayDescription } from '../lib/presetSelection';
	import { studio } from '../lib/studioState.svelte';
	import { normalizeTags } from '../lib/tags';
	import type { VerificationStatus } from '../lib/types';
	import { VERIFICATION_STATUSES, getPresetVerification } from '../lib/verification';
	import Alert from './Alert.svelte';
	import Badge from './Badge.svelte';
	import PresetSourceBadges from './PresetSourceBadges.svelte';
	import DialogShell from './DialogShell.svelte';
	import VerificationIcon from './VerificationIcon.svelte';

	const formId = $props.id();

	let draftStatus = $state<VerificationStatus>('unverified');
	let draftNote = $state('');
	let saving = $state(false);
	let formError = $state('');

	const model = $derived(studio.activeModel);
	// The Explorer's preset menu opens this on any preset; the preset bar on the selected one.
	const preset = $derived(
		studio.presetDetailsKey === null
			? studio.selectedPreset
			: (studio.presets.find((p) => p.key === studio.presetDetailsKey) ?? null),
	);
	const presetDesc = $derived(preset ? presetDisplayDescription(preset) : '');
	const current = $derived(getPresetVerification(preset));
	// Changed parameters only bear on the preset they were changed from.
	const modified = $derived(studio.paramsModified && preset?.key === studio.selectedPresetKey);

	/**
	 * Library presets and the base preset's note are stored in a read-only library's files,
	 * unless a user preset changes them: its verification is the user's own.
	 */
	const locked = $derived(
		Boolean(preset && studio.activeLibraryReadOnly && preset.source !== 'user' && !preset.user_layer),
	);

	const isPreferred = $derived(
		Boolean(preset && (studio.preferredKey !== '' ? preset.key === studio.preferredKey : preset.key === 'base')),
	);

	const isDirty = $derived(draftStatus !== current.status || draftNote.trim() !== current.note);

	function initializeForm() {
		draftStatus = current.status;
		draftNote = current.note;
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

	// Whichever way it opened, it opens next time on the selected preset.
	$effect(() => {
		if (!studio.presetDetailsModalOpen) studio.presetDetailsKey = null;
	});

	async function handleSave(e: SubmitEvent) {
		e.preventDefault();
		if (!preset) return;

		saving = true;
		formError = '';
		try {
			if (isDirty) {
				await studio.updatePresetVerification(
					preset.key,
					studio.presetVerificationScope(preset),
					draftStatus,
					draftNote,
				);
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
	title="Verification"
	subtitle={model?.name ?? ''}
	subtitleMono={modelPath}
	busy={saving}
	width="w-[32rem]"
	draggable
	resizable
	storageKey="preset-details"
	onclose={closeModal}
>
	{#if model && preset}
		<form id={formId} class="space-y-3.5" onsubmit={handleSave} novalidate>
			<div class="space-y-1.5 rounded-box border border-base-300/80 bg-base-200/50 px-3.5 py-2.5">
				<div class="flex flex-wrap items-center gap-1.5">
					<h3 class="text-sm leading-snug font-semibold break-words">{preset.label}</h3>
					<PresetSourceBadges {preset} />
					{#if isPreferred}
						<Badge tone="primary">Preferred</Badge>
					{/if}
					{#if modified}
						<Badge tone="warning">Modified</Badge>
					{/if}
				</div>
				{#if presetDesc}
					<p class="text-xs leading-relaxed break-words whitespace-pre-wrap opacity-80">
						{presetDesc}
					</p>
				{/if}
				{#if preset.tags && preset.tags.length > 0}
					<div class="flex flex-wrap gap-1 pt-0.5">
						{#each normalizeTags(preset.tags) as tag (tag)}
							<span class="tag-input__chip tag-input__chip--static">{tag}</span>
						{/each}
					</div>
				{/if}
			</div>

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
				<div class="grid grid-cols-4 gap-1.5">
					{#each VERIFICATION_STATUSES as opt (opt.value)}
						{@const active = draftStatus === opt.value}
						<button
							type="button"
							aria-pressed={active}
							title={opt.hint}
							class="flex cursor-pointer items-center justify-center gap-1.5 rounded-field border px-2 py-1.5 text-xs focus-visible:outline-offset-1 focus-visible:outline-primary focus-visible:outline-solid disabled:cursor-not-allowed disabled:opacity-60 {active
								? `${opt.selectedButtonClass} font-semibold`
								: 'border-base-300 bg-base-100 enabled:hover:border-base-content/30'}"
							onclick={() => {
								draftStatus = opt.value;
							}}
						>
							<VerificationIcon status={opt.value} class="h-3.5 w-3.5 shrink-0" />
							<span class="truncate">{opt.label}</span>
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

			{#if formError}
				<Alert variant="error" compact>{formError}</Alert>
			{/if}
		</form>
	{/if}

	{#snippet footer()}
		<div class="flex items-center justify-end gap-2">
			{#if preset?.user_layer && model}
				{@const target = { modelId: model.id, key: preset.key, action: 'revert' as const }}
				<button
					type="button"
					class="btn mr-auto btn-ghost btn-sm"
					disabled={saving}
					title="Remove your user preset's changes to this preset"
					onclick={() => {
						studio.presetDetailsModalOpen = false;
						studio.presetActionTarget = target;
					}}
				>
					Revert to Project Preset…
				</button>
			{/if}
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
