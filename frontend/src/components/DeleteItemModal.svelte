<script lang="ts">
	import { trashName } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import TrashDialog from './TrashDialog.svelte';

	/** Confirms deleting a model or helper, opened through `studio.itemDeletion`. */

	let asked = $derived(studio.itemDeletion);
	let contents = $derived(asked?.contents);
	let trash = $derived(trashName(studio.os));
	let unnamedFiles = $derived(contents ? contents.file_count - contents.files.length : 0);

	async function confirm() {
		if (asked) await studio.deleteItem(asked.libraryId, asked.kind, asked.target, asked.contents.fingerprint);
	}
</script>

<TrashDialog
	title={asked?.kind === 'helper' ? 'Delete Helper' : 'Delete Model'}
	{asked}
	path={contents ? `${contents.path}${contents.is_folder ? '/' : ''}` : ''}
	action={contents?.trash_available ? `Move to ${trash}` : ''}
	presetsNote="Your presets for this model are kept if you restore it from the {trash}."
	changedCode="item_changed"
	onconfirm={confirm}
	onreread={() => studio.rereadItemDeletion()}
	onclose={() => (studio.itemDeletion = null)}
>
	{#snippet intro()}
		{#if !contents?.trash_available}
			Models and helpers cannot be deleted in server mode, which has no {trash}.
		{:else if contents.is_folder}
			<strong>{contents.name}</strong> and everything in its folder goes to the {trash}.
		{:else}
			<strong>{contents.name}</strong> goes to the {trash}.
		{/if}
	{/snippet}

	{#if contents && contents.file_count > 0}
		<div>
			<h3 class="font-semibold">Files ({contents.file_count})</h3>
			<ul class="max-h-32 overflow-y-auto font-mono break-all">
				{#each contents.files as file (file)}
					<li>{file}</li>
				{/each}
			</ul>
			{#if unnamedFiles > 0}
				<p class="hint">and {unnamedFiles} more</p>
			{/if}
		</div>
	{/if}
</TrashDialog>
