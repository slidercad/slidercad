<script lang="ts">
	import { presetChanges, BASE_PRESET_KEY } from '../lib/presetSelection';
	import { PRESET_SOURCE_BADGES } from '../lib/statusBadges';
	import type { Preset, PresetSummary } from '../lib/types';
	import Badge from './Badge.svelte';

	/**
	 * Where a preset comes from: Base, Library or User. A user preset over a library or base preset
	 * shows both, the one below first. `compact` is the preset picker's form, which leaves out
	 * Library when nothing sits over it: there it is the usual case.
	 */
	interface Props {
		preset: Pick<Preset | PresetSummary, 'key' | 'source' | 'user_layer' | 'variable_overrides'>;
		compact?: boolean;
		/** Leaves out the Base badge, where the base preset is marked some other way. */
		hideBase?: boolean;
	}

	let { preset, compact = false, hideBase = false }: Props = $props();

	const isBase = $derived(preset.key === BASE_PRESET_KEY);
	const changes = $derived(presetChanges(preset));
	const showBase = $derived(isBase && !hideBase);
	const showLibrary = $derived(preset.source === 'library' && (!compact || changes.changed));
	const showUser = $derived(preset.source === 'user' || changes.changed);
	const userTitle = $derived(changes.changed ? changes.title : 'User preset');
	const size = $derived(compact ? 'compact' : 'xs');
</script>

{#if showBase}
	<Badge tone={PRESET_SOURCE_BADGES.base.tone} {size} title="Base defaults defined in the model's Python source file">
		{PRESET_SOURCE_BADGES.base.label}
	</Badge>
{/if}
{#if showLibrary}
	<Badge tone={PRESET_SOURCE_BADGES.library.tone} {size} title="One of the library's presets">
		{PRESET_SOURCE_BADGES.library.label}
	</Badge>
{/if}
{#if showUser}
	<Badge tone={PRESET_SOURCE_BADGES.user.tone} {size} title={userTitle}>{PRESET_SOURCE_BADGES.user.label}</Badge>
{/if}
