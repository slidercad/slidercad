<script lang="ts">
	import { BASE_PRESET_KEY } from '../lib/presetSelection';
	import { PRESET_SOURCE_BADGES } from '../lib/statusBadges';
	import type { Preset } from '../lib/types';
	import Badge from './Badge.svelte';

	/**
	 * Where a preset comes from: Base, Project or User, and User as well when a user preset
	 * changes a project or base preset on this device. `compact` is the preset picker's form:
	 * one small badge for what sets a preset apart, User before Base, and never Project.
	 */
	interface Props {
		preset: Pick<Preset, 'key' | 'source' | 'user_layer'>;
		compact?: boolean;
		/** Leaves out the Base badge, where the base preset is marked some other way. */
		hideBase?: boolean;
	}

	let { preset, compact = false, hideBase = false }: Props = $props();

	const isBase = $derived(preset.key === BASE_PRESET_KEY);
	const showBase = $derived(isBase && !hideBase && !(compact && preset.user_layer));
	const showProject = $derived(!compact && preset.source === 'project');
	const showUser = $derived(preset.source === 'user' || Boolean(preset.user_layer));
	const userTitle = $derived(
		preset.user_layer
			? `A user preset changes this ${isBase ? 'base' : 'project'} preset on this device`
			: 'Saved in your user settings on this device',
	);
	const size = $derived(compact ? 'compact' : 'xs');
</script>

{#if showBase}
	<Badge tone={PRESET_SOURCE_BADGES.base.tone} {size} title="Base defaults defined in the model's Python source file">
		{PRESET_SOURCE_BADGES.base.label}
	</Badge>
{/if}
{#if showProject}
	<Badge tone={PRESET_SOURCE_BADGES.project.tone} {size}>{PRESET_SOURCE_BADGES.project.label}</Badge>
{/if}
{#if showUser}
	<Badge tone={PRESET_SOURCE_BADGES.user.tone} {size} title={userTitle}>{PRESET_SOURCE_BADGES.user.label}</Badge>
{/if}
