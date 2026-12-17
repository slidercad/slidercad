<script lang="ts">
	import { pathBasename } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import PresetActionConfirm from './PresetActionConfirm.svelte';

	/** Confirms moving a preset of the user's own into the library, where the library keeps it. */
	let presetsFile = $derived(pathBasename(studio.activeModel?.presets_path ?? '') || 'presets.json');
</script>

<PresetActionConfirm
	action="move"
	title="Move to Library Preset"
	confirmLabel="Move to Library"
	busyLabel="Moving…"
	run={(preset) => studio.movePresetToLibrary(preset.key)}
>
	{#snippet children(preset)}
		Move <span class="font-semibold">{preset.label}</span> into the library's <code>{presetsFile}</code>? It becomes
		one of the library's presets, keeping its name, values, tags and verification.
	{/snippet}
</PresetActionConfirm>
