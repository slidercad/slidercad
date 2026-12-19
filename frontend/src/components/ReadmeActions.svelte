<script lang="ts">
	import { libraryFilePath } from '../lib/readmeLinks';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideColumns2 from '~icons/lucide/columns-2';
	import LucidePanelTop from '~icons/lucide/panel-top';
	import LucidePencil from '~icons/lucide/pencil';
	import IconButton from './IconButton.svelte';

	/** The README's header buttons: edit it, and move it between its tab and a pane of its own. */

	let canEdit = $derived(
		Boolean(
			studio.hasDesktop
			&& studio.readmeModel?.has_readme
			&& !studio.readOnlyLibraryIds.has(studio.readmeModel.library_id),
		),
	);

	function openPane() {
		workspaceLayout.setReadmePane(true);
		studio.workspaceTab = 'parameters';
	}

	function backToTab() {
		workspaceLayout.setReadmePane(false);
		studio.workspaceTab = 'readme';
	}
</script>

<div class="flex shrink-0 items-center gap-0.5">
	{#if canEdit}
		<IconButton
			label="Edit README"
			title="Edit README.md in your editor"
			icon={LucidePencil}
			quiet
			onclick={() => void studio.openModelInEditor(libraryFilePath(studio.readmeModel?.dir ?? '', 'README.md'))}
		/>
	{/if}
	{#if workspaceLayout.readmePaneOpen}
		<IconButton label="Move README back to a tab" icon={LucidePanelTop} quiet onclick={backToTab} />
	{:else}
		<IconButton
			label="Show README beside the parameters"
			title={workspaceLayout.readmePaneFits
				? 'Show README beside the parameters'
				: 'Widen the window to show the README beside the parameters'}
			icon={LucideColumns2}
			quiet
			disabled={!workspaceLayout.readmePaneFits}
			onclick={openPane}
		/>
	{/if}
</div>
