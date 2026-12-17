<script lang="ts">
	import type { PresetScope } from '../lib/studioState.svelte';

	/**
	 * Where a preset is saved: the project folder, or this device. Each dialog says what that means
	 * for it. When the project cannot take it, Project stays in view, unavailable, saying why.
	 */
	interface Props {
		scope: PresetScope;
		projectHint: string;
		userHint: string;
		/** Why the project cannot take this save; empty when it can. */
		projectBlocked?: string;
	}

	let { scope = $bindable(), projectHint, userHint, projectBlocked = '' }: Props = $props();

	const options = $derived([
		{ value: 'user' as const, label: 'User', hint: userHint, blocked: '' },
		{ value: 'project' as const, label: 'Project', hint: projectBlocked || projectHint, blocked: projectBlocked },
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
