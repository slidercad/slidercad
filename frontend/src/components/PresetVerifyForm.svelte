<script lang="ts">
	import { untrack } from 'svelte';
	import { submitOnCtrlEnter } from '../lib/submitShortcut';
	import type { Preset, VerificationStatus } from '../lib/types';
	import { VERIFICATION_STATUSES, getPresetVerification } from '../lib/verification';
	import PresetSourceBadges from './PresetSourceBadges.svelte';
	import VerificationIcon from './VerificationIcon.svelte';

	/** A preset's verification status and notes, edited in place of its row in Manage Presets. */
	interface Props {
		preset: Preset;
		busy: boolean;
		onSave: (status: VerificationStatus, note: string) => void;
		onCancel: () => void;
	}

	let { preset, busy, onSave, onCancel }: Props = $props();

	// The choice starts from the preset as it was when the form opened.
	const initial = untrack(() => getPresetVerification(preset));
	let status = $state<VerificationStatus>(initial.status);
	let note = $state(initial.note);
</script>

<form
	class="space-y-2"
	onsubmit={(e) => {
		e.preventDefault();
		onSave(status, note);
	}}
>
	<div class="flex items-center gap-1.5">
		<span class="truncate text-xs font-semibold">{preset.label}</span>
		<PresetSourceBadges {preset} />
	</div>
	<div class="grid grid-cols-4 gap-1.5">
		{#each VERIFICATION_STATUSES as opt (opt.value)}
			{@const active = status === opt.value}
			<button
				type="button"
				aria-pressed={active}
				title={opt.hint}
				class="flex cursor-pointer items-center justify-center gap-1.5 rounded-field border px-2 py-1 text-left text-2xs focus-visible:outline-offset-1 focus-visible:outline-primary focus-visible:outline-solid {active
					? `${opt.selectedButtonClass} font-semibold`
					: 'border-base-300 bg-base-100 hover:border-base-content/30'}"
				onclick={() => {
					status = opt.value;
				}}
			>
				<VerificationIcon status={opt.value} class="h-3.5 w-3.5 shrink-0" />
				<span class="truncate">{opt.label}</span>
			</button>
		{/each}
	</div>
	<textarea
		bind:value={note}
		rows="2"
		onkeydown={submitOnCtrlEnter}
		placeholder="Optional verification notes (material, measurements, tolerances, fit feedback...)"
		class="textarea-bordered textarea w-full resize-none bg-base-100 text-xs leading-snug textarea-xs"></textarea>
	<div class="flex justify-end gap-1.5">
		<button type="button" class="btn btn-ghost btn-xs" disabled={busy} onclick={onCancel}> Cancel </button>
		<button type="submit" class="btn btn-primary btn-xs" disabled={busy}> Save </button>
	</div>
</form>
