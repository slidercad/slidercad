<script lang="ts">
	import { onMount, type Snippet } from 'svelte';
	import { ICON_MIN_CONTRAST, TEXT_MIN_CONTRAST } from '../lib/contrast';
	import { measureElementContrast } from '../lib/contrastMeasure';
	import { useThemeSampleReport } from '../lib/themeSampleReport.svelte';

	/**
	 * A coloured sample with its measured contrast ratio beside it, computed from the colours the
	 * browser actually rendered. Anything under the target for its kind is marked. Used by the
	 * theme gallery, so keep it free of app state.
	 */
	interface Props {
		/** `text` needs 4.5:1, `icon` 3:1. */
		kind?: 'text' | 'icon';
		/** Classes for the measured element. */
		class?: string;
		/** Measure the first child element instead (a button or alert that carries its own colours). */
		inner?: boolean;
		/** Names the sample in the summary of failures. */
		label: string;
		children: Snippet;
	}

	let { kind = 'text', class: className = '', inner = false, label, children }: Props = $props();

	const minimum = $derived(kind === 'icon' ? ICON_MIN_CONTRAST : TEXT_MIN_CONTRAST);
	const report = useThemeSampleReport();

	let target: HTMLElement | undefined = $state();
	let ratio = $state<number | null>(null);

	onMount(() => {
		const element = inner ? target?.firstElementChild : target;
		if (!element) return;
		ratio = measureElementContrast(element);
		report?.record({ label, ratio, minimum });
	});

	const failing = $derived(ratio !== null && ratio < minimum);
</script>

<span class="theme-sample__measure">
	<span bind:this={target} class="{inner ? 'theme-sample__measured--inner' : ''} {className}">
		{@render children()}
	</span>
	{#if ratio !== null}
		<span class="theme-sample__ratio" class:theme-sample__ratio--fail={failing} title="{label}: needs {minimum}:1">
			{ratio.toFixed(1)}{failing ? ' low' : ''}
		</span>
	{/if}
</span>
