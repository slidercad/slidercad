<script lang="ts">
	import { libraryFilePath } from '../lib/readmeLinks';
	import { studio } from '../lib/studioState.svelte';
	import LucidePencil from '~icons/lucide/pencil';
	import IconButton from './IconButton.svelte';
	import ModelReadme from './ModelReadme.svelte';
	import Pane from './Pane.svelte';

	let canEdit = $derived(
		Boolean(
			studio.hasDesktop
			&& studio.readmeModel?.has_readme
			&& !studio.readOnlyLibraryIds.has(studio.readmeModel.library_id),
		),
	);
</script>

<Pane pane="readme" id="readme-pane">
	{#snippet actions()}
		{#if canEdit}
			<IconButton
				label="Edit README"
				title="Edit README.md in your editor"
				icon={LucidePencil}
				quiet
				onclick={() =>
					void studio.openModelInEditor(libraryFilePath(studio.readmeModel?.dir ?? '', 'README.md'))}
			/>
		{/if}
	{/snippet}
	{#if studio.readmeModel}
		<ModelReadme model={studio.readmeModel} />
	{:else}
		<div class="nav-pane__notice nav-pane__notice--text">No model selected.</div>
	{/if}
</Pane>
