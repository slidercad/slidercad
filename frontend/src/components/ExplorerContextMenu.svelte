<script module lang="ts">
	import type { TreeFolderNode } from '../lib/modelTree';
	import type { ModelInfo, PresetSummary } from '../lib/types';

	export type ExplorerContextTarget =
		| { kind: 'model'; model: ModelInfo }
		| { kind: 'preset'; model: ModelInfo; preset: PresetSummary }
		/** A library, or a folder in one. */
		| { kind: 'folder'; node: TreeFolderNode };
</script>

<script lang="ts">
	import { copyText } from '../lib/clipboard';
	import { errorMessage } from '../lib/errors';
	import { isModelRenderable } from '../lib/modelTree';
	import { revealActionLabel } from '../lib/paths';
	import { BASE_PRESET_KEY } from '../lib/presetSelection';
	import { studio, type PresetAction } from '../lib/studioState.svelte';
	import LucideBadgeCheck from '~icons/lucide/badge-check';
	import LucideArrowDownToLine from '~icons/lucide/arrow-down-to-line';
	import LucideBookOpen from '~icons/lucide/book-open';
	import LucideCode from '~icons/lucide/code';
	import LucideCopy from '~icons/lucide/copy';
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
		onEditTags?: (model: ModelInfo) => void;
	}

	let { open, x, y, target, onClose, onNewModel, onNewFolder, onRenameModel, onEditTags }: Props = $props();

	const READ_ONLY_TITLE = 'This library is read-only. Turn that off in Manage Libraries to change it.';
	const LOCKED_PRESET_TITLE = `This preset is part of the library. ${READ_ONLY_TITLE}`;

	let revealLabel = $derived(revealActionLabel(studio.os));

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

{#if target}
	<ContextMenu
		{open}
		{x}
		{y}
		label={target.kind === 'model'
			? `Actions for ${target.model.name}`
			: target.kind === 'preset'
				? `Actions for preset ${target.preset.label}`
				: `Actions for ${target.node.nodeType === 'library' ? 'library' : 'folder'} ${target.node.label}`}
		{onClose}
	>
		{#if target.kind === 'model'}
			{@const model = target.model}
			{@const filePath = model.path}
			{@const isActive = studio.activeModelId === model.id}
			{@const isError = Boolean(model.parse_error)}
			{@const isRenderable = isModelRenderable(model)}

			<MenuItem icon={LucideBookOpen} label="View README" onclick={() => handleViewModelReadme(model.id)} />

			{#if studio.hasDesktop && filePath}
				<MenuItem icon={LucideCode} label="Open in Editor" onclick={() => handleOpenInEditor(filePath)} />

				<MenuItem icon={LucideFolderOpen} label={revealLabel} onclick={() => handleRevealPath(filePath)} />
			{/if}

			{#if filePath}
				<MenuItem icon={LucideCopy} label="Copy Path" onclick={() => handleCopyPath(filePath)} />
			{/if}

			<MenuItem
				icon={LucidePenLine}
				label="Rename…"
				disabled={studio.readOnlyLibraryIds.has(model.library_id)}
				title={studio.readOnlyLibraryIds.has(model.library_id) ? READ_ONLY_TITLE : undefined}
				onclick={() => handleRenameModel(model)}
			/>

			<MenuItem icon={LucideTag} label="Edit Tags…" onclick={() => handleEditTags(model)} />

			{#if model.parametric !== false && !isError}
				<MenuItem
					icon={LucideSlidersHorizontal}
					label="Manage Presets…"
					onclick={() => handleManagePresets(model)}
				/>
			{/if}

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
				label="Rename…"
				disabled={locked}
				title={lockedTitle}
				onclick={() => handlePresetAction(model, preset, 'rename')}
			/>

			<MenuItem
				icon={LucideTag}
				label="Edit Tags…"
				disabled={locked}
				title={lockedTitle}
				onclick={() => handlePresetAction(model, preset, 'tags')}
			/>

			<!-- A user preset's changes to a library preset carry the user's own verification. -->
			<MenuItem
				icon={LucideBadgeCheck}
				label="Set Verification…"
				disabled={locked && !preset.user_layer}
				title={preset.user_layer ? undefined : lockedTitle}
				onclick={() => handlePresetAction(model, preset, 'verify')}
			/>

			{#if preset.user_layer}
				<MenuItem
					icon={LucideHistory}
					label="Revert to Library Preset…"
					title="Remove your customizations to this preset"
					onclick={() => handlePresetAction(model, preset, 'revert')}
				/>
			{/if}

			{#if studio.canMoveToLibrary(model, preset)}
				<MenuItem
					icon={LucideFolderInput}
					label="Move to Library Preset…"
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
				label="Manage Presets…"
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
				<div class="my-1 border-t border-base-300" role="separator"></div>
				<MenuItem
					icon={LucideDownload}
					label="Export…"
					disabled={Boolean(model.parse_error)}
					onclick={() => void handleExportModel(model, preset.key)}
				/>
			{/if}

			{#if !isBase}
				<div class="my-1 border-t border-base-300" role="separator"></div>
				<MenuItem
					icon={TrashIcon}
					label="Delete…"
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
				label="Create New…"
				disabled={studio.readOnlyLibraryIds.has(node.libraryId)}
				title={studio.readOnlyLibraryIds.has(node.libraryId) ? READ_ONLY_TITLE : undefined}
				onclick={() => handleNewModel(node)}
			/>

			<MenuItem
				icon={LucideFolderPlus}
				label="New Folder…"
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

			{#if isLibrary}
				<MenuItem icon={LucideRotateCw} label="Refresh Libraries" onclick={handleRefreshLibraries} />
			{:else}
				{@const readOnly = studio.readOnlyLibraryIds.has(node.libraryId)}
				<!-- Server mode has no trash to move a folder with models in it to. -->
				{@const noTrash = !studio.hasDesktop && node.modelCount > 0}
				<div class="my-1 border-t border-base-300" role="separator"></div>
				<MenuItem
					icon={TrashIcon}
					label="Delete…"
					disabled={readOnly || noTrash}
					title={readOnly ? READ_ONLY_TITLE : noTrash ? 'Desktop only' : undefined}
					onclick={() => handleDeleteFolder(node)}
				/>
			{/if}
		{/if}
	</ContextMenu>
{/if}
