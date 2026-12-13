<script lang="ts">
	import { tick } from 'svelte';
	import type { ExplorerRole, TreeFolderNode } from '../lib/modelTree';
	import { studio } from '../lib/studioState.svelte';
	import type { ModelInfo } from '../lib/types';
	import Alert from './Alert.svelte';
	import ExplorerContextMenu, { type ExplorerContextTarget } from './ExplorerContextMenu.svelte';
	import ModelTreeNodes from './ModelTreeNodes.svelte';
	import NewModelModal from './NewModelModal.svelte';
	import RenameModelModal from './RenameModelModal.svelte';
	import EditModelTagsModal from './EditModelTagsModal.svelte';
	import LucideArrowDownAZ from '~icons/lucide/arrow-down-a-z';
	import LucideArrowDownWideNarrow from '~icons/lucide/arrow-down-wide-narrow';
	import LucideBox from '~icons/lucide/box';
	import LucideComponent from '~icons/lucide/component';
	import LucideFilePlus from '~icons/lucide/file-plus';
	import LucideFolderPlus from '~icons/lucide/folder-plus';
	import LucideListFilter from '~icons/lucide/list-filter';
	import LucideSearch from '~icons/lucide/search';
	import LucideTable2 from '~icons/lucide/table-2';
	import LucideChevronsDownUp from '~icons/lucide/chevrons-down-up';
	import LucideChevronsUpDown from '~icons/lucide/chevrons-up-down';
	import LucideRotateCw from '~icons/lucide/rotate-cw';
	import IconButton from './IconButton.svelte';
	import NoticeDot from './NoticeDot.svelte';
	import XIcon from './XIcon.svelte';

	const TAG_HEIGHT_STORAGE_KEY = 'slidercad-explorer-tag-height';

	const ROLE_META: Record<ExplorerRole, { label: string; icon: typeof LucideBox; iconClass: string }> = {
		model: { label: 'Models', icon: LucideBox, iconClass: 'text-primary' },
		component: { label: 'Components', icon: LucideComponent, iconClass: 'text-secondary/90' },
		spec: { label: 'Specs', icon: LucideTable2, iconClass: 'text-accent/85' },
	};

	function loadTagBarHeight(): number | null {
		try {
			const raw = localStorage.getItem(TAG_HEIGHT_STORAGE_KEY);
			if (!raw) return null;
			const parsed = Number(raw);
			return Number.isFinite(parsed) && parsed >= 28 ? parsed : null;
		} catch {
			return null;
		}
	}

	function saveTagBarHeight(height: number | null) {
		try {
			if (height === null) {
				localStorage.removeItem(TAG_HEIGHT_STORAGE_KEY);
			} else {
				localStorage.setItem(TAG_HEIGHT_STORAGE_KEY, String(Math.round(height)));
			}
		} catch {
			// ignore storage errors
		}
	}

	interface Props {
		style?: string;
	}

	let { style = '' }: Props = $props();

	let newModelOpen = $state(false);
	let newModelLibraryId = $state<string | undefined>(undefined);
	let renameModelTarget = $state<ModelInfo | null>(null);
	let editTagsTarget = $state<ModelInfo | null>(null);
	let sidebarEl: HTMLElement | undefined = $state();
	let searchInputEl: HTMLInputElement | undefined = $state();
	let tagBarEl: HTMLDivElement | undefined = $state();
	let treeScrollEl: HTMLDivElement | undefined = $state();
	let tagBarMaxHeightPx = $state<number | null>(loadTagBarHeight());
	let draggingTagSplitter = $state(false);
	let contextMenu = $state<{
		open: boolean;
		x: number;
		y: number;
		target: ExplorerContextTarget | null;
	}>({ open: false, x: 0, y: 0, target: null });

	$effect(() => {
		if (
			!studio.hasLibraries
			&& (studio.searchOpen || studio.searchQuery || studio.filterDrawerOpen || studio.hasActiveFilterDrawer)
		) {
			studio.searchOpen = false;
			studio.searchQuery = '';
			studio.filterDrawerOpen = false;
			studio.clearFilterDrawer();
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
			if (studio.searchQuery) {
				studio.searchQuery = '';
			} else {
				studio.searchOpen = false;
			}
		}
	}

	function startTagResizeDrag(evt: PointerEvent) {
		evt.preventDefault();
		const target = evt.currentTarget as HTMLElement;
		target.setPointerCapture(evt.pointerId);
		draggingTagSplitter = true;
		const startY = evt.clientY;
		const startHeight = tagBarEl ? tagBarEl.getBoundingClientRect().height : (tagBarMaxHeightPx ?? 112);
		const minH = 28;
		const maxH = Math.max(96, Math.floor((sidebarEl?.getBoundingClientRect().height ?? 500) * 0.55));

		const onMove = (e: PointerEvent) => {
			const next = Math.max(minH, Math.min(maxH, startHeight + (e.clientY - startY)));
			tagBarMaxHeightPx = next;
		};

		const onUp = () => {
			draggingTagSplitter = false;
			target.removeEventListener('pointermove', onMove);
			target.removeEventListener('pointerup', onUp);
			target.removeEventListener('pointercancel', onUp);
			saveTagBarHeight(tagBarMaxHeightPx);
		};

		target.addEventListener('pointermove', onMove);
		target.addEventListener('pointerup', onUp);
		target.addEventListener('pointercancel', onUp);
	}

	function resetTagBarHeight() {
		tagBarMaxHeightPx = null;
		saveTagBarHeight(null);
	}

	let hasTagContent = $derived(studio.explorerTags.tags.length > 0 || studio.explorerTags.untaggedCount > 0);
	let activeSummaryChipCount = $derived(
		studio.selectedRoles.length + (studio.filterUntagged ? 1 : studio.selectedTagSlugs.length),
	);
</script>

<section
	id="models-pane"
	bind:this={sidebarEl}
	class="flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-base-100"
	{style}
>
	<div class="nav-pane__header shrink-0 space-y-2 border-b border-base-300/70">
		<div class="flex min-h-6 items-center justify-between gap-1">
			<span class="truncate text-xs font-semibold tracking-wider uppercase opacity-70"> Explorer </span>
			<div class="flex shrink-0 items-center gap-0.5">
				{#if studio.hasLibraries}
					<IconButton
						icon={LucideSearch}
						label={studio.searchOpen ? 'Close search & filters' : 'Search & filter models'}
						title={studio.searchOpen
							? 'Close search & filters (Esc)'
							: 'Search & filter models (Ctrl/Cmd+F)'}
						pressed={studio.searchOpen || studio.hasActiveFilterDrawer}
						class={studio.searchOpen || studio.hasActiveFilterDrawer ? 'bg-base-200 text-primary' : ''}
						onclick={toggleSearch}
					/>

					<IconButton icon={LucideFilePlus} label="New Model" onclick={() => openNewModel()} />
				{/if}

				{#if hasExpandable && !studio.isFiltering}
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
		{#if studio.hasLibraries && studio.searchOpen}
			<div class="flex items-center gap-1">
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
					class="input-bordered input min-w-0 flex-1 input-xs"
				/>
				<IconButton
					icon={LucideListFilter}
					label={studio.filterDrawerOpen ? 'Hide type & tag filters' : 'Show type & tag filters'}
					title={studio.filterDrawerOpen ? 'Hide type & tag filters' : 'Show type & tag filters'}
					pressed={studio.filterDrawerOpen || studio.hasActiveFilterDrawer}
					class={studio.filterDrawerOpen || studio.hasActiveFilterDrawer ? 'bg-base-200 text-primary' : ''}
					onclick={() => {
						studio.filterDrawerOpen = !studio.filterDrawerOpen;
					}}
				/>
			</div>
		{/if}
		{#if studio.hasLibraries && !(studio.searchOpen && studio.filterDrawerOpen) && studio.hasActiveFilterDrawer}
			<div class="explorer-tag-bar" role="group" aria-label="Active filters">
				{#each studio.selectedRoles as role (role)}
					{@const meta = ROLE_META[role]}
					{@const RoleIcon = meta.icon}
					<button
						type="button"
						class="explorer-tag-chip explorer-tag-chip--active"
						title="Remove filter"
						onclick={() => studio.toggleRoleFilter(role)}
					>
						<RoleIcon class="h-3 w-3 shrink-0" aria-hidden="true" />
						<span>{meta.label}</span>
						<XIcon class="h-2.5 w-2.5 shrink-0" />
					</button>
				{/each}
				{#if studio.filterUntagged}
					<button
						type="button"
						class="explorer-tag-chip explorer-tag-chip--active"
						title="Remove filter"
						onclick={() => studio.toggleUntaggedFilter()}
					>
						<span>Untagged</span>
						<XIcon class="h-2.5 w-2.5 shrink-0" />
					</button>
				{:else}
					{#each studio.explorerTags.tags.filter((t) => t.selected) as tag (tag.slug)}
						<button
							type="button"
							class="explorer-tag-chip explorer-tag-chip--active"
							title="Remove filter"
							onclick={() => studio.toggleTagFilter(tag.slug)}
						>
							<span>{tag.label}</span>
							<XIcon class="h-2.5 w-2.5 shrink-0" />
						</button>
					{/each}
				{/if}
				{#if activeSummaryChipCount > 1}
					<button type="button" class="explorer-tag-bar__clear" onclick={() => studio.clearFilterDrawer()}>
						Clear
					</button>
				{/if}
			</div>
		{/if}
	</div>

	{#if studio.hasLibraries && studio.searchOpen && studio.filterDrawerOpen}
		<div
			class="explorer-filter-drawer shrink-0"
			class:border-b={!hasTagContent}
			class:border-base-300={!hasTagContent}
		>
			{#if studio.availableRoles.length > 1}
				<div class="explorer-filter-drawer__roles" role="group" aria-label="Filter by type">
					{#each studio.availableRoles as role (role)}
						{@const meta = ROLE_META[role]}
						{@const RoleIcon = meta.icon}
						{@const active = studio.selectedRoles.includes(role)}
						<button
							type="button"
							class="explorer-tag-chip"
							class:explorer-tag-chip--active={active}
							aria-pressed={active}
							onclick={() => studio.toggleRoleFilter(role)}
						>
							<RoleIcon class="h-3 w-3 shrink-0 {active ? '' : meta.iconClass}" aria-hidden="true" />
							<span>{meta.label}</span>
						</button>
					{/each}
				</div>
			{/if}

			<div class="explorer-filter-drawer__bar">
				<span class="explorer-filter-drawer__heading">Tags</span>
				<div class="flex items-center gap-1">
					{#if studio.hasActiveFilterDrawer}
						<button
							type="button"
							class="explorer-tag-bar__clear"
							onclick={() => studio.clearFilterDrawer()}
						>
							Clear
						</button>
					{/if}
					{#if studio.explorerTags.tags.length > 1}
						<button
							type="button"
							class="explorer-tag-bar__sort"
							aria-label={studio.tagSort === 'alpha'
								? 'Sorted alphabetically (switch to count)'
								: 'Sorted by count (switch to alphabetical)'}
							title={studio.tagSort === 'alpha'
								? 'Sorted A–Z · Click to sort by count'
								: 'Sorted by count · Click to sort A–Z'}
							onclick={() => studio.toggleTagSort()}
						>
							{#if studio.tagSort === 'alpha'}
								<LucideArrowDownAZ class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
							{:else}
								<LucideArrowDownWideNarrow class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
							{/if}
						</button>
					{/if}
				</div>
			</div>

			{#if !hasTagContent}
				<p class="hint">
					{studio.searchQuery.trim() !== '' || studio.hasActiveRoleFilter
						? 'No matching tags.'
						: 'No tags yet.'}
				</p>
			{:else}
				<div
					class="explorer-tag-bar"
					bind:this={tagBarEl}
					style:max-height={tagBarMaxHeightPx !== null ? `${tagBarMaxHeightPx}px` : undefined}
					role="group"
					aria-label="Filter by tags"
				>
					{#each studio.explorerTags.tags as tag (tag.slug)}
						<button
							type="button"
							class="explorer-tag-chip"
							class:explorer-tag-chip--active={tag.selected}
							class:explorer-tag-chip--empty={!tag.selected && tag.count === 0}
							aria-pressed={tag.selected}
							disabled={!tag.selected && tag.count === 0}
							title={!tag.selected && tag.count === 0 ? 'No models match with selected tags' : undefined}
							onclick={() => studio.toggleTagFilter(tag.slug)}
						>
							<span>{tag.label}</span>
							<span class="explorer-tag-chip__count">{tag.count}</span>
						</button>
					{/each}
					{#if studio.explorerTags.untaggedCount > 0}
						<button
							type="button"
							class="explorer-tag-chip"
							class:explorer-tag-chip--active={studio.filterUntagged}
							aria-pressed={studio.filterUntagged}
							onclick={() => studio.toggleUntaggedFilter()}
						>
							<span>Untagged</span>
							<span class="explorer-tag-chip__count">{studio.explorerTags.untaggedCount}</span>
						</button>
					{/if}
				</div>
			{/if}
		</div>
		{#if hasTagContent}
			<div
				class="splitter splitter-h"
				class:dragging={draggingTagSplitter}
				role="separator"
				aria-orientation="horizontal"
				aria-label="Resize tag filter area"
				title="Drag to resize tags · Double-click to reset"
				onpointerdown={startTagResizeDrag}
				ondblclick={resetTagBarHeight}
			></div>
		{/if}
	{/if}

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
				{#if studio.isFiltering}
					<div>
						No models match the current filter{#if studio.searchQuery.trim()}
							("{studio.searchQuery.trim()}"){/if}.
					</div>
					<button type="button" class="btn btn-outline btn-xs" onclick={() => studio.clearExplorerFilters()}>
						Clear filters
					</button>
				{:else}
					<div>No models found.</div>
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
