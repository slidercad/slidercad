<script lang="ts">
	import { requirementAction, requirementLabel } from '../lib/libraryStatus';
	import { studio } from '../lib/studioState.svelte';
	import type { Library, LibraryMissingRequirement } from '../lib/types';
	import Alert from './Alert.svelte';
	import InstallSourceConfirm from './InstallSourceConfirm.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * The libraries a library's library.json requires that SliderCAD does not
	 * have, each with what can be done about it. Nothing is fetched without a
	 * click and a confirmation naming the exact version.
	 */
	interface Props {
		libraryId: string;
		/** Offer Manage Libraries for a requirement with nothing to fetch (the Explorer does; the dialog itself does not). */
		showManage?: boolean;
		disabled?: boolean;
		oninstalled?: (library: Library) => void;
		onbusychange?: (busy: boolean) => void;
	}

	let { libraryId, showManage = false, disabled = false, oninstalled, onbusychange }: Props = $props();

	let missing = $derived(studio.libraryStatuses[libraryId]?.missing_requires ?? []);
	let confirming = $state<string | null>(null);
	let adding = $state(false);
	let error = $state('');

	async function addFolder(req: LibraryMissingRequirement): Promise<void> {
		error = '';
		adding = true;
		onbusychange?.(true);
		try {
			const resp = await studio.installLibrary({
				existing_path: req.existing_path,
				source: req.source || undefined,
				id: req.source ? undefined : req.id,
			});
			if (resp.ok && resp.library) oninstalled?.(resp.library);
			else error = resp.error || 'The library was not added.';
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		} finally {
			adding = false;
			onbusychange?.(false);
		}
	}
</script>

{#each missing as req (requirementLabel(req))}
	{@const action = requirementAction(req, studio.hasDesktop)}
	<div class="flex flex-wrap items-center gap-x-2 gap-y-1">
		<span class="hint hint--warning">Requires {requirementLabel(req)}</span>
		{#if action === 'add-folder'}
			<ToolbarButton
				label={adding ? 'Adding…' : 'Add folder'}
				title="Add {req.existing_path}, already downloaded"
				disabled={disabled || adding || confirming !== null}
				onclick={() => void addFolder(req)}
			/>
		{:else if action === 'install'}
			<ToolbarButton
				label="Install…"
				disabled={disabled || adding || confirming !== null}
				onclick={() => (confirming = req.source)}
			/>
		{:else if showManage}
			<ToolbarButton label="Manage…" onclick={() => studio.openManageLibraries(libraryId)} />
		{:else}
			<span class="hint">Add the folder that provides it with Add Library.</span>
		{/if}
	</div>
	{#if confirming === req.source && req.source}
		<InstallSourceConfirm
			source={req.source}
			{disabled}
			{oninstalled}
			{onbusychange}
			onclose={() => (confirming = null)}
		/>
	{/if}
{/each}
{#if error}
	<Alert variant="error" compact onDismiss={() => (error = '')}>{error}</Alert>
{/if}
