<script module lang="ts">
	import type { ExplorerItem } from '../lib/explorerDrag';
	import type { ModelInfo, PresetSummary } from '../lib/types';

	export type ExplorerContextTarget = ExplorerItem | { kind: 'preset'; model: ModelInfo; preset: PresetSummary };
</script>

<script lang="ts">
	import type { DeletableKind } from '../lib/api';
	import { copyText } from '../lib/clipboard';
	import { errorMessage } from '../lib/errors';
	import { movableItem, type MovableItem } from '../lib/explorerDrag';
	import { isModelRenderable, type TreeFolderNode } from '../lib/modelTree';
	import { revealActionLabel } from '../lib/paths';
	import { presetChanges, BASE_PRESET_KEY } from '../lib/presetSelection';
	import { studio, type PresetAction } from '../lib/studioState.svelte';
	import LucideBadgeCheck from '~icons/lucide/badge-check';
	import LucideArrowDownToLine from '~icons/lucide/arrow-down-to-line';
	import LucideBookOpen from '~icons/lucide/book-open';
	import LucideCode from '~icons/lucide/code';
	import LucideCopy from '~icons/lucide/copy';
	import LucideCopyPlus from '~icons/lucide/copy-plus';
	import LucideDownload from '~icons/lucide/download';
	import LucideFilePlus from '~icons/lucide/file-plus';
	import LucideFileJson from '~icons/lucide/file-json';
	import LucideFolderInput from '~icons/lucide/folder-input';
	import LucideFolderOpen from '~icons/lucide/folder-open';
	import LucideFolderPlus from '~icons/lucide/folder-plus';
	import LucideHistory from '~icons/lucide/history';
	import LucidePenLine from '~icons/lucide/pen-line';
	import LucidePin from '~icons/lucide/pin';
	import LucidePinOff from '~icons/lucide/pin-off';
	import LucideRotateCw from '~icons/lucide/rotate-cw';
	import LucideSlidersHorizontal from '~icons/lucide/sliders-horizontal';
	import LucideTag from '~icons/lucide/tag';
	import ContextMenu from './ContextMenu.svelte';
	import type { CopyableItem } from './CopyItemModal.svelte';
	import MenuItem from './MenuItem.svelte';
	import NoticeDot from './NoticeDot.svelte';
	import TrashIcon from './TrashIcon.svelte';

	interface Props {
		open: boolean;
		x: number;
		y: number;
		target: ExplorerContextTarget | null;
		onClose: () => void;
		onNewModel?: (libraryId: string, folder: string) => void;
		onNewFolder?: (libraryId: string, parent: string) => void;
		onRenameModel?: (model: ModelInfo) => void;
		/** For a folder or helper. */
		onRenameItem?: (item: MovableItem) => void;
		onCopyItem?: (item: CopyableItem) => void;
		onEditTags?: (model: ModelInfo) => void;
	}

	let {
		open,
		x,
		y,
		target,
		onClose,
		onNewModel,
		onNewFolder,
		onRenameModel,
		onRenameItem,
		onCopyItem,
		onEditTags,
	}: Props = $props();

	const READ_ONLY_TITLE = 'This library is read-only. Turn that off in Manage Libraries to change it.';
	const LOCKED_PRESET_TITLE = `This preset is part of the library. ${READ_ONLY_TITLE}`;

	let revealLabel = $derived(revealActionLabel(studio.os));
	let label = $derived.by(() => {
		if (!target) return '';
		if (target.kind === 'model') return `Actions for ${target.model.name}`;
		if (target.kind === 'preset') return `Actions for preset ${target.preset.label}`;
		if (target.kind === 'helper') return `Actions for helper ${target.helper.name}`;
		return `Actions for ${target.node.nodeType === 'library' ? 'library' : 'folder'} ${target.node.label}`;
	});

	function handleOpenInEditor(filePath: string) {
		onClose();
		void studio.openModelInEditor(filePath);
	}

	function handleRevealPath(path: string) {
		onClose();
		void studio.revealPath(path);
	}

	function handleCopyPath(path: string) {
		onClose();
		void copyText(path);
	}

	function handleRenameModel(model: ModelInfo) {
		onClose();
		onRenameModel?.(model);
	}

	function handleRename(item: ExplorerItem) {
		if (item.kind === 'model') {
			handleRenameModel(item.model);
			return;
		}
		onClose();
		onRenameItem?.(movableItem(item));
	}

	function handleMove(item: ExplorerItem) {
		onClose();
		studio.openMoveModal(movableItem(item));
	}

	function handleCopy(item: CopyableItem) {
		onClose();
		onCopyItem?.(item);
	}

	function handleDeleteItem(libraryId: string, kind: DeletableKind, itemTarget: string) {
		onClose();
		void studio.askToDeleteItem(libraryId, kind, itemTarget);
	}

	function handleEditTags(model: ModelInfo) {
		onClose();
		onEditTags?.(model);
	}

	/** Opens the export dialog for a model, first applying `presetKey` when given. */
	async function handleExportModel(model: ModelInfo, presetKey?: string) {
		onClose();
		if (model.parse_error || !isModelRenderable(model)) return;
		if (studio.activeModelId !== model.id || presetKey !== undefined) {
			await studio.selectModel(model.id, presetKey);
		}
		if (studio.activeModelId === model.id && !studio.activeModelBroken && studio.activeModelRenderable) {
			studio.exportModalOpen = true;
		}
	}

	function handlePresetAction(model: ModelInfo, preset: PresetSummary, action: PresetAction) {
		onClose();
		void studio.openPresetAction(model.id, preset.key, action);
	}

	function handleManagePresets(model: ModelInfo) {
		onClose();
		void studio.openManagePresets(model.id);
	}

	function handleTogglePreferred(model: ModelInfo, preset: PresetSummary, preferred: boolean) {
		onClose();
		void studio.setPreferredPreset(preferred ? '' : preset.key, model.id).catch((err: unknown) => {
			studio.status = {
				kind: 'error',
				action: "Couldn't change the preferred preset",
				error: errorMessage(err),
			};
		});
	}

	function handleRebuild() {
		onClose();
		void studio.rebuild();
	}

	function handleViewModelReadme(modelId: string) {
		onClose();
		void studio.viewModelReadme(modelId);
	}

	function handleViewLibraryReadme(libraryId: string) {
		onClose();
		studio.viewLibraryReadme(libraryId);
	}

	function handleNewModel(node: TreeFolderNode) {
		onClose();
		onNewModel?.(node.libraryId, node.relPath);
	}

	function handleNewFolder(node: TreeFolderNode) {
		onClose();
		onNewFolder?.(node.libraryId, node.relPath);
	}

	function handleDeleteFolder(node: TreeFolderNode) {
		onClose();
		void studio.askToDeleteFolder(node.libraryId, node.relPath);
	}

	function handleRefreshLibraries() {
		onClose();
		void studio.refreshModels();
	}

	function handleUpdateLibrary(libraryId: string) {
		onClose();
		studio.openManageLibraries(libraryId);
	}
</script>

{#snippet separator()}
	<div class="my-1 border-t border-base-300" role="separator"></div>
{/snippet}

<!-- Filesystem actions stay grouped together: Rename, Move, Copy (when supported), and Delete. -->
{#snippet filesystemActions(item: ExplorerItem, libraryId: string, needsTrash: boolean, onDelete: () => void)}
	{@const readOnly = studio.readOnlyLibraryIds.has(libraryId)}
	{@const noTrash = needsTrash && !studio.hasDesktop}
	{@const title = readOnly ? READ_ONLY_TITLE : undefined}
	{@render separator()}
	<MenuItem icon={LucidePenLine} label="Rename" disabled={readOnly} {title} onclick={() => handleRename(item)} />
	<MenuItem icon={LucideFolderInput} label="Move" disabled={readOnly} {title} onclick={() => handleMove(item)} />
	{#if item.kind === 'model' || item.kind === 'helper'}
		<MenuItem icon={LucideCopyPlus} label="Copy" disabled={readOnly} {title} onclick={() => handleCopy(item)} />
	{/if}
	<MenuItem
		icon={TrashIcon}
		label="Delete"
		danger
		disabled={readOnly || noTrash}
		title={readOnly ? READ_ONLY_TITLE : noTrash ? 'Desktop only' : undefined}
		onclick={onDelete}
	/>
{/snippet}

{#snippet fileActions(filePath: string)}
	{#if studio.hasDesktop && filePath}
		<MenuItem icon={LucideCode} label="Open in Editor" onclick={() => handleOpenInEditor(filePath)} />
		<MenuItem icon={LucideFolderOpen} label={revealLabel} onclick={() => handleRevealPath(filePath)} />
	{/if}
	{#if filePath}
		<MenuItem icon={LucideCopy} label="Copy Path" onclick={() => handleCopyPath(filePath)} />
	{/if}
{/snippet}

{#if target}
	<ContextMenu {open} {x} {y} {label} {onClose}>
		{#if target.kind === 'model'}
			{@const model = target.model}
			{@const isActive = studio.activeModelId === model.id}
			{@const isError = Boolean(model.parse_error)}
			{@const isRenderable = isModelRenderable(model)}

			<MenuItem icon={LucideBookOpen} label="View README" onclick={() => handleViewModelReadme(model.id)} />

			<MenuItem icon={LucideTag} label="Edit Tags" onclick={() => handleEditTags(model)} />

			{#if model.parametric !== false && !isError}
				<MenuItem
					icon={LucideSlidersHorizontal}
					label="Manage Presets"
					onclick={() => handleManagePresets(model)}
				/>
			{/if}

			{#if model.path}
				{@render separator()}
				{@render fileActions(model.path)}
			{/if}

			{#if isRenderable}
				{@render separator()}

				<MenuItem
					icon={LucideDownload}
					label="Export"
					disabled={isError}
					onclick={() => void handleExportModel(model)}
				/>

				{#if isActive && !isError}
					<MenuItem icon={LucideRotateCw} label="Rebuild" onclick={handleRebuild} />
				{/if}
			{/if}

			{@render filesystemActions(target, model.library_id, true, () =>
				handleDeleteItem(model.library_id, 'model', model.id),
			)}
		{:else if target.kind === 'helper'}
			{@const { helper } = target}
			{@render fileActions(helper.path)}
			{@render filesystemActions(target, helper.library_id, true, () =>
				handleDeleteItem(helper.library_id, 'helper', helper.rel_path),
			)}
		{:else if target.kind === 'preset'}
			{@const { model, preset } = target}
			{@const isBase = preset.key === BASE_PRESET_KEY}
			<!-- A read-only library's own presets live in its files; the user's own still change. -->
			{@const locked = studio.readOnlyLibraryIds.has(model.library_id) && preset.source !== 'user'}
			{@const lockedTitle = locked ? LOCKED_PRESET_TITLE : undefined}
			{@const preferred = studio.preferredPresetOf(model) === preset.key}
			{@const presetsFile = preset.source === 'library' ? model.presets_path : undefined}

			<MenuItem
				icon={LucidePenLine}
				label="Rename"
				disabled={locked}
				title={lockedTitle}
				onclick={() => handlePresetAction(model, preset, 'rename')}
			/>

			<MenuItem
				icon={LucideTag}
				label="Edit Tags"
				disabled={locked}
				title={lockedTitle}
				onclick={() => handlePresetAction(model, preset, 'tags')}
			/>

			<!-- A user preset's changes to a library preset carry the user's own verification. -->
			<MenuItem
				icon={LucideBadgeCheck}
				label="Set Verification"
				disabled={locked && !presetChanges(preset).changed}
				title={presetChanges(preset).changed ? undefined : lockedTitle}
				onclick={() => handlePresetAction(model, preset, 'verify')}
			/>

			{#each presetChanges(preset).variables as link (link)}
				<MenuItem
					icon={LucideSlidersHorizontal}
					label="Manage variable {link}"
					onclick={() => studio.openVariables(link, model.library_id)}
				/>
			{/each}
			{#if preset.user_layer}
				<MenuItem
					icon={LucideHistory}
					label="Revert to Library Preset"
					title="Remove user modifications to this preset"
					onclick={() => handlePresetAction(model, preset, 'revert')}
				/>
			{/if}

			{#if studio.canMoveToLibrary(model, preset)}
				<MenuItem
					icon={LucideFolderInput}
					label="Move to Library Preset"
					title="Move this preset into the library's presets file"
					onclick={() => handlePresetAction(model, preset, 'move')}
				/>
			{/if}

			<!-- The base preset is what a model falls back to, so it is never unset. -->
			{#if !(isBase && preferred)}
				<MenuItem
					icon={preferred ? LucidePinOff : LucidePin}
					label={preferred ? 'Unset Preferred' : 'Set as Preferred'}
					title={preferred
						? 'Open this model with its base preset again'
						: 'Open this model with this preset'}
					onclick={() => handleTogglePreferred(model, preset, preferred)}
				/>
			{/if}

			<MenuItem
				icon={LucideSlidersHorizontal}
				label="Manage Presets"
				onclick={() => handleManagePresets(model)}
			/>

			{#if studio.hasDesktop && presetsFile}
				<MenuItem
					icon={LucideFileJson}
					label="Open Presets File"
					title="Open the file this preset is saved in"
					onclick={() => handleOpenInEditor(presetsFile)}
				/>
				<MenuItem icon={LucideFolderOpen} label={revealLabel} onclick={() => handleRevealPath(presetsFile)} />
			{/if}

			{#if isModelRenderable(model)}
				{@render separator()}
				<MenuItem
					icon={LucideDownload}
					label="Export"
					disabled={Boolean(model.parse_error)}
					onclick={() => void handleExportModel(model, preset.key)}
				/>
			{/if}

			{#if !isBase}
				{@render separator()}
				<MenuItem
					icon={TrashIcon}
					label="Delete"
					danger
					disabled={locked}
					title={lockedTitle}
					onclick={() => handlePresetAction(model, preset, 'delete')}
				/>
			{/if}
		{:else}
			{@const node = target.node}
			{@const isLibrary = node.nodeType === 'library'}

			{#if isLibrary}
				<MenuItem
					icon={LucideBookOpen}
					label="View README"
					onclick={() => handleViewLibraryReadme(node.libraryId)}
				/>
			{/if}

			<MenuItem
				icon={LucideFilePlus}
				label="Create New"
				disabled={studio.readOnlyLibraryIds.has(node.libraryId)}
				title={studio.readOnlyLibraryIds.has(node.libraryId) ? READ_ONLY_TITLE : undefined}
				onclick={() => handleNewModel(node)}
			/>

			<MenuItem
				icon={LucideFolderPlus}
				label="New Folder"
				disabled={studio.readOnlyLibraryIds.has(node.libraryId)}
				title={studio.readOnlyLibraryIds.has(node.libraryId) ? READ_ONLY_TITLE : undefined}
				onclick={() => handleNewFolder(node)}
			/>

			{#if studio.hasDesktop && node.path}
				<!-- Without an editor command the system would open a folder in its file manager. -->
				{#if studio.config.editor_command}
					<MenuItem
						icon={LucideCode}
						label="Open in Editor"
						onclick={() => handleOpenInEditor(node.path ?? '')}
					/>
				{/if}
				<MenuItem
					icon={LucideFolderOpen}
					label={revealLabel}
					onclick={() => handleRevealPath(node.path ?? '')}
				/>
			{/if}

			{#if node.path}
				<MenuItem icon={LucideCopy} label="Copy Path" onclick={() => handleCopyPath(node.path ?? '')} />
			{/if}

			{@const libStatus = studio.libraryStatuses[node.libraryId]}
			{#if isLibrary && studio.hasDesktop && libStatus?.updatable}
				<MenuItem
					icon={LucideArrowDownToLine}
					label="Update Library"
					onclick={() => handleUpdateLibrary(node.libraryId)}
				>
					{#snippet trailing()}
						{#if libStatus.update_available}
							<NoticeDot placement="inline" title="Update available" />
						{/if}
					{/snippet}
				</MenuItem>
			{/if}

			{#if isLibrary}
				<MenuItem icon={LucideRotateCw} label="Refresh Libraries" onclick={handleRefreshLibraries} />
			{:else}
				{@render filesystemActions(target, node.libraryId, node.modelCount > 0, () => handleDeleteFolder(node))}
			{/if}
		{/if}
	</ContextMenu>
{/if}
