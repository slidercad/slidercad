<script lang="ts">
	import RowActionButton from './RowActionButton.svelte';
	import { tick, untrack } from 'svelte';
	import { studio, type PresetManageAction } from '../lib/studioState.svelte';
	import {
		BASE_DEFAULT_LABEL,
		BASE_PRESET_KEY,
		isCustomBaseLabel,
		presetDisplayDescription,
	} from '../lib/presetSelection';
	import type { Preset, VerificationStatus } from '../lib/types';
	import {
		VERIFICATION_STATUSES,
		formatVerificationTooltip,
		getPresetVerification,
		getVerificationMeta,
	} from '../lib/verification';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import VerificationIcon from './VerificationIcon.svelte';
	import LucidePenLine from '~icons/lucide/pen-line';
	import LucidePin from '~icons/lucide/pin';
	import LucideTag from '~icons/lucide/tag';
	import { normalizeTags } from '../lib/tags';
	import { PRESET_SOURCE_BADGES } from '../lib/statusBadges';
	import Badge from './Badge.svelte';
	import IconButton from './IconButton.svelte';
	import TagInput from './TagInput.svelte';

	let actionBusy = $state(false);
	let manageError = $state('');
	let manageSuccess = $state('');

	// Inline model tags bar state
	let modelTags = $state<string[]>([]);
	let modelTagDraft = $state('');
	let savingModelTags = $state(false);
	let queuedModelTags: string[] | null = null;

	// Inline edit state (name, description)
	let editingKey = $state<string | null>(null);
	let editLabel = $state('');
	let editDescription = $state('');

	// Inline preset tags state
	let taggingKey = $state<string | null>(null);
	let taggingTags = $state<string[]>([]);
	let taggingDraft = $state('');
	let savingPresetTags = $state(false);
	let queuedPresetTags: { preset: Preset; tags: string[] } | null = null;

	// Inline verification state
	let verifyingKey = $state<string | null>(null);
	let verifyStatus = $state<VerificationStatus>('unverified');
	let verifyNote = $state('');

	// Inline delete confirm state
	let deletingKey = $state<string | null>(null);

	const activeModel = $derived(studio.activeModel);
	const isReadOnlyLibrary = $derived(studio.activeLibraryReadOnly);
	const projectModelTags = $derived(activeModel?.project_tags ?? []);
	const userModelTags = $derived(activeModel?.user_tags ?? []);
	const currentEditableModelTags = $derived(
		normalizeTags(isReadOnlyLibrary ? userModelTags : [...projectModelTags, ...userModelTags]),
	);

	const savedPresets = $derived(
		studio.presets.filter((p) => p.key !== 'base' && (p.source === 'user' || p.source === 'project')),
	);

	const canonicalBase = $derived(studio.presets.find((p) => p.key === 'base') ?? null);
	const canonicalBaseDesc = $derived(canonicalBase ? presetDisplayDescription(canonicalBase) : '');

	const READ_ONLY_TITLE = 'Read-only library: its own presets cannot be changed';

	/** Library presets (and the base preset's note) live in a read-only library's files. */
	function locked(preset: Preset): boolean {
		return studio.activeLibraryReadOnly && preset.source !== 'user';
	}

	function initializeState() {
		modelTags = [...currentEditableModelTags];
		modelTagDraft = '';
		queuedModelTags = null;
		editingKey = null;
		taggingKey = null;
		queuedPresetTags = null;
		verifyingKey = null;
		deletingKey = null;
		manageError = '';
		manageSuccess = '';
	}

	let isOpen = $derived(studio.managePresetsModalOpen && Boolean(studio.activeModel));

	let wasOpen = false;
	$effect(() => {
		if (isOpen && !wasOpen) {
			wasOpen = true;
			untrack(() => {
				initializeState();
				if (studio.managePresetsFocus) {
					beginAction(studio.managePresetsFocus.key, studio.managePresetsFocus.action);
					studio.managePresetsFocus = null;
				}
			});
		} else if (!isOpen && wasOpen) {
			wasOpen = false;
		}
	});

	function closeModal() {
		if (actionBusy) return;
		studio.managePresetsModalOpen = false;
	}

	function handleDialogKeydown(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			if (editingKey) {
				e.preventDefault();
				e.stopPropagation();
				editingKey = null;
				return;
			}
			if (taggingKey) {
				e.preventDefault();
				e.stopPropagation();
				taggingKey = null;
				return;
			}
			if (verifyingKey) {
				e.preventDefault();
				e.stopPropagation();
				verifyingKey = null;
				return;
			}
			if (deletingKey) {
				e.preventDefault();
				e.stopPropagation();
				deletingKey = null;
			}
		}
	}

	function handleDialogCancel() {
		if (actionBusy) return;
		if (editingKey) {
			editingKey = null;
			return;
		}
		if (taggingKey) {
			taggingKey = null;
			return;
		}
		if (verifyingKey) {
			verifyingKey = null;
			return;
		}
		if (deletingKey) {
			deletingKey = null;
			return;
		}
		closeModal();
	}

	async function queueSaveModelTags(nextTags: string[]) {
		if (!activeModel) return;
		queuedModelTags = nextTags;
		if (savingModelTags) return;

		const modelId = activeModel.id;
		const scope = isReadOnlyLibrary ? 'user' : 'project';
		let clearUserScope = scope === 'project' && (activeModel.user_tags?.length ?? 0) > 0;
		savingModelTags = true;
		manageError = '';
		try {
			while (queuedModelTags !== null) {
				const batch = queuedModelTags;
				queuedModelTags = null;
				await studio.setModelTags(modelId, batch, scope);
				if (clearUserScope) {
					await studio.setModelTags(modelId, [], 'user');
					clearUserScope = false;
				}
			}
		} catch (err) {
			manageError = err instanceof Error ? err.message : String(err);
			modelTags = [...currentEditableModelTags];
			queuedModelTags = null;
		} finally {
			savingModelTags = false;
		}
	}

	function startTagging(preset: Preset) {
		if (taggingKey === preset.key) {
			taggingKey = null;
			return;
		}
		editingKey = null;
		verifyingKey = null;
		deletingKey = null;
		manageError = '';
		manageSuccess = '';
		taggingKey = preset.key;
		taggingTags = normalizeTags(preset.tags);
		taggingDraft = '';
	}

	async function queueSavePresetTags(preset: Preset, nextTags: string[]) {
		queuedPresetTags = { preset, tags: nextTags };
		if (savingPresetTags) return;

		savingPresetTags = true;
		manageError = '';
		try {
			while (queuedPresetTags !== null) {
				const batch = queuedPresetTags;
				queuedPresetTags = null;
				const effectiveLabel =
					batch.preset.key === BASE_PRESET_KEY && !isCustomBaseLabel(batch.preset.label)
						? ''
						: batch.preset.label;
				await studio.renamePreset(
					batch.preset.key,
					batch.preset.source,
					effectiveLabel,
					batch.preset.description,
					batch.tags,
				);
			}
		} catch (err) {
			manageError = err instanceof Error ? err.message : String(err);
			if (taggingKey === preset.key) {
				taggingTags = normalizeTags(preset.tags);
			}
			queuedPresetTags = null;
		} finally {
			savingPresetTags = false;
		}
	}

	function startDelete(preset: Preset) {
		editingKey = null;
		taggingKey = null;
		verifyingKey = null;
		deletingKey = preset.key;
	}

	/** Begins a step on one preset, as asked from the Explorer's preset menu, and scrolls to it. */
	function beginAction(key: string, action: PresetManageAction) {
		const preset = studio.presets.find((p) => p.key === key);
		if (!preset) return;
		const start = { edit: startEdit, tags: startTagging, verify: startVerify, delete: startDelete }[action];
		start(preset);
		void tick().then(() => {
			document
				.querySelector(`[data-manage-preset-key="${CSS.escape(key)}"]`)
				?.scrollIntoView({ block: 'nearest' });
		});
	}

	function startEdit(preset: Preset) {
		deletingKey = null;
		verifyingKey = null;
		taggingKey = null;
		manageError = '';
		manageSuccess = '';
		editingKey = preset.key;
		if (preset.key === BASE_PRESET_KEY) {
			editLabel = isCustomBaseLabel(preset.label) ? preset.label : '';
			editDescription = preset.description;
		} else {
			editLabel = preset.label;
			editDescription = preset.description;
		}
	}

	function startVerify(preset: Preset) {
		editingKey = null;
		taggingKey = null;
		deletingKey = null;
		manageError = '';
		manageSuccess = '';
		const ver = getPresetVerification(preset);
		verifyingKey = preset.key;
		verifyStatus = ver.status;
		verifyNote = ver.note;
	}

	async function submitVerify(preset: Preset) {
		actionBusy = true;
		manageError = '';
		manageSuccess = '';
		try {
			await studio.updatePresetVerification(preset.key, preset.source, verifyStatus, verifyNote);
			verifyingKey = null;
			const meta = getVerificationMeta(verifyStatus);
			manageSuccess = `Updated verification for "${preset.label}" (${meta.label}).`;
		} catch (err) {
			manageError = err instanceof Error ? err.message : String(err);
		} finally {
			actionBusy = false;
		}
	}

	async function submitEdit(preset: Preset) {
		const trimmed = editLabel.replace(/\s+/g, ' ').trim();
		if (!trimmed && preset.key !== 'base') {
			manageError = 'Preset name is required.';
			return;
		}
		actionBusy = true;
		manageError = '';
		manageSuccess = '';
		try {
			await studio.renamePreset(preset.key, preset.source, trimmed, editDescription.trim());
			editingKey = null;
			manageSuccess = preset.key === 'base' ? 'Updated Base preset.' : `Updated preset "${trimmed}".`;
		} catch (err) {
			manageError = err instanceof Error ? err.message : String(err);
		} finally {
			actionBusy = false;
		}
	}

	async function handleTogglePreferred(preset: Preset) {
		actionBusy = true;
		manageError = '';
		manageSuccess = '';
		try {
			if (preset.key === 'base') {
				await studio.setPreferredPreset('');
				manageSuccess = 'Preferred preset reset to base.';
			} else if (studio.preferredKey === preset.key) {
				await studio.setPreferredPreset('');
				manageSuccess = 'Preferred preset reset to base.';
			} else {
				await studio.setPreferredPreset(preset.key);
				manageSuccess = `"${preset.label}" set as preferred.`;
			}
		} catch (err) {
			manageError = err instanceof Error ? err.message : String(err);
		} finally {
			actionBusy = false;
		}
	}

	async function handleConfirmDelete(preset: Preset) {
		actionBusy = true;
		manageError = '';
		manageSuccess = '';
		try {
			await studio.deletePreset(preset.key, preset.source);
			deletingKey = null;
			if (editingKey === preset.key) {
				editingKey = null;
			}
			if (taggingKey === preset.key) {
				taggingKey = null;
			}
			if (verifyingKey === preset.key) {
				verifyingKey = null;
			}
			manageSuccess = `Deleted "${preset.label}".`;
		} catch (err) {
			manageError = err instanceof Error ? err.message : String(err);
		} finally {
			actionBusy = false;
		}
	}
</script>

<DialogShell
	open={isOpen}
	title="Manage Presets"
	subtitle={studio.activeModel?.name ?? ''}
	busy={actionBusy || savingModelTags || savingPresetTags}
	width="w-[36rem]"
	draggable
	resizable
	storageKey="manage-presets"
	onclose={closeModal}
	oncancel={handleDialogCancel}
	onkeydown={handleDialogKeydown}
>
	{#snippet nav()}
		{#if activeModel}
			<div class="border-b border-base-300/70 pb-2.5">
				<div class="flex items-start gap-1.5">
					<span
						class="flex h-7 shrink-0 items-center"
						title={studio.activeModelIsSpec
							? 'Spec tags (inherited by all presets)'
							: 'Model tags (inherited by all presets)'}
					>
						<LucideTag class="h-3.5 w-3.5 opacity-55" aria-hidden="true" />
					</span>
					<div class="min-w-0 flex-1">
						<TagInput
							id="manage-model-tags"
							bind:tags={modelTags}
							bind:draft={modelTagDraft}
							lockedTags={isReadOnlyLibrary ? projectModelTags : []}
							disabled={actionBusy}
							subtle
							placeholder={isReadOnlyLibrary
								? 'Add personal tags…'
								: studio.activeModelIsSpec
									? 'Add spec tags…'
									: 'Add model tags…'}
							onchange={(next) => void queueSaveModelTags(next)}
						/>
					</div>
				</div>
			</div>
		{/if}
	{/snippet}

	<div class="space-y-2.5">
		{#snippet restingTags(target: Preset)}
			{#if taggingKey !== target.key && target.tags && target.tags.length > 0}
				{#if locked(target)}
					<div class="mt-1 flex flex-wrap items-center gap-1">
						<LucideTag class="h-3 w-3 shrink-0 opacity-45" aria-hidden="true" />
						{#each normalizeTags(target.tags) as tag (tag)}
							<span class="tag-input__chip tag-input__chip--static tag-input__chip--locked">{tag}</span>
						{/each}
					</div>
				{:else}
					<button
						type="button"
						class="tag-input__chip-trigger mt-1 flex cursor-pointer flex-wrap items-center gap-1 text-left"
						title="Click to edit tags"
						disabled={actionBusy}
						onclick={() => startTagging(target)}
					>
						<LucideTag class="h-3 w-3 shrink-0 opacity-45" aria-hidden="true" />
						{#each normalizeTags(target.tags) as tag (tag)}
							<span class="tag-input__chip tag-input__chip--static">{tag}</span>
						{/each}
					</button>
				{/if}
			{/if}
		{/snippet}
		{#if canonicalBase}
			{@const isPreferredActive = studio.preferredKey === ''}
			{@const baseVer = getPresetVerification(canonicalBase)}
			{@const baseVerLabel = getVerificationMeta(baseVer.status).label}
			<div
				class="space-y-2 rounded-box border border-base-300 bg-base-200/60 px-3 py-2"
				data-manage-preset-key={canonicalBase.key}
			>
				{#if editingKey === canonicalBase.key}
					<form
						class="space-y-2"
						onsubmit={(e) => {
							e.preventDefault();
							void submitEdit(canonicalBase);
						}}
					>
						<label class="block space-y-1">
							<span class="hint block font-medium">Preset Name</span>
							<input
								type="text"
								bind:value={editLabel}
								placeholder="Base"
								class="input-bordered input w-full bg-base-100 text-xs input-xs"
							/>
						</label>
						<label class="block space-y-1">
							<span class="hint block font-medium">Description</span>
							<textarea
								bind:value={editDescription}
								rows="2"
								placeholder="Optional short note shown on hover"
								class="textarea-bordered textarea w-full resize-none bg-base-100 text-xs leading-snug textarea-xs"
							></textarea>
						</label>
						<div class="flex justify-end gap-1.5">
							<button
								type="button"
								class="btn btn-ghost btn-xs"
								disabled={actionBusy}
								onclick={() => {
									editingKey = null;
								}}
							>
								Cancel
							</button>
							<button type="submit" class="btn btn-primary btn-xs" disabled={actionBusy}> Save </button>
						</div>
					</form>
				{:else if verifyingKey === canonicalBase.key}
					<form
						class="space-y-2"
						onsubmit={(e) => {
							e.preventDefault();
							void submitVerify(canonicalBase);
						}}
					>
						<div class="flex items-center gap-1.5">
							<span class="truncate text-xs font-semibold">{canonicalBase.label}</span>
							<Badge
								tone={PRESET_SOURCE_BADGES.base.tone}
								title="Base defaults defined in the model's Python source file"
							>
								Base
							</Badge>
						</div>
						<div class="grid grid-cols-4 gap-1.5">
							{#each VERIFICATION_STATUSES as opt (opt.value)}
								{@const active = verifyStatus === opt.value}
								<button
									type="button"
									aria-pressed={active}
									title={opt.hint}
									class="flex cursor-pointer items-center justify-center gap-1.5 rounded-field border px-2 py-1 text-left text-2xs focus-visible:outline-offset-1 focus-visible:outline-primary focus-visible:outline-solid {active
										? `${opt.selectedButtonClass} font-semibold`
										: 'border-base-300 bg-base-100 hover:border-base-content/30'}"
									onclick={() => {
										verifyStatus = opt.value;
									}}
								>
									<VerificationIcon status={opt.value} class="h-3.5 w-3.5 shrink-0" />
									<span class="truncate">{opt.label}</span>
								</button>
							{/each}
						</div>
						<textarea
							bind:value={verifyNote}
							rows="2"
							placeholder="Optional verification notes (material, measurements, tolerances, fit feedback...)"
							class="textarea-bordered textarea w-full resize-none bg-base-100 text-xs leading-snug textarea-xs"
						></textarea>
						<div class="flex justify-end gap-1.5">
							<button
								type="button"
								class="btn btn-ghost btn-xs"
								disabled={actionBusy}
								onclick={() => {
									verifyingKey = null;
								}}
							>
								Cancel
							</button>
							<button type="submit" class="btn btn-primary btn-xs" disabled={actionBusy}> Save </button>
						</div>
					</form>
				{:else}
					<div class="flex items-center justify-between gap-2">
						<div class="min-w-0">
							<div class="flex min-w-0 items-center gap-1.5">
								<span class="truncate text-xs font-medium">{canonicalBase.label}</span>
								<Badge
									tone={PRESET_SOURCE_BADGES.base.tone}
									title="Base defaults defined in the model's Python source file"
								>
									{BASE_DEFAULT_LABEL}
								</Badge>
								{#if isPreferredActive}
									<Badge tone="primary">Preferred</Badge>
								{/if}
							</div>
							{#if canonicalBaseDesc}
								<p class="hint truncate">{canonicalBaseDesc}</p>
							{/if}
							{#if baseVer.note}
								<p class="hint truncate italic" title={baseVer.note}>
									{baseVer.note}
								</p>
							{/if}
							{@render restingTags(canonicalBase)}
						</div>
						<div class="flex shrink-0 items-center gap-0.5">
							<button
								type="button"
								class="btn btn-square btn-ghost btn-xs {baseVer.status === 'unverified' && !baseVer.note
									? 'opacity-60 hover:opacity-100'
									: 'opacity-90 hover:opacity-100'}"
								disabled={actionBusy || locked(canonicalBase)}
								title={locked(canonicalBase)
									? `${formatVerificationTooltip(baseVer.status, baseVer.note)} — ${READ_ONLY_TITLE}`
									: formatVerificationTooltip(baseVer.status, baseVer.note)}
								aria-label={`Verification (${baseVerLabel}): edit for ${canonicalBase.label}`}
								onclick={() => startVerify(canonicalBase)}
							>
								<VerificationIcon status={baseVer.status} class="h-3.5 w-3.5" />
							</button>
							<button
								type="button"
								class={`btn btn-square shrink-0 btn-ghost btn-xs ${
									isPreferredActive
										? 'text-primary-text'
										: 'opacity-60 hover:text-primary-text hover:opacity-100'
								}`}
								disabled={actionBusy || isPreferredActive}
								title={isPreferredActive ? 'Preferred preset' : 'Set base preset as preferred'}
								aria-label={isPreferredActive ? 'Preferred preset' : 'Set base preset as preferred'}
								onclick={() => handleTogglePreferred(canonicalBase)}
							>
								<LucidePin
									class="h-3.5 w-3.5 {isPreferredActive ? '[&_path]:fill-current' : ''}"
									aria-hidden="true"
								/>
							</button>
							<button
								type="button"
								aria-pressed={taggingKey === canonicalBase.key}
								class={`btn btn-square btn-ghost btn-xs ${
									taggingKey === canonicalBase.key
										? 'text-primary-text'
										: 'opacity-60 hover:opacity-100'
								}`}
								disabled={actionBusy || locked(canonicalBase)}
								title={locked(canonicalBase)
									? READ_ONLY_TITLE
									: taggingKey === canonicalBase.key
										? 'Done editing tags'
										: 'Edit tags'}
								aria-label={`Edit tags for ${canonicalBase.label}`}
								onclick={() => startTagging(canonicalBase)}
							>
								<LucideTag class="h-3.5 w-3.5" aria-hidden="true" />
							</button>
							<IconButton
								icon={LucidePenLine}
								label={`Edit ${canonicalBase.label}`}
								title={locked(canonicalBase) ? READ_ONLY_TITLE : 'Edit preset'}
								disabled={actionBusy || locked(canonicalBase)}
								quiet
								onclick={() => startEdit(canonicalBase)}
							/>
						</div>
					</div>
					{#if taggingKey === canonicalBase.key}
						<div class="flex items-start gap-1.5 border-t border-base-300/60 pt-1.5">
							<span class="flex h-7 shrink-0 items-center" title="Preset tags">
								<LucideTag class="h-3.5 w-3.5 opacity-55" aria-hidden="true" />
							</span>
							<div class="min-w-0 flex-1">
								<TagInput
									id="manage-preset-tags-base"
									bind:tags={taggingTags}
									bind:draft={taggingDraft}
									disabled={actionBusy}
									subtle
									autofocus
									placeholder="Add preset tags…"
									onchange={(next) => void queueSavePresetTags(canonicalBase, next)}
								/>
							</div>
						</div>
					{/if}
				{/if}
			</div>
		{/if}

		{#if savedPresets.length === 0}
			<div class="rounded-box border border-base-300/70 bg-base-200/40 p-3 text-center text-xs opacity-65">
				No saved presets yet. Use the Save button in the toolbar to create one.
			</div>
		{:else}
			<div class="space-y-1.5">
				{#each savedPresets as preset (preset.key)}
					{@const isPinned = studio.preferredKey === preset.key}
					{@const ver = getPresetVerification(preset)}
					{@const verLabel = getVerificationMeta(ver.status).label}
					<div
						class="space-y-2 rounded-box border border-base-300 bg-base-200/40 px-3 py-2"
						data-manage-preset-key={preset.key}
					>
						{#if editingKey === preset.key}
							<form
								class="space-y-2"
								onsubmit={(e) => {
									e.preventDefault();
									void submitEdit(preset);
								}}
							>
								<label class="block space-y-1">
									<span class="hint block font-medium">Preset Name</span>
									<input
										type="text"
										bind:value={editLabel}
										placeholder="Preset name"
										class="input-bordered input w-full bg-base-100 text-xs input-xs"
									/>
								</label>
								<label class="block space-y-1">
									<span class="hint block font-medium">Description</span>
									<textarea
										bind:value={editDescription}
										rows="2"
										placeholder="Optional short note shown on hover"
										class="textarea-bordered textarea w-full resize-none bg-base-100 text-xs leading-snug textarea-xs"
									></textarea>
								</label>
								<div class="flex justify-end gap-1.5">
									<button
										type="button"
										class="btn btn-ghost btn-xs"
										disabled={actionBusy}
										onclick={() => {
											editingKey = null;
										}}
									>
										Cancel
									</button>
									<button type="submit" class="btn btn-primary btn-xs" disabled={actionBusy}>
										Save
									</button>
								</div>
							</form>
						{:else if verifyingKey === preset.key}
							<form
								class="space-y-2"
								onsubmit={(e) => {
									e.preventDefault();
									void submitVerify(preset);
								}}
							>
								<div class="flex items-center gap-1.5">
									<span class="truncate text-xs font-semibold">{preset.label}</span>
									<Badge
										tone={preset.source === 'project'
											? PRESET_SOURCE_BADGES.project.tone
											: PRESET_SOURCE_BADGES.user.tone}
									>
										{preset.source === 'project' ? 'Project' : 'User'}
									</Badge>
								</div>
								<div class="grid grid-cols-4 gap-1.5">
									{#each VERIFICATION_STATUSES as opt (opt.value)}
										{@const active = verifyStatus === opt.value}
										<button
											type="button"
											aria-pressed={active}
											title={opt.hint}
											class="flex cursor-pointer items-center justify-center gap-1.5 rounded-field border px-2 py-1 text-left text-2xs focus-visible:outline-offset-1 focus-visible:outline-primary focus-visible:outline-solid {active
												? `${opt.selectedButtonClass} font-semibold`
												: 'border-base-300 bg-base-100 hover:border-base-content/30'}"
											onclick={() => {
												verifyStatus = opt.value;
											}}
										>
											<VerificationIcon status={opt.value} class="h-3.5 w-3.5 shrink-0" />
											<span class="truncate">{opt.label}</span>
										</button>
									{/each}
								</div>
								<textarea
									bind:value={verifyNote}
									rows="2"
									placeholder="Optional verification notes (material, measurements, tolerances, fit feedback...)"
									class="textarea-bordered textarea w-full resize-none bg-base-100 text-xs leading-snug textarea-xs"
								></textarea>
								<div class="flex justify-end gap-1.5">
									<button
										type="button"
										class="btn btn-ghost btn-xs"
										disabled={actionBusy}
										onclick={() => {
											verifyingKey = null;
										}}
									>
										Cancel
									</button>
									<button type="submit" class="btn btn-primary btn-xs" disabled={actionBusy}>
										Save
									</button>
								</div>
							</form>
						{:else}
							<div class="flex items-center justify-between gap-2">
								<div class="min-w-0">
									<div class="flex min-w-0 items-center gap-1.5">
										<span class="truncate text-xs font-medium">{preset.label}</span>
										<Badge
											tone={preset.source === 'project'
												? PRESET_SOURCE_BADGES.project.tone
												: PRESET_SOURCE_BADGES.user.tone}
										>
											{preset.source === 'project' ? 'Project' : 'User'}
										</Badge>
										{#if isPinned}
											<Badge tone="primary">Preferred</Badge>
										{/if}
									</div>
									{#if preset.error}
										<p class="hint hint--error break-words">{preset.error}</p>
									{/if}
									{#if preset.description}
										<p class="hint truncate">{preset.description}</p>
									{/if}
									{#if ver.note}
										<p class="hint truncate italic" title={ver.note}>
											{ver.note}
										</p>
									{/if}
									{@render restingTags(preset)}
								</div>

								<div class="flex shrink-0 items-center gap-0.5">
									{#if deletingKey === preset.key}
										<button
											type="button"
											class="btn btn-error btn-xs"
											disabled={actionBusy}
											onclick={() => handleConfirmDelete(preset)}
										>
											Delete
										</button>
										<button
											type="button"
											class="btn btn-ghost btn-xs"
											disabled={actionBusy}
											onclick={() => {
												deletingKey = null;
											}}
										>
											Cancel
										</button>
									{:else}
										<button
											type="button"
											class="btn btn-square btn-ghost btn-xs {ver.status === 'unverified'
											&& !ver.note
												? 'opacity-60 hover:opacity-100'
												: 'opacity-90 hover:opacity-100'}"
											disabled={actionBusy || locked(preset)}
											title={locked(preset)
												? `${formatVerificationTooltip(ver.status, ver.note)} — ${READ_ONLY_TITLE}`
												: formatVerificationTooltip(ver.status, ver.note)}
											aria-label={`Verification (${verLabel}): edit for ${preset.label}`}
											onclick={() => startVerify(preset)}
										>
											<VerificationIcon status={ver.status} class="h-3.5 w-3.5" />
										</button>

										<button
											type="button"
											class={`btn btn-square btn-ghost btn-xs ${
												isPinned
													? 'text-primary-text'
													: 'opacity-60 hover:text-primary-text hover:opacity-100'
											}`}
											disabled={actionBusy}
											title={isPinned
												? 'Preferred preset (click to reset to base)'
												: 'Set as preferred'}
											aria-label={isPinned
												? 'Preferred preset'
												: `Set ${preset.label} as preferred`}
											onclick={() => handleTogglePreferred(preset)}
										>
											<LucidePin
												class="h-3.5 w-3.5 {isPinned ? '[&_path]:fill-current' : ''}"
												aria-hidden="true"
											/>
										</button>

										<button
											type="button"
											aria-pressed={taggingKey === preset.key}
											class={`btn btn-square btn-ghost btn-xs ${
												taggingKey === preset.key
													? 'text-primary-text'
													: 'opacity-60 hover:opacity-100'
											}`}
											disabled={actionBusy || locked(preset)}
											title={locked(preset)
												? READ_ONLY_TITLE
												: taggingKey === preset.key
													? 'Done editing tags'
													: 'Edit tags'}
											aria-label={`Edit tags for ${preset.label}`}
											onclick={() => startTagging(preset)}
										>
											<LucideTag class="h-3.5 w-3.5" aria-hidden="true" />
										</button>

										<IconButton
											icon={LucidePenLine}
											label={`Edit ${preset.label}`}
											title={locked(preset) ? READ_ONLY_TITLE : 'Edit preset'}
											disabled={actionBusy || locked(preset)}
											quiet
											onclick={() => startEdit(preset)}
										/>

										<RowActionButton
											kind="delete"
											label={`Delete ${preset.label}`}
											title={locked(preset) ? READ_ONLY_TITLE : 'Delete preset'}
											disabled={actionBusy || locked(preset)}
											onclick={() => startDelete(preset)}
										/>
									{/if}
								</div>
							</div>
							{#if taggingKey === preset.key}
								<div class="flex items-start gap-1.5 border-t border-base-300/60 pt-1.5">
									<span class="flex h-7 shrink-0 items-center" title="Preset tags">
										<LucideTag class="h-3.5 w-3.5 opacity-55" aria-hidden="true" />
									</span>
									<div class="min-w-0 flex-1">
										<TagInput
											id={`manage-preset-tags-${preset.key}`}
											bind:tags={taggingTags}
											bind:draft={taggingDraft}
											disabled={actionBusy}
											subtle
											autofocus
											placeholder="Add preset tags…"
											onchange={(next) => void queueSavePresetTags(preset, next)}
										/>
									</div>
								</div>
							{/if}
						{/if}
					</div>
				{/each}
			</div>
		{/if}

		{#if manageError}
			<Alert variant="error">{manageError}</Alert>
		{/if}

		{#if manageSuccess}
			<Alert variant="success">{manageSuccess}</Alert>
		{/if}
	</div>
</DialogShell>
