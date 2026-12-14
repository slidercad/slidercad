<script lang="ts">
	import type { Snippet } from 'svelte';
	import { ICON_MIN_CONTRAST, TEXT_MIN_CONTRAST } from '../lib/contrast';
	import { measureElementContrast } from '../lib/contrastMeasure';
	import { afterPageSettles } from '../lib/pageSettled';
	import { measureGeneration, useThemeSampleReport } from '../lib/themeSampleReport.svelte';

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
	let measuredOnce = $state(false);

	const id = $props.id();

	// Measures once the colours have settled, and again whenever `remeasureThemeSamples` is called
	// (the dev page does after a hot reload): a ratio read before a style update would stay stale.
	$effect(() => {
		measureGeneration();
		const element = inner ? target?.firstElementChild : target;
		if (!element) return;
		let cancelled = false;
		const frame = requestAnimationFrame(async () => {
			await afterPageSettles();
			// A cancelled animation rejects `finished`; only its settling matters here.
			const settled = element
				.getAnimations({ subtree: true })
				.map((animation) => animation.finished.catch(() => {}));
			await Promise.all(settled);
			if (cancelled) return;
			ratio = measureElementContrast(element);
			measuredOnce = true;
			report?.record(id, { label, ratio, minimum });
		});
		return () => {
			cancelled = true;
			cancelAnimationFrame(frame);
			report?.forget(id);
		};
	});

	const unmeasured = $derived(measuredOnce && ratio === null);
	const acceptedReason = $derived(report?.acceptedReason(label));
	const belowTarget = $derived(ratio !== null && ratio < minimum);
	const failing = $derived(belowTarget && !acceptedReason);
</script>

<span class="theme-sample__measure">
	<span bind:this={target} class="{inner ? 'theme-sample__measured--inner' : ''} {className}">
		{@render children()}
	</span>
	{#if unmeasured}
		<span
			class="theme-sample__ratio theme-sample__ratio--fail"
			title="{label}: colour not readable, so not measured"
		>
			unmeasured
		</span>
	{:else if ratio !== null}
		<span
			class="theme-sample__ratio"
			class:theme-sample__ratio--fail={failing}
			class:theme-sample__ratio--accepted={belowTarget && acceptedReason}
			title={acceptedReason
				? `${label}: accepted below ${minimum}:1. ${acceptedReason}`
				: `${label}: needs ${minimum}:1`}
		>
			{ratio.toFixed(1)}{failing ? ' low' : acceptedReason && belowTarget ? ' accepted' : ''}
		</span>
	{/if}
</span>
