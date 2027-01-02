<script lang="ts">
	import { onOpen } from '../lib/onOpen.svelte';
	import { findUserComponentPresetWarnings } from '../lib/params';
	import { pathBasename } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import LibraryVariableOptions from './LibraryVariableOptions.svelte';
	import PresetActionConfirm from './PresetActionConfirm.svelte';

	let add = $state<string[]>([]);
	onOpen(
		() => studio.presetForAction('move') !== null,
		() => {
			add = [];
		},
	);

	/** Confirms moving a preset of the user's own into the library, where the library keeps it. */
	let presetsFile = $derived(pathBasename(studio.activeModel?.presets_path ?? '') || 'presets.json');
</script>

<PresetActionConfirm
	action="move"
	title="Move to Library Preset"
	confirmLabel="Move to Library"
	busyLabel="Moving…"
	run={(preset) => studio.movePresetToLibrary(preset.key, add)}
>
	{#snippet children(preset)}
		Move <span class="font-semibold">{preset.label}</span> into the library's <code>{presetsFile}</code>? It becomes
		one of the library's presets, keeping its name, values, tags and verification.
	{/snippet}
	{#snippet extra(preset)}
		<LibraryVariableOptions links={preset.resolved_links ?? {}} bind:add />
		{@const warnings = findUserComponentPresetWarnings(
			studio.fields,
			studio.components,
			preset.component_presets ?? {},
		)}
		{#if warnings.length > 0}
			<Alert variant="warning" title="Local preset referenced">
				{#each warnings as msg (msg)}
					<p>{msg}</p>
				{/each}
			</Alert>
		{/if}
	{/snippet}
</PresetActionConfirm>
