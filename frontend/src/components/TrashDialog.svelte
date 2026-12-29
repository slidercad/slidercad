<script lang="ts">
	import type { Component, Snippet } from 'svelte';
	import { ApiRequestError } from '../lib/api';
	import { errorMessage } from '../lib/errors';
	import { onOpen } from '../lib/onOpen.svelte';
	import { studio } from '../lib/studioState.svelte';
	import type { FolderContents } from '../lib/types';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import FileRefList from './FileRefList.svelte';
	import LucideLayers from '~icons/lucide/layers';

	/** Confirms deleting files of a library, after showing what goes with them and what imports from them. */
	interface Props {
		title: string;
		/** What is asked about, as it was last read. Open while there is something. */
		asked: {
			libraryId: string;
			contents: Pick<FolderContents, 'repository' | 'imported_by' | 'imports_checked' | 'user_presets'>;
		} | null;
		path: string;
		pathIcon?: Component<{ class?: string; 'aria-hidden'?: boolean | 'true' | 'false' }>;
		pathIconClass?: string;
		/** The confirm button, or '' when there is nothing to confirm. */
		action: string;
		/** What becomes of the user's own presets, when there are any. */
		presetsNote: string;
		/** The error code of files that changed since they were read. */
		changedCode: string;
		onconfirm: () => Promise<void>;
		onreread: () => Promise<void>;
		onclose: () => void;
		/** Where it all goes. */
		intro: Snippet;
		/** What goes. */
		children: Snippet;
	}

	let {
		title,
		asked,
		path,
		pathIcon,
		pathIconClass = '',
		action,
		presetsNote,
		changedCode,
		onconfirm,
		onreread,
		onclose,
		intro,
		children,
	}: Props = $props();

	let cancelEl: HTMLButtonElement | undefined = $state();
	let busy = $state(false);
	let formError = $state('');

	let contents = $derived(asked?.contents);
	let libraryName = $derived(
		studio.config.libraries.find((library) => library.id === asked?.libraryId)?.name || asked?.libraryId,
	);

	onOpen(
		() => asked !== null,
		() => {
			formError = '';
			queueMicrotask(() => cancelEl?.focus());
		},
	);

	function closeModal() {
		if (!busy) onclose();
	}

	async function confirm() {
		busy = true;
		formError = '';
		try {
			await onconfirm();
			onclose();
		} catch (err) {
			formError = errorMessage(err);
			if (err instanceof ApiRequestError && err.code === changedCode) {
				await onreread().catch((again: unknown) => (formError = errorMessage(again)));
			}
		} finally {
			busy = false;
		}
	}
</script>

<DialogShell
	open={asked !== null}
	{title}
	subtitle={libraryName}
	subtitleIcon={LucideLayers}
	subtitleMono={path}
	subtitleMonoIcon={pathIcon}
	subtitleMonoIconClass={pathIconClass}
	{busy}
	width="w-[32rem]"
	draggable
	onclose={closeModal}
>
	{#if contents}
		<div class="space-y-3 text-xs">
			<p>{@render intro()}</p>

			{#if contents.repository}
				<Alert variant="warning" compact>
					It holds a Git repository (<code>.git</code>), with its history.
				</Alert>
			{/if}

			{#if contents.imported_by.length > 0}
				<Alert variant="warning" title="Other files import from it">
					<FileRefList files={contents.imported_by} />
				</Alert>
			{/if}
			{#if !contents.imports_checked}
				<Alert variant="warning" compact>
					{contents.imported_by.length > 0
						? 'Not every file could be checked for imports, so there may be more.'
						: 'Imports could not be checked.'}
				</Alert>
			{/if}

			{@render children()}

			{#if contents.user_presets}
				<p class="hint">{presetsNote}</p>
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
			{#if action}
				<button type="button" class="btn btn-error btn-sm" disabled={busy} onclick={() => void confirm()}>
					{busy ? 'Deleting…' : action}
				</button>
			{/if}
		</div>
	{/snippet}
</DialogShell>
