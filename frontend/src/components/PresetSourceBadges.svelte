<script lang="ts">
	import { BASE_PRESET_KEY, describeUserLayerChanges } from '../lib/presetSelection';
	import { PRESET_SOURCE_BADGES } from '../lib/statusBadges';
	import type { Preset, PresetSummary } from '../lib/types';
	import Badge from './Badge.svelte';

	/**
	 * Where a preset comes from: Base, Library or User. A user preset over a library or base preset
	 * shows both, the one below first. `compact` is the preset picker's form, which leaves out
	 * Library when nothing sits over it: there it is the usual case.
	 */
	interface Props {
		preset: Pick<Preset | PresetSummary, 'key' | 'source' | 'user_layer'>;
		compact?: boolean;
		/** Leaves out the Base badge, where the base preset is marked some other way. */
		hideBase?: boolean;
	}

	let { preset, compact = false, hideBase = false }: Props = $props();

	const isBase = $derived(preset.key === BASE_PRESET_KEY);
	const layered = $derived(Boolean(preset.user_layer));
	const showBase = $derived(isBase && !hideBase);
	const showLibrary = $derived(preset.source === 'library' && (!compact || layered));
	const showUser = $derived(preset.source === 'user' || layered);
	const userTitle = $derived.by(() => {
		if (!layered) return 'Your personal preset';
		const below = isBase ? 'base' : 'library';
		// A preset's summary only says there are changes; the full preset says how many.
		const changes = typeof preset.user_layer === 'object' ? describeUserLayerChanges(preset.user_layer) : '';
		return changes
			? `Your customizations to this ${below} preset (${changes})`
			: `Your customizations to this ${below} preset`;
	});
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
