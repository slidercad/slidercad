<script lang="ts">
	import { tick } from 'svelte';
	import type { TreeFolderNode } from '../lib/modelTree';
	import { studio } from '../lib/studioState.svelte';
	import type { ModelInfo } from '../lib/types';
	import Alert from './Alert.svelte';
	import ExplorerContextMenu, { type ExplorerContextTarget } from './ExplorerContextMenu.svelte';
	import ModelTreeNodes from './ModelTreeNodes.svelte';
	import NewModelModal from './NewModelModal.svelte';
	import RenameModelModal from './RenameModelModal.svelte';
	import EditModelTagsModal from './EditModelTagsModal.svelte';
	import LucideFilePlus from '~icons/lucide/file-plus';
	import LucideFolderPlus from '~icons/lucide/folder-plus';
	import LucideSearch from '~icons/lucide/search';
	import LucideChevronsDownUp from '~icons/lucide/chevrons-down-up';
	import LucideChevronsUpDown from '~icons/lucide/chevrons-up-down';
	import LucideRotateCw from '~icons/lucide/rotate-cw';
	import IconButton from './IconButton.svelte';
	import NoticeDot from './NoticeDot.svelte';

	interface Props {
		style?: string;
	}

	let { style = '' }: Props = $props();

	let newModelOpen = $state(false);
	let newModelLibraryId = $state<string | undefined>(undefined);
	let renameModelTarget = $state<ModelInfo | null>(null);
	let editTagsTarget = $state<ModelInfo | null>(null);
	let searchInputEl: HTMLInputElement | undefined = $state();
	let treeScrollEl: HTMLDivElement | undefined = $state();
	let contextMenu = $state<{
		open: boolean;
		x: number;
		y: number;
		target: ExplorerContextTarget | null;
	}>({ open: false, x: 0, y: 0, target: null });

	$effect(() => {
		if (!studio.hasLibraries && (studio.searchOpen || studio.searchQuery)) {
			studio.searchOpen = false;
			studio.searchQuery = '';
		}
	});

	$effect(() => {
		const req = studio.explorerRevealRequest;
		if (!req) return;
		void tick().then(() => {
			if (!treeScrollEl) return;
			for (const btn of treeScrollEl.querySelectorAll<HTMLElement>('button[data-model-id]')) {
				if (btn.dataset.modelId === req.modelId) {
					btn.scrollIntoView({ block: 'nearest' });
					break;
				}
			}
		});
	});

	let hasExpandable = $derived(studio.expandableFolderKeys.length > 0);
	let allCollapsed = $derived.by(() => {
		const keys = studio.expandableFolderKeys;
		if (keys.length === 0) return false;
		return keys.every((k) => studio.isFolderCollapsed(k));
	});

	function openNewModel(libraryId?: string) {
		newModelLibraryId = libraryId;
		newModelOpen = true;
	}

	function closeNewModel() {
		newModelOpen = false;
		newModelLibraryId = undefined;
	}

	function handleModelContextMenu(event: MouseEvent, model: ModelInfo) {
		contextMenu = {
			open: true,
			x: event.clientX,
			y: event.clientY,
			target: { kind: 'model', model },
		};
	}

	function handleLibraryContextMenu(event: MouseEvent, node: TreeFolderNode) {
		contextMenu = {
			open: true,
			x: event.clientX,
			y: event.clientY,
			target: { kind: 'library', node },
		};
	}

	function closeContextMenu() {
		if (!contextMenu.open) return;
		contextMenu = { ...contextMenu, open: false };
	}

	function toggleSearch() {
		if (studio.searchOpen) {
			studio.searchQuery = '';
			studio.searchOpen = false;
			return;
		}
		studio.searchOpen = true;
		void tick().then(() => {
			searchInputEl?.focus();
		});
	}

	function handleSearchKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			event.preventDefault();
			studio.searchQuery = '';
			studio.searchOpen = false;
		}
	}
</script>

<section id="models-pane" class="flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-base-100" {style}>
	<div class="nav-pane__header shrink-0 space-y-2 border-b border-base-300/70">
		<div class="flex min-h-6 items-center justify-between gap-1">
			<span class="truncate text-xs font-semibold tracking-wider uppercase opacity-70"> Explorer </span>
			<div class="flex shrink-0 items-center gap-0.5">
				{#if studio.hasLibraries}
					<IconButton
						icon={LucideSearch}
						label={studio.searchOpen ? 'Close search' : 'Search models'}
						title={studio.searchOpen ? 'Close search (Esc)' : 'Search models (Ctrl/Cmd+K)'}
						pressed={studio.searchOpen}
						class={studio.searchOpen ? 'bg-base-200 text-primary' : ''}
						onclick={toggleSearch}
					/>

					<IconButton icon={LucideFilePlus} label="New Model" onclick={() => openNewModel()} />
				{/if}

				{#if hasExpandable && !studio.searchQuery.trim()}
					<IconButton
						label={allCollapsed ? 'Expand all folders' : 'Collapse all folders'}
						onclick={() => (allCollapsed ? studio.expandAllFolders() : studio.collapseAllFolders())}
					>
						{#if allCollapsed}
							<LucideChevronsUpDown aria-hidden="true" />
						{:else}
							<LucideChevronsDownUp aria-hidden="true" />
						{/if}
					</IconButton>
				{/if}

				<IconButton
					label="Refresh libraries and models"
					title="Refresh libraries & models"
					disabled={studio.modelsLoading}
					onclick={() => studio.refreshModels()}
				>
					<LucideRotateCw class={studio.modelsLoading ? 'animate-spin' : ''} aria-hidden="true" />
				</IconButton>

				<IconButton
					label="Manage libraries"
					title={studio.hasMissingRequires
						? 'Manage libraries (a library needs another library)'
						: studio.hasLibraryUpdates
							? 'Manage libraries (library update available)'
							: 'Manage libraries'}
					onclick={() => studio.openManageLibraries()}
				>
					{#if studio.hasLibraryUpdates || studio.hasMissingRequires}
						<NoticeDot />
					{/if}
					<LucideFolderPlus aria-hidden="true" />
				</IconButton>
			</div>
		</div>
		{#if studio.hasLibraries}
			<div class="flex items-center justify-between gap-2 text-2xs">
				<span class="opacity-60">Browse by</span>
				<div class="join" role="group" aria-label="Browse models by">
					<button
						type="button"
						class="btn join-item h-5 min-h-0 px-2 text-2xs font-medium btn-xs {studio.browseMode
						=== 'folder'
							? 'btn-primary'
							: 'border-base-300 btn-ghost'}"
						aria-pressed={studio.browseMode === 'folder'}
						onclick={() => studio.setBrowseMode('folder')}
					>
						Folder
					</button>
					<button
						type="button"
						class="btn join-item h-5 min-h-0 px-2 text-2xs font-medium btn-xs {studio.browseMode === 'tag'
							? 'btn-primary'
							: 'border-base-300 btn-ghost'}"
						aria-pressed={studio.browseMode === 'tag'}
						onclick={() => studio.setBrowseMode('tag')}
					>
						Tag
					</button>
				</div>
			</div>
		{/if}
		{#if studio.hasLibraries && studio.searchOpen}
			<input
				id="model-search-input"
				bind:this={searchInputEl}
				type="search"
				aria-label="Filter models, tags, and folders"
				bind:value={studio.searchQuery}
				onkeydown={handleSearchKeydown}
				placeholder={studio.config.libraries.length > 1
					? 'Filter libraries, models, tags...'
					: 'Filter models, tags, folders...'}
				title="Supports tag:<name>, is:component, is:spec, is:model, is:preset"
				class="input-bordered input w-full input-xs"
			/>
		{/if}
	</div>

	<div class="flex-1 overflow-y-auto" bind:this={treeScrollEl}>
		{#if !studio.hasLibraries}
			<div class="nav-pane__notice text-xs opacity-60">No model libraries configured yet.</div>
		{:else if studio.modelsError}
			<div class="nav-pane__notice">
				<Alert variant="error" compact>{studio.modelsError}</Alert>
			</div>
		{:else if studio.modelsLoading && studio.models.length === 0}
			<div class="nav-pane__notice text-xs opacity-60">Loading models...</div>
		{:else if studio.modelTree.length === 0}
			<div class="nav-pane__notice space-y-2 text-xs opacity-60">
				<div>
					No models found{#if studio.searchQuery.trim()}
						matching "{studio.searchQuery.trim()}"{/if}.
				</div>
				{#if !studio.searchQuery.trim()}
					<button type="button" class="btn btn-outline btn-xs" onclick={() => openNewModel()}>
						+ New Model
					</button>
				{/if}
			</div>
		{:else}
			<ModelTreeNodes
				nodes={studio.modelTree}
				onModelContextMenu={handleModelContextMenu}
				onLibraryContextMenu={handleLibraryContextMenu}
			/>
		{/if}
	</div>
</section>

<ExplorerContextMenu
	open={contextMenu.open}
	x={contextMenu.x}
	y={contextMenu.y}
	target={contextMenu.target}
	onClose={closeContextMenu}
	onNewModel={(libId) => openNewModel(libId)}
	onRenameModel={(model) => (renameModelTarget = model)}
	onEditTags={(model) => (editTagsTarget = model)}
/>

<NewModelModal open={newModelOpen} initialLibraryId={newModelLibraryId} onClose={closeNewModel} />

<RenameModelModal
	open={renameModelTarget !== null}
	model={renameModelTarget}
	onClose={() => (renameModelTarget = null)}
/>

<EditModelTagsModal open={editTagsTarget !== null} model={editTagsTarget} onClose={() => (editTagsTarget = null)} />
