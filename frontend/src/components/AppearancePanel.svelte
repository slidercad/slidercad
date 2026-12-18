<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import { THEME_OPTIONS } from '../lib/themes';
	import type { ParameterStyle } from '../lib/types';
	import FormField from './FormField.svelte';

	/** Settings → Appearance. Each choice applies at once and is saved through `onSave`. */
	let { onSave }: { onSave: (saving: Promise<void>) => void } = $props();

	const PARAMETER_STYLES: { id: ParameterStyle; label: string }[] = [
		{ id: 'sections', label: 'Sections (full width)' },
		{ id: 'cards', label: 'Cards (rounded boxes)' },
	];
</script>

<FormField label="Theme" for="settings-theme">
	<select
		id="settings-theme"
		value={studio.theme}
		onchange={(e) => onSave(studio.setTheme(e.currentTarget.value))}
		class="select-bordered select w-full text-xs select-sm"
	>
		{#each THEME_OPTIONS as option (option.id)}
			<option value={option.id}>{option.label}</option>
		{/each}
	</select>
</FormField>

<FormField label="Parameter Groups" for="settings-parameter-style">
	{#snippet help()}Sections use less space and keep each group's name in view as you scroll.{/snippet}
	<select
		id="settings-parameter-style"
		value={studio.parameterStyle}
		onchange={(e) => onSave(studio.setParameterStyle(e.currentTarget.value as ParameterStyle))}
		class="select-bordered select w-full text-xs select-sm"
	>
		{#each PARAMETER_STYLES as option (option.id)}
			<option value={option.id}>{option.label}</option>
		{/each}
	</select>
</FormField>
