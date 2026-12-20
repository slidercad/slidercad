<script lang="ts">
	import { untrack } from 'svelte';
	import { pathBasename } from '../lib/paths';
	import { studio, type PresetScope } from '../lib/studioState.svelte';
	import { getPresetVerification } from '../lib/verification';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import PresetScopeField from './PresetScopeField.svelte';
	import PresetSourceBadges from './PresetSourceBadges.svelte';

	/**
	 * Save (Ctrl+S) on a library or base preset: says where the update goes, the library or the
	 * user's customizations over it, and offers to create a new preset instead.
	 */
	const formId = $props.id();

	let scope = $state<PresetScope>('user');
	let sparseOnly = $state(true);
	let advancedOpen = $state(false);
	let saving = $state(false);
	let formError = $state('');

	const preset = $derived(studio.selectedPreset);
	const libraryBlocked = $derived(studio.libraryUpdateBlocked(preset));
	const scriptFile = $derived(pathBasename(studio.activeModel?.rel_path ?? ''));
	const resetsVerification = $derived(getPresetVerification(preset).status !== 'unverified');

	const submitLabel = $derived(scope === 'library' ? 'Update Library Preset' : 'Update User Preset');
	const canChooseSparse = $derived(!studio.activeModelIsSpec || (scope === 'user' && preset?.source === 'library'));

	let isOpen = $derived(studio.updatePresetModalOpen && Boolean(studio.activeModel && preset));

	$effect(() => {
		if (studio.updatePresetModalOpen && (!studio.activeModel || !preset) && !saving) {
			studio.updatePresetModalOpen = false;
		}
	});

	let wasOpen = false;
	$effect(() => {
		if (isOpen && !wasOpen) {
			wasOpen = true;
			untrack(() => {
				formError = '';
				sparseOnly = true;
				advancedOpen = false;
				// Customizations the user already keeps stay theirs unless they pick otherwise.
				const preferLibrary = studio.config.preset_save_scope === 'library' && !preset?.user_layer;
				scope = !libraryBlocked && preferLibrary ? 'library' : 'user';
			});
		} else if (!isOpen && wasOpen) {
			wasOpen = false;
		}
	});

	function closeModal() {
		if (saving) return;
		studio.updatePresetModalOpen = false;
	}

	function createInstead() {
		studio.updatePresetModalOpen = false;
		studio.createPresetModalOpen = true;
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!preset) return;
		saving = true;
		formError = '';
		try {
			await studio.updatePreset(preset.key, scope, !sparseOnly);
			studio.status = {
				kind: 'message',
				message: `Updated ${scope === 'library' ? 'library' : 'user'} preset "${preset.label}"`,
			};
			saving = false;
			closeModal();
		} catch (err) {
			formError = err instanceof Error ? err.message : String(err);
		} finally {
			saving = false;
		}
	}
</script>

<DialogShell
	open={isOpen}
	title="Update Preset"
	subtitle={studio.activeModel?.name ?? ''}
	busy={saving}
	width="w-[32rem]"
	draggable
	onclose={closeModal}
>
	{#if preset}
		<form id={formId} class="space-y-3" aria-label="Update Preset" onsubmit={handleSubmit} novalidate>
			<div class="space-y-1.5 rounded-box border border-base-300 bg-base-200/50 px-3 py-2.5">
				<div class="flex flex-wrap items-center gap-1.5">
					<span class="text-xs font-semibold">{preset.label}</span>
					<PresetSourceBadges {preset} />
				</div>
				<p class="hint">Saves the current values into this preset, keeping its name, description, and tags.</p>
			</div>

			<PresetScopeField
				bind:scope
				{libraryBlocked}
				userHint="Saves your personal customizations."
				libraryHint="Updates the library's preset."
			/>

			{#if scope === 'library'}
				<Alert variant="warning" title="Overwrites library preset">
					<p>
						Updates the library's own preset{#if preset.user_layer}, taking in your customizations to it{/if}.
						{#if resetsVerification}
							Its verification status will reset to <strong>Unverified</strong> (any note is preserved).
						{/if}
					</p>
				</Alert>
				{#if studio.userComponentPresetWarnings.length > 0}
					<Alert variant="warning" title="Local preset referenced">
						{#each studio.userComponentPresetWarnings as msg (msg)}
							<p>{msg}</p>
						{/each}
					</Alert>
				{/if}
			{:else if resetsVerification}
				<p class="hint">Its verification status will reset to Unverified (any note is preserved).</p>
			{/if}

			{#if canChooseSparse || studio.canUpdateSource}
				<details bind:open={advancedOpen}>
					<summary class="cursor-pointer py-1 text-xs opacity-75 select-none hover:opacity-100">
						Advanced
					</summary>
					<div class="mt-2 space-y-2.5 rounded-box border border-base-300 bg-base-200/60 p-2.5">
						{#if canChooseSparse}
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
										Uncheck to save every setting, so later changes to the {scope === 'user'
											? 'preset below'
											: 'model'} no longer reach this preset.
									</span>
								</span>
							</label>
						{/if}
						{#if studio.canUpdateSource}
							<div class="flex items-center justify-between gap-3 border-t border-base-300/70 pt-2.5">
								<div class="min-w-0 leading-tight">
									<span class="block text-xs font-medium">Update source file</span>
									<span class="hint">
										Write current values back to <code class="font-mono">{scriptFile}</code> defaults.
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
					</div>
				</details>
			{/if}

			{#if formError}
				<Alert variant="error">{formError}</Alert>
			{/if}
		</form>
	{/if}

	{#snippet footer()}
		<div class="flex items-center justify-between gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={saving} onclick={createInstead}>
				Create New Preset…
			</button>
			<div class="flex items-center gap-2">
				<button type="button" class="btn btn-ghost btn-sm" disabled={saving} onclick={closeModal}>
					Cancel
				</button>
				<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={saving}>
					{#if saving}
						<span class="loading loading-xs loading-spinner"></span>
					{:else}
						{submitLabel}
					{/if}
				</button>
			</div>
		</div>
	{/snippet}
</DialogShell>
