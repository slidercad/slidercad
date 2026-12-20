<script lang="ts">
	import { modelOwnFolderPath, modelReadmeDir } from '../lib/readmeLinks';
	import { scrollOffset } from '../lib/scrollOffset';
	import { studio } from '../lib/studioState.svelte';
	import type { ModelInfo } from '../lib/types';
	import IconButton from './IconButton.svelte';
	import ReadmeMissing from './ReadmeMissing.svelte';
	import ReadmeView from './ReadmeView.svelte';
	import ToolbarButton from './ToolbarButton.svelte';
	import XIcon from './XIcon.svelte';

	/**
	 * A README beside the open model: its own, or where to put one, or that of a component or spec it
	 * uses. Shown in a tab or in a pane of its own.
	 */
	let { model }: { model: ModelInfo } = $props();

	/** The model whose README is drawn, which is not `model` until it has loaded. */
	let renderedId = $state('');
	let target = $derived(studio.readmeTarget?.modelId === model.id ? studio.readmeTarget : null);

	function openModel(other: ModelInfo): void {
		void studio.openComponent(other.id);
	}

	/** Reads on in the linked model's README, so the open model and its settings stay as they are. */
	function followModel(other: ModelInfo): void {
		if (other.has_readme) studio.showReadme(other.id);
		else openModel(other);
	}

	// Reset before the next README renders so Back waits for it before restoring scroll position.
	$effect(() => {
		void model.id;
		void model.has_readme;
		renderedId = '';
	});

	// Going back returns the README to where it was scrolled.
	$effect(() => {
		const pane = studio.readmePane;
		if (!target || !('top' in target) || !pane || renderedId !== model.id) return;
		pane.scrollTop = target.top;
		studio.readmeTarget = null;
	});
</script>

<div bind:this={studio.readmePane} class="nav-pane__scroll min-w-0 flex-1 overflow-x-hidden" {@attach scrollOffset}>
	<div class="nav-pane__body">
		{#if studio.readmeIsBorrowed && studio.activeModel}
			{@const own = studio.activeModel}
			<div class="mb-3 flex min-w-0 items-center gap-1">
				<span class="hint min-w-0 flex-1 truncate">README of {model.name}</span>
				<ToolbarButton label="Open" title="Open {model.name}" quiet onclick={() => openModel(model)} />
				<IconButton
					icon={XIcon}
					label="Return to the README of {own.name}"
					quiet
					onclick={() => studio.showReadme(own.id)}
				/>
			</div>
		{/if}
		{#if model.has_readme}
			{#key model.id}
				<ReadmeView
					libraryId={model.library_id}
					dir={modelReadmeDir(model)}
					scrollTo={target && 'headingId' in target ? target.headingId : undefined}
					onOpenModel={openModel}
					onFollowModel={followModel}
					onRendered={() => (renderedId = model.id)}
					onScrolled={() => (studio.readmeTarget = null)}
				/>
			{/key}
		{:else}
			{@const ownFolder = modelOwnFolderPath(model)}
			<ReadmeMissing
				subject="this model"
				folder={`${modelReadmeDir(model)}/`}
				revealPath={model.path}
				moveTo={ownFolder ? { from: model.rel_path, to: ownFolder } : undefined}
			/>
		{/if}
	</div>
</div>
