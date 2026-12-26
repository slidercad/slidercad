<script lang="ts">
	import { untrack } from 'svelte';
	import { BASE_PRESET_KEY, isCustomBaseLabel } from '../lib/presetSelection';
	import { submitOnCtrlEnter } from '../lib/submitShortcut';
	import type { Preset } from '../lib/types';

	/** A preset's name and description, edited in place of its row in Manage Presets. */
	interface Props {
		preset: Preset;
		busy: boolean;
		onSave: (label: string, description: string) => void;
		onCancel: () => void;
	}

	let { preset, busy, onSave, onCancel }: Props = $props();

	// What is typed starts from the preset as it was when the form opened.
	const initial = untrack(() => preset);
	const isBase = initial.key === BASE_PRESET_KEY;
	// The base preset's stock name is left out, to show as the placeholder.
	let label = $state(isBase && !isCustomBaseLabel(initial.label) ? '' : initial.label);
	let description = $state(initial.description);
</script>

<form
	class="space-y-2"
	onsubmit={(e) => {
		e.preventDefault();
		onSave(label, description);
	}}
>
	<label class="block space-y-1">
		<span class="hint block font-medium">Preset Name</span>
		<input
			type="text"
			bind:value={label}
			placeholder={isBase ? 'Base' : 'Preset name'}
			class="input-bordered input w-full bg-base-100 text-xs input-xs"
		/>
	</label>
	<label class="block space-y-1">
		<span class="hint block font-medium">Description</span>
		<textarea
			bind:value={description}
			rows="2"
			onkeydown={submitOnCtrlEnter}
			placeholder="Optional short note shown on hover"
			class="textarea-bordered textarea w-full resize-none bg-base-100 text-xs leading-snug textarea-xs"
		></textarea>
	</label>
	<div class="flex justify-end gap-1.5">
		<button type="button" class="btn btn-ghost btn-xs" disabled={busy} onclick={onCancel}> Cancel </button>
		<button type="submit" class="btn btn-primary btn-xs" disabled={busy}> Save </button>
	</div>
</form>
