<script lang="ts">
	import type { ComparisonMode } from '../lib/comparison';
	import { comparison } from '../lib/comparisonState.svelte';
	import { studio } from '../lib/studioState.svelte';
	import LucideTriangleAlert from '~icons/lucide/triangle-alert';
	import FoldedText from './FoldedText.svelte';
	import IconButton from './IconButton.svelte';
	import XIcon from './XIcon.svelte';

	/** Says over the top of the 3D view that the open model is compared with the last commit, and picks what of both it shows. */

	const MODES: { mode: ComparisonMode; label: string; title: string }[] = [
		{ mode: 'before', label: 'Before', title: 'Only the shape in the last commit' },
		{ mode: 'both', label: 'Both', title: 'The shape now, with the one in the last commit see-through over it' },
		{ mode: 'now', label: 'Now', title: 'Only the shape now' },
	];

	let { commit, failure } = $derived(comparison);
	/** Nothing is drawn of a model that does not build, so there is nothing to put the last commit beside. */
	let nothingNow = $derived(!studio.hasMesh && (studio.buildFailed || studio.modelFailure !== null));
	/** What is on screen is of two different builds while either is on its way. */
	let same = $derived(comparison.sameShape && !comparison.busy && !failure && !studio.rendering && studio.hasMesh);
</script>

{#if comparison.modelId}
	<section class="comparison-banner" aria-label="Comparison with the last commit">
		<div class="comparison-banner__row">
			<span class="comparison-banner__title">
				Compared with the last commit
				{#if commit}
					<code class="path-text" title={commit.subject}>{commit.short_sha}</code>
				{/if}
			</span>
			<div class="comparison-banner__modes" role="group" aria-label="Show">
				{#each MODES as { mode, label, title } (mode)}
					<button
						type="button"
						class="viewport-overlay__button viewport-overlay__button--choice"
						aria-pressed={comparison.mode === mode}
						{title}
						disabled={!comparison.hasShape || !studio.hasMesh}
						onclick={() => comparison.setMode(mode)}
					>
						{label}
					</button>
				{/each}
			</div>
			<IconButton label="Close the comparison" onclick={() => comparison.close()}>
				<XIcon />
			</IconButton>
		</div>
		<div class="comparison-banner__state" role="status">
			{#if failure}
				<p class="comparison-banner__failure">
					<LucideTriangleAlert class="comparison-banner__icon" aria-hidden="true" />
					<span>{failure.summary ?? failure.error}</span>
				</p>
			{:else if nothingNow}
				<span>The model does not build as it is now, so there is nothing to compare.</span>
			{:else if comparison.busy}
				<span class="loading loading-xs loading-spinner" aria-hidden="true"></span>
				<span>{commit ? "Building the last commit's version…" : 'Getting the last commit ready…'}</span>
			{:else if same}
				<span>The shape is the same as in the last commit.</span>
			{/if}
		</div>
		{#if failure?.summary}
			<FoldedText label="Show error" text={failure.error} class="max-h-40" />
		{/if}
		{#if failure?.traceback}
			<FoldedText label="Show Python traceback" text={failure.traceback} class="max-h-40" />
		{/if}
		{#if failure?.output}
			<FoldedText label="Show build output" text={failure.output} class="max-h-40" />
		{/if}
	</section>
{/if}
