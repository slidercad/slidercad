<script lang="ts">
	import { pathBasename } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import PresetActionConfirm from './PresetActionConfirm.svelte';

	/** Confirms moving a preset of the user's own into the project, where the library keeps it. */
	let presetsFile = $derived(pathBasename(studio.activeModel?.presets_path ?? '') || 'presets.json');
</script>

<PresetActionConfirm
	action="move"
	title="Move to Project Preset"
	confirmLabel="Move to Project"
	busyLabel="Moving…"
	run={(preset) => studio.movePresetToProject(preset.key)}
>
	{#snippet children(preset)}
		Move <span class="font-semibold">{preset.label}</span> into the library's <code>{presetsFile}</code>? It keeps
		its name, values, tags and verification, and leaves the presets saved on this computer, so it goes wherever the
		library goes.
	{/snippet}
</PresetActionConfirm>
