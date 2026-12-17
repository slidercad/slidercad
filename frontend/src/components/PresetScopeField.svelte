<script lang="ts">
	import type { PresetScope } from '../lib/studioState.svelte';

	/** Where a preset is saved: the project folder, or this device. Each dialog says what that means for it. */
	interface Props {
		scope: PresetScope;
		projectHint: string;
		userHint: string;
	}

	let { scope = $bindable(), projectHint, userHint }: Props = $props();

	const options = $derived([
		{ value: 'user' as const, label: 'User', hint: userHint },
		{ value: 'project' as const, label: 'Project', hint: projectHint },
	]);
</script>

<fieldset class="space-y-1.5">
	<legend class="text-xs font-semibold">Preset Type</legend>
	<div class="grid grid-cols-2 gap-2">
		{#each options as option (option.value)}
			<label
				class={`flex cursor-pointer items-start gap-2 rounded-box border p-2.5 text-xs ${
					scope === option.value
						? 'border-primary bg-primary/5'
						: 'border-base-300 bg-base-100 hover:border-base-content/25'
				}`}
			>
				<input
					type="radio"
					name="preset-scope"
					value={option.value}
					bind:group={scope}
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
