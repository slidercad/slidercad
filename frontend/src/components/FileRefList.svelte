<script lang="ts">
	import type { FolderImporter } from '../lib/types';

	/** Files of the libraries, each after the name of its library, and with a reason if it has one. */
	interface Props {
		files: (FolderImporter & { reason?: string })[];
		/** A library to leave unnamed: the one the dialog is about. */
		homeLibraryId?: string;
	}

	let { files, homeLibraryId }: Props = $props();
</script>

<ul class="max-h-24 overflow-y-auto break-all">
	{#each files as file (`${file.library_id}/${file.path}`)}
		<li>
			<span class="font-mono">
				{file.library_id === homeLibraryId ? '' : `${file.library_name}: `}{file.path}
			</span>{#if file.reason}<span class="break-words">: {file.reason}</span>{/if}
		</li>
	{/each}
</ul>
