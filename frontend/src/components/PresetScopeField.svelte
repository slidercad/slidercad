<script lang="ts">
	import type { PresetScope } from '../lib/studioState.svelte';

	/**
	 * Whose a preset is: the library's, or the user's own. Each dialog says what that means
	 * for it. When the library cannot take it, Library stays in view, unavailable, saying why.
	 */
	interface Props {
		scope: PresetScope;
		libraryHint: string;
		userHint: string;
		/** Why the library cannot take this save; empty when it can. */
		libraryBlocked?: string;
	}

	let { scope = $bindable(), libraryHint, userHint, libraryBlocked = '' }: Props = $props();

	const options = $derived([
		{ value: 'user' as const, label: 'User', hint: userHint, blocked: '' },
		{ value: 'library' as const, label: 'Library', hint: libraryBlocked || libraryHint, blocked: libraryBlocked },
	]);
</script>

<fieldset class="space-y-1.5">
	<legend class="text-xs font-semibold">Preset Type</legend>
	<div class="grid grid-cols-2 gap-2">
		{#each options as option (option.value)}
			<label
				class={`flex items-start gap-2 rounded-box border p-2.5 text-xs ${
					option.blocked
						? 'cursor-not-allowed border-base-300 bg-base-200/50 opacity-60'
						: scope === option.value
							? 'cursor-pointer border-primary bg-primary/5'
							: 'cursor-pointer border-base-300 bg-base-100 hover:border-base-content/25'
				}`}
			>
				<input
					type="radio"
					name="preset-scope"
					value={option.value}
					bind:group={scope}
					disabled={Boolean(option.blocked)}
					class="radio mt-0.5 radio-xs radio-primary"
				/>
				<span class="leading-tight">
					<span class="block font-medium">{option.label}</span>
					<span class="hint">{option.hint}</span>
				</span>
			</label>
		{/each}
	</div>
</fieldset>
