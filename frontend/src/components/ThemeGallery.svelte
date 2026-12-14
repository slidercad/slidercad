<script lang="ts">
	import { THEME_OPTIONS } from '../lib/themes';
	import ThemeSample from './ThemeSample.svelte';

	/** Every shipped theme side by side, or one at a time. */
	let focused = $state<string | null>(null);
	const shown = $derived(focused ? THEME_OPTIONS.filter((option) => option.id === focused) : THEME_OPTIONS);
</script>

<div class="theme-gallery">
	<div class="theme-gallery__toolbar">
		<span class="hint">Show</span>
		<button
			type="button"
			class="btn btn-xs {focused === null ? 'btn-primary' : 'btn-ghost'}"
			onclick={() => (focused = null)}
		>
			All
		</button>
		{#each THEME_OPTIONS as option (option.id)}
			<button
				type="button"
				class="btn btn-xs {focused === option.id ? 'btn-primary' : 'btn-ghost'}"
				onclick={() => (focused = option.id)}
			>
				{option.label}
			</button>
		{/each}
	</div>
	<div class="theme-gallery__columns">
		{#each shown as option (option.id)}
			<div class="theme-gallery__column">
				<ThemeSample theme={option.id} label={option.label} />
			</div>
		{/each}
	</div>
</div>
