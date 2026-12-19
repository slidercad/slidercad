<script lang="ts">
	import { modelOwnFolderPath, modelReadmeDir } from '../lib/readmeLinks';
	import { scrollOffset } from '../lib/scrollOffset';
	import { studio } from '../lib/studioState.svelte';
	import type { ModelInfo } from '../lib/types';
	import ReadmeMissing from './ReadmeMissing.svelte';
	import ReadmeView from './ReadmeView.svelte';

	/** The open model's README, or where to put one. Shown in a tab or in a pane of its own. */
	let { model }: { model: ModelInfo } = $props();
</script>

<div class="nav-pane__scroll min-w-0 flex-1 overflow-x-hidden" {@attach scrollOffset}>
	<div class="nav-pane__body">
		{#if model.has_readme}
			{#key model.id}
				<ReadmeView
					libraryId={model.library_id}
					dir={modelReadmeDir(model)}
					scrollTo={studio.readmeTarget?.modelId === model.id ? studio.readmeTarget.headingId : undefined}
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
