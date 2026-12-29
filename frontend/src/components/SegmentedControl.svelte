<script lang="ts" generics="T extends string">
	import type { Snippet } from 'svelte';

	/** A choice of one from a few, as a row of joined segments with a line about the chosen one below. */
	interface Props {
		legend: string;
		/** Keeps the legend for screen readers only, where something else on screen already says it. */
		legendHidden?: boolean;
		options: { value: T; label: string }[];
		value: T;
		disabled?: boolean;
		/** Sets the labels in the monospace font, as for file extensions. */
		mono?: boolean;
		hint?: string;
		onselect: (value: T) => void;
		/** Anything more to say, under the hint. */
		children?: Snippet;
	}

	let {
		legend,
		legendHidden = false,
		options,
		value,
		disabled = false,
		mono = false,
		hint = '',
		onselect,
		children,
	}: Props = $props();

	const name = $props.id();
</script>

<fieldset class="min-w-0 space-y-1.5" {disabled}>
	<legend class={legendHidden ? 'sr-only' : 'text-xs font-semibold'}>{legend}</legend>
	<div class="segmented-control {mono ? 'segmented-control--mono' : ''}">
		{#each options as option (option.value)}
			<label class="segmented-control__option">
				<input
					type="radio"
					class="sr-only"
					{name}
					value={option.value}
					checked={value === option.value}
					onchange={() => onselect(option.value)}
				/>
				{option.label}
			</label>
		{/each}
	</div>
	{#if hint}
		<p class="hint">{hint}</p>
	{/if}
	{@render children?.()}
</fieldset>
