<script lang="ts">
	import { pathBasename } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import PresetActionConfirm from './PresetActionConfirm.svelte';

	/** Confirms deleting one preset, from the Explorer's preset menu. */
	let presetsFile = $derived(pathBasename(studio.activeModel?.presets_path ?? '') || 'presets.json');
</script>

<PresetActionConfirm
	action="delete"
	title="Delete Preset"
	confirmLabel="Delete"
	busyLabel="Deleting…"
	danger
	run={(preset) => studio.deletePreset(preset.key, preset.source)}
>
	{#snippet children(preset)}
		Delete <span class="font-semibold">{preset.label}</span>? It is removed from
		{#if preset.source === 'user'}
			the presets saved on this computer.
		{:else}
			the library's <code>{presetsFile}</code>{#if preset.user_layer}, along with your user preset's changes to it{/if}.
		{/if}
		This cannot be undone.
	{/snippet}
</PresetActionConfirm>
