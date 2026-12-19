<script lang="ts">
	import { libraryFilePath } from '../lib/readmeLinks';
	import { studio } from '../lib/studioState.svelte';
	import type { ModelInfo } from '../lib/types';
	import DialogShell from './DialogShell.svelte';
	import ReadmeMissing from './ReadmeMissing.svelte';
	import ReadmeView from './ReadmeView.svelte';

	/** A library's own README.md, opened from the Explorer, or how to add one. */
	let library = $derived(studio.config.libraries.find((l) => l.id === studio.readmeLibraryId));
	let hasReadme = $derived(Boolean(library && studio.librariesWithReadme.has(library.id)));
	let canEdit = $derived(
		Boolean(library && hasReadme && studio.hasDesktop && !studio.readOnlyLibraryIds.has(library.id)),
	);

	function close(): void {
		studio.readmeLibraryId = null;
	}

	function openModel(model: ModelInfo): void {
		close();
		void studio.openComponent(model.id);
	}
</script>

<DialogShell
	open={library !== undefined}
	title={library ? library.name || library.id : ''}
	subtitle="README"
	width="w-[44rem]"
	draggable
	resizable
	storageKey="library-readme"
	onclose={close}
>
	{#if library && hasReadme}
		<ReadmeView libraryId={library.id} dir="" onOpenModel={openModel} />
	{:else if library}
		<ReadmeMissing subject="this library" folder={library.path} revealPath={library.path} />
	{/if}

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			{#if canEdit && library}
				<button
					type="button"
					class="btn btn-ghost btn-sm"
					onclick={() => void studio.openModelInEditor(libraryFilePath(library.path, 'README.md'))}
				>
					Edit README
				</button>
			{/if}
			<button type="button" class="btn btn-primary btn-sm" onclick={close}>Close</button>
		</div>
	{/snippet}
</DialogShell>
