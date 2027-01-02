<script lang="ts">
	import { dropdownMenu } from '../lib/dropdownMenu';
	import { iconButtonClass } from '../lib/iconButton';
	import { studio } from '../lib/studioState.svelte';
	import { formatVerificationTooltip, getPresetVerification } from '../lib/verification';
	import MenuItem from './MenuItem.svelte';
	import NoticeDot from './NoticeDot.svelte';
	import PresetPicker from './PresetPicker.svelte';
	import VerificationIcon from './VerificationIcon.svelte';
	import LucideCopyPlus from '~icons/lucide/copy-plus';
	import LucideDiff from '~icons/lucide/diff';
	import LucideEllipsis from '~icons/lucide/ellipsis';
	import LucideRedo2 from '~icons/lucide/redo-2';
	import LucideRotateCcw from '~icons/lucide/rotate-ccw';
	import LucideSave from '~icons/lucide/save';
	import LucideSlidersHorizontal from '~icons/lucide/sliders-horizontal';
	import LucideUndo2 from '~icons/lucide/undo-2';

	const selectedPreset = $derived(studio.selectedPreset);
	const current = $derived(getPresetVerification(selectedPreset));
	const modified = $derived(studio.paramsModified);
	const hasNoteOnly = $derived(current.status === 'unverified' && current.note !== '');

	const statusTooltip = $derived.by(() => {
		if (!selectedPreset) return 'Verification status';
		return formatVerificationTooltip(current.status, current.note, modified);
	});
</script>

<div class="min-w-0 space-y-1">
	<div class="flex flex-wrap items-center justify-between gap-x-2">
		<span class="hint font-medium select-none">Preset</span>
		<div class="flex flex-wrap items-center justify-end gap-0.5">
			<button
				type="button"
				class="btn btn-square h-6 min-h-6 w-6 shrink-0 btn-ghost opacity-75 btn-xs hover:opacity-100"
				aria-label="Undo parameter change"
				title="Undo (Ctrl+Z)"
				disabled={!studio.canUndo}
				onclick={() => studio.undoParams()}
			>
				<LucideUndo2 class="h-3.5 w-3.5" aria-hidden="true" />
			</button>

			<button
				type="button"
				class="btn btn-square h-6 min-h-6 w-6 shrink-0 btn-ghost opacity-75 btn-xs hover:opacity-100"
				aria-label="Redo parameter change"
				title="Redo (Ctrl+Shift+Z)"
				disabled={!studio.canRedo}
				onclick={() => studio.redoParams()}
			>
				<LucideRedo2 class="h-3.5 w-3.5" aria-hidden="true" />
			</button>

			<button
				type="button"
				class="btn btn-square h-6 min-h-6 w-6 shrink-0 btn-ghost opacity-75 btn-xs hover:opacity-100"
				aria-label={selectedPreset
					? `Reset parameters to ${selectedPreset.label}`
					: 'Reset parameters to selected preset'}
				title={selectedPreset
					? `Reset parameters to "${selectedPreset.label}"`
					: 'Reset parameters to selected preset'}
				onclick={() => studio.resetParams()}
			>
				<LucideRotateCcw class="h-3.5 w-3.5" aria-hidden="true" />
			</button>

			<button
				type="button"
				class="btn btn-square h-6 min-h-6 w-6 shrink-0 btn-ghost opacity-75 btn-xs hover:opacity-100"
				aria-label="Update preset"
				title={modified ? 'Update Preset (Ctrl+S)' : 'Update Preset (no changes to save)'}
				disabled={!modified || studio.modelLoading || studio.savingPreset}
				onclick={() => void studio.saveSelectedPreset()}
			>
				<LucideSave class="h-3.5 w-3.5" aria-hidden="true" />
			</button>

			<button
				type="button"
				class="btn btn-square h-6 min-h-6 w-6 shrink-0 btn-ghost opacity-75 btn-xs hover:opacity-100"
				aria-label="Create preset"
				title="Create Preset… (Ctrl+Shift+S)"
				disabled={studio.modelLoading}
				onclick={() => {
					studio.createPresetModalOpen = true;
				}}
			>
				<LucideCopyPlus class="h-3.5 w-3.5" aria-hidden="true" />
			</button>

			<div class="dropdown dropdown-end" {@attach dropdownMenu}>
				<div
					tabindex="0"
					role="button"
					class="{iconButtonClass()} opacity-75 hover:opacity-100"
					aria-label="More preset actions"
					title="More preset actions"
				>
					<LucideEllipsis aria-hidden="true" />
				</div>
				<ul class="menu-list dropdown-content w-48">
					<li>
						<MenuItem
							icon={LucideDiff}
							label="Compare with preset…"
							disabled={!studio.activeModelReady}
							onclick={() => (studio.comparePresetModalOpen = true)}
						/>
					</li>
					<li>
						<MenuItem
							label="Verification status…"
							title={statusTooltip}
							disabled={!selectedPreset}
							onclick={() => {
								studio.presetDetailsModalOpen = true;
							}}
						>
							{#snippet leading()}
								<VerificationIcon status={current.status} class="menu-list__icon" />
							{/snippet}
							{#snippet trailing()}
								{#if hasNoteOnly}
									<NoticeDot placement="inline" tone="info" />
								{/if}
							{/snippet}
						</MenuItem>
					</li>
					<li>
						<MenuItem
							icon={LucideSlidersHorizontal}
							label="Manage presets…"
							onclick={() => {
								studio.managePresetsModalOpen = true;
							}}
						/>
					</li>
				</ul>
			</div>
		</div>
	</div>

	<PresetPicker
		presets={studio.presets}
		selectedKey={studio.selectedPresetKey}
		preferredKey={studio.preferredKey}
		modified={studio.paramsModified}
		shortcutHint={studio.os === 'darwin'
			? 'Previous or next preset (⌥↑ or ⌥↓)'
			: 'Previous or next preset (Alt+Up or Alt+Down)'}
		onSelect={(key) => studio.selectPreset(key)}
	/>
	{#if selectedPreset?.error}
		<p class="hint hint--error break-words">{selectedPreset.error}</p>
	{/if}
</div>
