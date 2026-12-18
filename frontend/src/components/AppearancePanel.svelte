<script lang="ts">
	import type { AccentRole } from '../lib/accentColors';
	import { themeAccentDefaults } from '../lib/accentColorsDom';
	import { studio } from '../lib/studioState.svelte';
	import { THEME_OPTIONS } from '../lib/themes';
	import type { SectionStyle } from '../lib/types';
	import ColorField from './ColorField.svelte';
	import FormField from './FormField.svelte';

	/** Settings → Appearance. Each choice applies at once and is saved through `onSave`. */
	let { onSave }: { onSave: (saving: Promise<void>) => void } = $props();

	const SECTION_STYLES: { id: SectionStyle; label: string }[] = [
		{ id: 'full-width', label: 'Full Width' },
		{ id: 'cards', label: 'Cards' },
	];

	const COLORS: { role: AccentRole; label: string }[] = [
		{ role: 'primary', label: 'Primary' },
		{ role: 'secondary', label: 'Secondary' },
		{ role: 'accent', label: 'Accent' },
	];

	let defaults = $derived(themeAccentDefaults(studio.theme));
</script>

<div class="space-y-3">
	<FormField label="Theme" for="settings-theme" inline>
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

	<FormField label="Section Style" for="settings-section-style" inline>
		<select
			id="settings-section-style"
			value={studio.sectionStyle}
			onchange={(e) => onSave(studio.setSectionStyle(e.currentTarget.value as SectionStyle))}
			class="select-bordered select w-full text-xs select-sm"
		>
			{#each SECTION_STYLES as option (option.id)}
				<option value={option.id}>{option.label}</option>
			{/each}
		</select>
	</FormField>
</div>

<section class="space-y-3" aria-labelledby="settings-colors-title">
	<div>
		<h3 id="settings-colors-title" class="text-xs font-semibold">Theme Colors</h3>
		<p class="hint">Customize colors for the currently selected theme</p>
	</div>
	{#each COLORS as { role, label } (role)}
		<ColorField
			id="settings-color-{role}"
			{label}
			value={studio.accentColors[role] ?? defaults[role]}
			changed={studio.accentColors[role] !== undefined}
			onPreview={(hex) => studio.previewAccentColor(role, hex)}
			onChange={(hex) => onSave(studio.setAccentColor(role, hex))}
			onReset={() => onSave(studio.setAccentColor(role, null))}
		/>
	{/each}
</section>
