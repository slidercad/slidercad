<script lang="ts">
	import { libraryFilePath } from '../lib/readmeLinks';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideColumns2 from '~icons/lucide/columns-2';
	import LucidePanelTop from '~icons/lucide/panel-top';
	import LucidePencil from '~icons/lucide/pencil';
	import IconButton from './IconButton.svelte';

	/** The README's header buttons: edit it, and move it between its tab and a pane of its own. */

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
	{#if studio.activeModel?.has_readme && studio.hasDesktop && !studio.activeLibraryReadOnly}
		<IconButton
			label="Edit README"
			title="Edit README.md in your editor"
			icon={LucidePencil}
			quiet
			onclick={() => void studio.openModelInEditor(libraryFilePath(studio.activeModel?.dir ?? '', 'README.md'))}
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
