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
	import LucideFilePlus from '~icons/lucide/file-plus';
	import LucideFolderPlus from '~icons/lucide/folder-plus';
	import LucideSearch from '~icons/lucide/search';
	import LucideChevronsDownUp from '~icons/lucide/chevrons-down-up';
	import LucideChevronsUpDown from '~icons/lucide/chevrons-up-down';
	import LucideRotateCw from '~icons/lucide/rotate-cw';

	interface Props {
		style?: string;
	}

	let { style = '' }: Props = $props();

	let newModelOpen = $state(false);
	let newModelLibraryId = $state<string | undefined>(undefined);
	let renameModelTarget = $state<ModelInfo | null>(null);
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
		return keys.every((k) => Boolean(studio.collapsedFolders[k]));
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
					<button
						type="button"
						class="btn btn-square btn-ghost btn-xs"
						class:text-primary={studio.searchOpen}
						class:bg-base-200={studio.searchOpen}
						title={studio.searchOpen ? 'Close search (Esc)' : 'Search models (Ctrl/Cmd+K)'}
						aria-label={studio.searchOpen ? 'Close search' : 'Search models'}
						aria-pressed={studio.searchOpen}
						onclick={toggleSearch}
					>
						<LucideSearch class="h-3.5 w-3.5" aria-hidden="true" />
					</button>

					<button
						type="button"
						class="btn btn-square btn-ghost btn-xs"
						title="New Model"
						aria-label="New Model"
						onclick={() => openNewModel()}
					>
						<LucideFilePlus class="h-3.5 w-3.5" aria-hidden="true" />
					</button>
				{/if}

				{#if hasExpandable && !studio.searchQuery.trim()}
					<button
						type="button"
						class="btn btn-square btn-ghost btn-xs"
						title={allCollapsed ? 'Expand all folders' : 'Collapse all folders'}
						aria-label={allCollapsed ? 'Expand all folders' : 'Collapse all folders'}
						onclick={() => (allCollapsed ? studio.expandAllFolders() : studio.collapseAllFolders())}
					>
						{#if allCollapsed}
							<LucideChevronsUpDown class="h-3.5 w-3.5" aria-hidden="true" />
						{:else}
							<LucideChevronsDownUp class="h-3.5 w-3.5" aria-hidden="true" />
						{/if}
					</button>
				{/if}

				<button
					type="button"
					class="btn btn-square btn-ghost btn-xs"
					title="Refresh libraries & models"
					aria-label="Refresh libraries and models"
					disabled={studio.modelsLoading}
					onclick={() => studio.refreshModels()}
				>
					<LucideRotateCw
						class="h-3.5 w-3.5 {studio.modelsLoading ? 'animate-spin' : ''}"
						aria-hidden="true"
					/>
				</button>

				<button
					type="button"
					class="btn btn-square btn-ghost btn-xs"
					title="Manage libraries"
					aria-label="Manage libraries"
					onclick={() => (studio.librariesOpen = true)}
				>
					<LucideFolderPlus class="h-3.5 w-3.5" aria-hidden="true" />
				</button>
			</div>
		</div>
		{#if studio.hasLibraries && studio.searchOpen}
			<input
				id="model-search-input"
				bind:this={searchInputEl}
				type="search"
				aria-label="Filter models and folders"
				bind:value={studio.searchQuery}
				onkeydown={handleSearchKeydown}
				placeholder={studio.config.libraries.length > 1
					? 'Filter libraries, folders, models...'
					: 'Filter models & folders...'}
				title="Add is:component or is:spec to filter by role"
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
/>

<NewModelModal open={newModelOpen} initialLibraryId={newModelLibraryId} onClose={closeNewModel} />

<RenameModelModal
	open={renameModelTarget !== null}
	model={renameModelTarget}
	onClose={() => (renameModelTarget = null)}
/>
