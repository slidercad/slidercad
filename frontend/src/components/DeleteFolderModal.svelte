<script lang="ts">
	import { ApiRequestError } from '../lib/api';
	import { errorMessage } from '../lib/errors';
	import { onOpen } from '../lib/onOpen.svelte';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';

	/** Confirms deleting a folder that has something in it, opened through `studio.folderDeletion`. */

	let cancelEl: HTMLButtonElement | undefined = $state();
	let busy = $state(false);
	let formError = $state('');

	let asked = $derived(studio.folderDeletion);
	let contents = $derived(asked?.contents);
	let libraryName = $derived(
		studio.config.libraries.find((library) => library.id === asked?.libraryId)?.name || asked?.libraryId,
	);
	let trashName = $derived(studio.os === 'windows' ? 'Recycle Bin' : 'Trash');
	let unnamedFiles = $derived(contents ? contents.other_files.count - contents.other_files.names.length : 0);
	// Server mode has no trash, so there is only something to confirm once the folder is empty.
	let deletable = $derived(Boolean(contents && (contents.empty || contents.trash_available)));

	onOpen(
		() => asked !== null,
		() => {
			formError = '';
			queueMicrotask(() => cancelEl?.focus());
		},
	);

	function closeModal() {
		if (busy) return;
		studio.folderDeletion = null;
	}

	async function confirm() {
		if (!asked) return;
		const { libraryId, path, contents } = asked;
		busy = true;
		formError = '';
		try {
			await studio.deleteFolder(libraryId, path, contents.fingerprint);
			studio.folderDeletion = null;
		} catch (err) {
			formError = errorMessage(err);
			if (err instanceof ApiRequestError && err.code === 'folder_changed') {
				await studio.rereadFolderDeletion().catch((again: unknown) => (formError = errorMessage(again)));
			}
		} finally {
			busy = false;
		}
	}
</script>

<DialogShell
	open={asked !== null}
	title="Delete Folder"
	subtitle={libraryName}
	subtitleMono={asked ? `${asked.path}/` : ''}
	{busy}
	width="w-[32rem]"
	draggable
	onclose={closeModal}
>
	{#if contents}
		<div class="space-y-3 text-xs">
			<p>
				{#if contents.empty}
					The folder is now empty.
				{:else if contents.trash_available}
					The folder and everything in it goes to the {trashName}.
				{:else}
					Only empty folders can be deleted in server mode.
				{/if}
			</p>

			{#if contents.repository}
				<Alert variant="warning" compact>
					It holds a Git repository (<code>.git</code>), with its history.
				</Alert>
			{/if}

			{#if contents.imported_by.length > 0}
				<Alert variant="warning" title="Other files import from it">
					<ul class="max-h-24 overflow-y-auto font-mono break-all">
						{#each contents.imported_by as file (`${file.library_id}/${file.path}`)}
							<li>{file.library_name}: {file.path}</li>
						{/each}
					</ul>
				</Alert>
			{/if}
			{#if !contents.imports_checked}
				<Alert variant="warning" compact>
					{contents.imported_by.length > 0
						? 'Not every file could be checked for imports, so there may be more.'
						: 'Imports could not be checked.'}
				</Alert>
			{/if}

			{#if contents.models.length > 0}
				<div>
					<h3 class="font-semibold">Models ({contents.models.length})</h3>
					<ul class="max-h-32 overflow-y-auto">
						{#each contents.models as model (model.id)}
							<li class="break-all">{model.name} <span class="font-mono opacity-55">{model.id}</span></li>
						{/each}
					</ul>
				</div>
			{/if}

			{#if contents.other_files.count > 0}
				<div>
					<h3 class="font-semibold">Other files ({contents.other_files.count})</h3>
					<ul class="font-mono break-all">
						{#each contents.other_files.names as file (file)}
							<li>{file}</li>
						{/each}
					</ul>
					{#if unnamedFiles > 0}
						<p class="hint">and {unnamedFiles} more</p>
					{/if}
				</div>
			{/if}

			{#if contents.user_presets}
				<p class="hint">Your presets for these models are kept.</p>
			{/if}

			{#if formError}
				<Alert variant="error" compact>{formError}</Alert>
			{/if}
		</div>
	{/if}

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<!-- svelte-ignore a11y_autofocus -->
			<button
				bind:this={cancelEl}
				type="button"
				class="btn btn-ghost btn-sm"
				autofocus
				disabled={busy}
				onclick={closeModal}
			>
				Cancel
			</button>
			{#if deletable}
				<button type="button" class="btn btn-error btn-sm" disabled={busy} onclick={() => void confirm()}>
					{#if busy}
						Deleting…
					{:else if contents?.empty}
						Delete
					{:else}
						Move to {trashName}
					{/if}
				</button>
			{/if}
		</div>
	{/snippet}
</DialogShell>
