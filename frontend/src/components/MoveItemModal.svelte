<script lang="ts">
	import { tick } from 'svelte';
	import { refactorSubject, type MoveDestination } from '../lib/explorerDrag';
	import { buildModelTree } from '../lib/modelTree';
	import { initialDestination, moveDestinations } from '../lib/moveDestinations';
	import { onOpen } from '../lib/onOpen.svelte';
	import { RefactorDraft } from '../lib/refactorDraft.svelte';
	import { studio } from '../lib/studioState.svelte';
	import DialogShell from './DialogShell.svelte';
	import RefactorPreviewSummary from './RefactorPreviewSummary.svelte';

	/** Moves a model, helper or folder to another folder or library, opened through `studio.moveTarget`. */

	const formId = $props.id();

	let listEl: HTMLDivElement | undefined = $state();
	let picked = $state.raw<MoveDestination | null>(null);

	let target = $derived(studio.moveTarget);
	// The Explorer's own tree leaves out what its filters hide.
	let groups = $derived(
		target
			? moveDestinations(
					target,
					buildModelTree(
						studio.writableLibraries,
						studio.models.filter((model) => !studio.readOnlyLibraryIds.has(model.library_id)),
						studio.libraryErrors,
						{ showHelpers: true },
						studio.emptyFolders,
						studio.helpers,
					),
					studio.readOnlyLibraryIds,
				)
			: [],
	);

	const draft = new RefactorDraft(() =>
		target && picked
			? {
					libraryId: target.libraryId,
					change: {
						...refactorSubject(target),
						target_library_id: picked.libraryId,
						target_folder: picked.relPath,
					},
				}
			: null,
	);

	onOpen(
		() => target !== null,
		() => {
			if (!target) return;
			picked = initialDestination(groups, target);
			void tick().then(() => {
				const radio = listEl?.querySelector<HTMLInputElement>('input:checked');
				radio?.focus();
				radio?.scrollIntoView({ block: 'nearest' });
			});
		},
	);

	function isPicked({ libraryId, relPath }: MoveDestination): boolean {
		return picked?.libraryId === libraryId && picked.relPath === relPath;
	}

	function close() {
		studio.moveTarget = null;
		picked = null;
	}

	function closeModal() {
		if (!draft.applying) close();
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (await draft.apply()) close();
	}
</script>

<DialogShell
	open={target !== null}
	title={target ? `Move ${target.kind[0].toUpperCase()}${target.kind.slice(1)}` : 'Move'}
	subtitle={target?.label}
	busy={draft.applying}
	width="w-[32rem]"
	draggable
	onclose={closeModal}
>
	<form id={formId} class="space-y-4" onsubmit={handleSubmit}>
		{#if groups.length === 0}
			<p class="text-xs">There is no other folder to move it to. Make one with New Folder first.</p>
		{:else}
			<div class="move-destinations" role="radiogroup" aria-label="Move to" bind:this={listEl}>
				{#each groups as group (group.libraryId)}
					<div role="group" aria-label={group.libraryName}>
						<div class="move-destinations__library">{group.libraryName}</div>
						{#each group.destinations as destination (destination.relPath)}
							<label class="move-destinations__folder">
								<input
									type="radio"
									name="{formId}-destination"
									class="radio shrink-0 radio-xs radio-primary"
									checked={isPicked(destination)}
									disabled={draft.applying}
									onchange={() => (picked = destination)}
								/>
								{#if destination.relPath}
									<span class="font-mono break-all">{destination.relPath}/</span>
								{:else}
									<span>Top level</span>
								{/if}
							</label>
						{/each}
					</div>
				{/each}
			</div>
		{/if}

		{#if target && picked}
			<RefactorPreviewSummary {draft} libraryId={target.libraryId} />
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={draft.applying} onclick={closeModal}>
				Cancel
			</button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={!draft.canApply}>
				{draft.applying ? 'Moving…' : draft.updatesImports ? 'Move & Update Imports' : 'Move'}
			</button>
		</div>
	{/snippet}
</DialogShell>
