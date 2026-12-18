<script lang="ts">
	import type { AccentRole } from '../lib/accentColors';
	import { themeAccentDefaults } from '../lib/accentColorsDom';
	import { studio } from '../lib/studioState.svelte';
	import { THEME_OPTIONS } from '../lib/themes';
	import type { ParameterStyle } from '../lib/types';
	import ColorField from './ColorField.svelte';
	import FormField from './FormField.svelte';

	/** Settings → Appearance. Each choice applies at once and is saved through `onSave`. */
	let { onSave }: { onSave: (saving: Promise<void>) => void } = $props();

	const PARAMETER_STYLES: { id: ParameterStyle; label: string }[] = [
		{ id: 'sections', label: 'Sections (full width)' },
		{ id: 'cards', label: 'Cards (rounded boxes)' },
	];

	const COLORS: { role: AccentRole; label: string; help: string }[] = [
		{ role: 'primary', label: 'Primary', help: 'Sliders, switches, main buttons and the selected model.' },
		{ role: 'secondary', label: 'Secondary', help: 'The open tab, components and library presets.' },
		{ role: 'accent', label: 'Accent', help: 'Specs and base presets.' },
	];

	let themeLabel = $derived(THEME_OPTIONS.find((option) => option.id === studio.theme)?.label ?? studio.theme);
	let defaults = $derived(themeAccentDefaults(studio.theme));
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

<section class="space-y-3" aria-labelledby="settings-colors-title">
	<div>
		<h3 id="settings-colors-title" class="text-xs font-semibold">{themeLabel} Theme Colors</h3>
		<p class="hint">Each theme keeps its own. Text in these colors is shaded as needed to stay readable.</p>
	</div>
	<div class="space-y-4">
		{#each COLORS as { role, label, help } (role)}
			<ColorField
				id="settings-color-{role}"
				{label}
				{help}
				value={studio.accentColors[role] ?? defaults[role]}
				changed={studio.accentColors[role] !== undefined}
				onPreview={(hex) => studio.previewAccentColor(role, hex)}
				onChange={(hex) => onSave(studio.setAccentColor(role, hex))}
				onReset={() => onSave(studio.setAccentColor(role, null))}
			/>
		{/each}
	</div>
</section>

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
