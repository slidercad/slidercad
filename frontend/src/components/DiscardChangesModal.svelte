<script lang="ts">
	import { onOpen } from '../lib/onOpen.svelte';
	import { trashName } from '../lib/paths';
	import { hasConflict, RESOLVE_CONFLICT_FIRST, type DiscardedFile } from '../lib/sourceControl';
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import LucideLayers from '~icons/lucide/layers';

	/** Confirms discarding a model's changes, opened through `sourceControl.askToDiscard`. */

	let asked = $derived(sourceControl.discardTarget);
	let busy = $derived(sourceControl.busyAction === 'discard');
	let conflicted = $derived(asked !== null && hasConflict(asked.group.changes));
	let unsaved = $derived(studio.unsavedModelIds.has(asked?.group.modelId ?? ''));
	let trash = $derived(trashName(studio.os));
	let cancelEl: HTMLButtonElement | undefined = $state();

	onOpen(
		() => asked !== null,
		() => queueMicrotask(() => cancelEl?.focus()),
	);

	function close() {
		if (!busy) sourceControl.discardTarget = null;
	}
</script>

{#snippet fileList(title: string, files: DiscardedFile[])}
	<h3 class="font-semibold">{title} ({files.length})</h3>
	<ul class="max-h-32 overflow-y-auto">
		{#each files as { path, note } (path)}
			<li class="truncate" title={note ? `${path} (${note})` : path}>
				<span class="font-mono">{path}</span>
				{#if note}<span class="hint">({note})</span>{/if}
			</li>
		{/each}
	</ul>
{/snippet}

<DialogShell
	open={asked !== null}
	title="Discard Changes"
	subtitle={asked?.libraryName}
	subtitleIcon={LucideLayers}
	{busy}
	width="w-[32rem]"
	draggable
	onclose={close}
>
	{#if asked}
		{@const { restored, trashed } = asked.outcome}
		<div class="space-y-3 text-xs">
			<p>Discard all changes to <strong>{asked.group.label}</strong>?</p>

			{#if restored.length > 0}
				<div class="space-y-1">
					{@render fileList('Back to the last commit', restored)}
					<Alert variant="warning" compact>
						What these files hold now is lost for good. This cannot be undone.
					</Alert>
				</div>
			{/if}
			{#if trashed.length > 0}
				<div class="space-y-1">
					{@render fileList(`To the ${trash}`, trashed)}
					<p class="hint">You can bring the files on disk back from the {trash}.</p>
				</div>
			{/if}
			{#if asked.group.changes.some((file) => file.staged)}
				<Alert variant="warning" compact>Any staged changes to these files will also be lost.</Alert>
			{/if}
			{#if unsaved}
				{#if asked.modelGoes}
					<Alert variant="warning" compact>Unsaved slider values for this model will be lost.</Alert>
				{:else}
					<p class="hint">Slider values you have not saved stay as they are.</p>
				{/if}
			{/if}

			{#if sourceControl.discardError}
				<Alert variant="error" compact>{sourceControl.discardError}</Alert>
			{/if}
			{#if conflicted}
				<Alert variant="error" compact>{RESOLVE_CONFLICT_FIRST}.</Alert>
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
				onclick={close}
			>
				Cancel
			</button>
			<button
				type="button"
				class="btn btn-error btn-sm"
				disabled={sourceControl.busyAction !== null || conflicted}
				onclick={() => void sourceControl.discard()}
			>
				{busy ? 'Discarding…' : 'Discard Changes'}
			</button>
		</div>
	{/snippet}
</DialogShell>
