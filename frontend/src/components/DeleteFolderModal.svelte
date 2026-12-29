<script lang="ts">
	import { trashName } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import TrashDialog from './TrashDialog.svelte';
	import LucideFolder from '~icons/lucide/folder';

	/** Confirms deleting a folder that has something in it, opened through `studio.folderDeletion`. */

	let asked = $derived(studio.folderDeletion);
	let contents = $derived(asked?.contents);
	let trash = $derived(trashName(studio.os));
	let unnamedFiles = $derived(contents ? contents.other_files.count - contents.other_files.names.length : 0);
	// Server mode has no trash, so there is only something to confirm once the folder is empty.
	let action = $derived(contents?.empty ? 'Delete' : contents?.trash_available ? `Move to ${trash}` : '');

	async function confirm() {
		if (asked) await studio.deleteFolder(asked.libraryId, asked.path, asked.contents.fingerprint);
	}
</script>

<TrashDialog
	title="Delete Folder"
	{asked}
	path={asked ? `${asked.path}/` : ''}
	pathIcon={LucideFolder}
	{action}
	presetsNote="Your presets for these models are kept if you restore them from the {trash}."
	changedCode="folder_changed"
	onconfirm={confirm}
	onreread={() => studio.rereadFolderDeletion()}
	onclose={() => (studio.folderDeletion = null)}
>
	{#snippet intro()}
		{#if contents?.empty}
			The folder is now empty.
		{:else if contents?.trash_available}
			The folder and everything in it goes to the {trash}.
		{:else}
			Only empty folders can be deleted in server mode.
		{/if}
	{/snippet}

	{#if contents && contents.models.length > 0}
		<div>
			<h3 class="font-semibold">Models ({contents.models.length})</h3>
			<ul class="max-h-32 overflow-y-auto">
				{#each contents.models as model (model.id)}
					<li class="truncate" title="{model.name} ({model.id})">
						{model.name} <span class="font-mono opacity-55">{model.id}</span>
					</li>
				{/each}
			</ul>
		</div>
	{/if}

	{#if contents && contents.other_files.count > 0}
		<div>
			<h3 class="font-semibold">Other files ({contents.other_files.count})</h3>
			<ul class="font-mono">
				{#each contents.other_files.names as file (file)}
					<li class="truncate" title={file}>{file}</li>
				{/each}
			</ul>
			{#if unnamedFiles > 0}
				<p class="hint">and {unnamedFiles} more</p>
			{/if}
		</div>
	{/if}
</TrashDialog>
