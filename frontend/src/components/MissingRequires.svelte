<script lang="ts">
	import { requirementAction, requirementLabel } from '../lib/libraryStatus';
	import { studio } from '../lib/studioState.svelte';
	import type { Library, LibraryMissingRequirement } from '../lib/types';
	import Alert from './Alert.svelte';
	import InstallSourceConfirm from './InstallSourceConfirm.svelte';
	import ToolbarButton from './ToolbarButton.svelte';
	import LucideCloudDownload from '~icons/lucide/cloud-download';
	import LucideFolderInput from '~icons/lucide/folder-input';
	import LucideFolderPlus from '~icons/lucide/folder-plus';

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
	{@const blocked = disabled || adding || confirming !== null}
	<!-- The action keeps to the right; the message wraps beside it. -->
	<div class="flex items-center gap-2">
		<p class="hint hint--warning min-w-0 flex-1 break-words">
			Needs {requirementLabel(req)}.
			{#if action === 'add-folder'}
				A copy is already in <span class="path-text">{req.existing_path}</span>.
			{:else if action === 'manage' && !showManage}
				Add the folder that provides it with the folder button above.
			{/if}
		</p>
		{#if action === 'add-folder'}
			<ToolbarButton
				icon={LucideFolderInput}
				label={adding ? 'Importing…' : 'Import'}
				title="Add the copy in {req.existing_path} as a read-only library. Nothing is downloaded."
				disabled={blocked}
				onclick={() => void addFolder(req)}
			/>
		{:else if action === 'install'}
			<ToolbarButton
				icon={LucideCloudDownload}
				label="Download…"
				title="Download {requirementLabel(req)} from GitHub. You confirm the exact version first."
				disabled={blocked}
				onclick={() => (confirming = req.source)}
			/>
		{:else if showManage}
			<ToolbarButton
				icon={LucideFolderPlus}
				label="Manage…"
				title="Open Manage Libraries"
				onclick={() => studio.openManageLibraries(libraryId)}
			/>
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
