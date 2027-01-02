<script lang="ts">
	import { revertPresetDiff } from '../lib/paramDiff';
	import { pathBasename } from '../lib/paths';
	import { BASE_PRESET_KEY, describeUserLayerChanges } from '../lib/presetSelection';
	import { studio } from '../lib/studioState.svelte';
	import ParamDiffTable from './ParamDiffTable.svelte';
	import PresetActionConfirm from './PresetActionConfirm.svelte';

	/** Confirms dropping a user preset's changes to a library or base preset. */
	let scriptFile = $derived(pathBasename(studio.activeModel?.rel_path ?? ''));
</script>

<PresetActionConfirm
	action="revert"
	title="Revert to Library Preset"
	confirmLabel="Revert"
	busyLabel="Reverting…"
	width="w-[32rem]"
	danger
	run={(preset) => studio.revertPreset(preset.key)}
>
	{#snippet children(preset)}
		Remove user modifications to <span class="font-semibold">{preset.label}</span>
		({describeUserLayerChanges(preset.user_layer)})?
		{#if preset.key === BASE_PRESET_KEY}
			It goes back to the defaults in <code>{scriptFile}</code>.
		{:else}
			It goes back to the library preset's values.
		{/if}
		This cannot be undone.
	{/snippet}
	{#snippet extra(preset)}
		{@const rows = revertPresetDiff(
			preset,
			studio.defaults,
			studio.fields,
			studio.components,
			studio.variables.byName,
		)}
		{#if rows.length > 0}
			<ParamDiffTable {rows} />
		{/if}
	{/snippet}
</PresetActionConfirm>
