<script module lang="ts">
	import type { TreeFolderNode } from '../lib/modelTree';
	import type { ModelInfo } from '../lib/types';

	export type ExplorerContextTarget = { kind: 'model'; model: ModelInfo } | { kind: 'library'; node: TreeFolderNode };
</script>

<script lang="ts">
	import { copyText } from '../lib/clipboard';
	import { isModelRenderable } from '../lib/modelTree';
	import { revealActionLabel } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import LucideArrowDownToLine from '~icons/lucide/arrow-down-to-line';
	import LucideBookOpen from '~icons/lucide/book-open';
	import LucideBot from '~icons/lucide/bot';
	import LucideChevronsDownUp from '~icons/lucide/chevrons-down-up';
	import LucideChevronsUpDown from '~icons/lucide/chevrons-up-down';
	import LucideCode from '~icons/lucide/code';
	import LucideCopy from '~icons/lucide/copy';
	import LucideDownload from '~icons/lucide/download';
	import LucideFilePlus from '~icons/lucide/file-plus';
	import LucideFolderOpen from '~icons/lucide/folder-open';
	import LucidePenLine from '~icons/lucide/pen-line';
	import LucideRotateCw from '~icons/lucide/rotate-cw';
	import LucideTag from '~icons/lucide/tag';
	import ContextMenu from './ContextMenu.svelte';
	import MenuItem from './MenuItem.svelte';
	import NoticeDot from './NoticeDot.svelte';

	interface Props {
		open: boolean;
		x: number;
		y: number;
		target: ExplorerContextTarget | null;
		onClose: () => void;
		onNewModel?: (libraryId: string) => void;
		onRenameModel?: (model: ModelInfo) => void;
		onEditTags?: (model: ModelInfo) => void;
	}

	let { open, x, y, target, onClose, onNewModel, onRenameModel, onEditTags }: Props = $props();

	const READ_ONLY_TITLE = 'This library is read-only. Turn that off in Manage Libraries to change it.';

	let revealLabel = $derived(revealActionLabel(studio.os));

	function handleOpenInEditor(filePath: string) {
		onClose();
		void studio.openModelInEditor(filePath);
	}

	function handleRevealPath(path: string) {
		onClose();
		void studio.revealPath(path);
	}

	function handleCopyRelativePath(relPath: string) {
		onClose();
		void copyText(relPath);
	}

	function handleRenameModel(model: ModelInfo) {
		onClose();
		onRenameModel?.(model);
	}

	function handleEditTags(model: ModelInfo) {
		onClose();
		onEditTags?.(model);
	}

	async function handleExportModel(model: ModelInfo) {
		onClose();
		if (model.parse_error || !isModelRenderable(model)) return;
		if (studio.activeModelId !== model.id) {
			await studio.selectModel(model.id);
		}
		if (studio.activeModelId === model.id && !studio.activeModelBroken && studio.activeModelRenderable) {
			studio.exportModalOpen = true;
		}
	}

	function handleRebuild() {
		onClose();
		void studio.triggerRender(false, true);
	}

	function handleViewModelReadme(modelId: string) {
		onClose();
		void studio.viewModelReadme(modelId);
	}

	function handleViewLibraryReadme(libraryId: string) {
		onClose();
		studio.viewLibraryReadme(libraryId);
	}

	function handleAskAgent(libraryId: string) {
		onClose();
		studio.openAgentPrompt(libraryId);
	}

	function handleNewModel(libraryId: string) {
		onClose();
		onNewModel?.(libraryId);
	}

	function handleRefreshLibraries() {
		onClose();
		void studio.refreshModels();
	}

	function handleCollapseOrExpand() {
		onClose();
		if (studio.canExpandFolders) {
			studio.expandAllFolders();
		} else {
			studio.collapseAll();
		}
	}

	function handleUpdateLibrary(libraryId: string) {
		onClose();
		studio.openManageLibraries(libraryId);
	}
</script>

{#if target}
	<ContextMenu
		{open}
		{x}
		{y}
		label={target.kind === 'model'
			? `Actions for ${target.model.name}`
			: `Actions for library ${target.node.label}`}
		{onClose}
	>
		{#if target.kind === 'model'}
			{@const model = target.model}
			{@const filePath = model.path}
			{@const isActive = studio.activeModelId === model.id}
			{@const isError = Boolean(model.parse_error)}
			{@const isRenderable = isModelRenderable(model)}

			{#if model.has_readme}
				<MenuItem icon={LucideBookOpen} label="View README" onclick={() => handleViewModelReadme(model.id)} />
			{/if}

			{#if studio.hasDesktop && filePath}
				<MenuItem icon={LucideCode} label="Open in Editor" onclick={() => handleOpenInEditor(filePath)} />

				<MenuItem icon={LucideFolderOpen} label={revealLabel} onclick={() => handleRevealPath(filePath)} />
			{/if}

			<MenuItem
				icon={LucideCopy}
				label="Copy Relative Path"
				onclick={() => handleCopyRelativePath(model.rel_path)}
			/>

			<MenuItem
				icon={LucidePenLine}
				label="Rename…"
				disabled={studio.readOnlyLibraryIds.has(model.library_id)}
				title={studio.readOnlyLibraryIds.has(model.library_id) ? READ_ONLY_TITLE : undefined}
				onclick={() => handleRenameModel(model)}
			/>

			<MenuItem icon={LucideTag} label="Edit Tags…" onclick={() => handleEditTags(model)} />

			{#if isRenderable}
				<div class="my-1 border-t border-base-300" role="separator"></div>

				<MenuItem
					icon={LucideDownload}
					label="Export…"
					disabled={isError}
					onclick={() => void handleExportModel(model)}
				/>

				{#if isActive && !isError}
					<MenuItem icon={LucideRotateCw} label="Rebuild" onclick={handleRebuild} />
				{/if}
			{/if}
		{:else}
			{@const node = target.node}

			{#if node.nodeType === 'library' && studio.librariesWithReadme.has(node.libraryId)}
				<MenuItem
					icon={LucideBookOpen}
					label="View README"
					onclick={() => handleViewLibraryReadme(node.libraryId)}
				/>
			{/if}

			<MenuItem
				icon={LucideFilePlus}
				label="New Model…"
				disabled={studio.readOnlyLibraryIds.has(node.libraryId)}
				title={studio.readOnlyLibraryIds.has(node.libraryId) ? READ_ONLY_TITLE : undefined}
				onclick={() => handleNewModel(node.libraryId)}
			/>

			<MenuItem
				icon={LucideBot}
				label="Ask AI Agent…"
				disabled={studio.readOnlyLibraryIds.has(node.libraryId)}
				title={studio.readOnlyLibraryIds.has(node.libraryId) ? READ_ONLY_TITLE : undefined}
				onclick={() => handleAskAgent(node.libraryId)}
			/>

			{#if studio.hasDesktop && node.path}
				<MenuItem
					icon={LucideFolderOpen}
					label={revealLabel}
					onclick={() => handleRevealPath(node.path ?? '')}
				/>
			{/if}

			{@const libStatus = studio.libraryStatuses[node.libraryId]}
			{#if studio.hasDesktop && libStatus?.updatable}
				<MenuItem
					icon={LucideArrowDownToLine}
					label="Update Library…"
					onclick={() => handleUpdateLibrary(node.libraryId)}
				>
					{#snippet trailing()}
						{#if libStatus.update_available}
							<NoticeDot placement="inline" title="Update available" />
						{/if}
					{/snippet}
				</MenuItem>
			{/if}

			<MenuItem icon={LucideRotateCw} label="Refresh Libraries" onclick={handleRefreshLibraries} />

			<MenuItem
				icon={studio.canExpandFolders ? LucideChevronsUpDown : LucideChevronsDownUp}
				label={studio.canExpandFolders ? 'Expand All Folders' : 'Collapse All'}
				disabled={!studio.hasExpandedTreeNodes && !studio.canExpandFolders}
				onclick={handleCollapseOrExpand}
			/>
		{/if}
	</ContextMenu>
{/if}
