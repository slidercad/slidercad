<script lang="ts">
	import { tick } from 'svelte';
	import type { MovableItem } from '../lib/explorerDrag';
	import type { ExplorerRole } from '../lib/modelTree';
	import { scrollOffset } from '../lib/scrollOffset';
	import { readStored, writeStored } from '../lib/storage';
	import { studio } from '../lib/studioState.svelte';
	import type { ModelInfo } from '../lib/types';
	import Alert from './Alert.svelte';
	import CollapseAllButton from './CollapseAllButton.svelte';
	import ExplorerContextMenu, { type ExplorerContextTarget } from './ExplorerContextMenu.svelte';
	import ModelTreeNodes from './ModelTreeNodes.svelte';
	import AgentPromptModal from './AgentPromptModal.svelte';
	import LibraryReadmeModal from './LibraryReadmeModal.svelte';
	import NewModelModal from './NewModelModal.svelte';
	import NewFolderModal from './NewFolderModal.svelte';
	import DeleteFolderModal from './DeleteFolderModal.svelte';
	import ReadOnlyChangeNotice from './ReadOnlyChangeNotice.svelte';
	import CopyItemModal, { type CopyableItem } from './CopyItemModal.svelte';
	import DeleteItemModal from './DeleteItemModal.svelte';
	import MoveItemModal from './MoveItemModal.svelte';
	import RenameItemModal from './RenameItemModal.svelte';
	import RenameModelModal from './RenameModelModal.svelte';
	import DeletePresetModal from './DeletePresetModal.svelte';
	import EditTagsModal from './EditTagsModal.svelte';
	import RenamePresetModal from './RenamePresetModal.svelte';
	import MovePresetModal from './MovePresetModal.svelte';
	import RevertPresetModal from './RevertPresetModal.svelte';
	import { normalizeTags } from '../lib/tags';
	import LucideArrowDownAZ from '~icons/lucide/arrow-down-a-z';
	import LucideArrowDownWideNarrow from '~icons/lucide/arrow-down-wide-narrow';
	import LucideBox from '~icons/lucide/box';
	import LucideComponent from '~icons/lucide/component';
	import LucideFileCode2 from '~icons/lucide/file-code-2';
	import LucideFilePlus from '~icons/lucide/file-plus';
	import LucideFolderPlus from '~icons/lucide/folder-plus';
	import LucideListFilter from '~icons/lucide/list-filter';
	import LucideTable2 from '~icons/lucide/table-2';
	import LucideRotateCw from '~icons/lucide/rotate-cw';
	import IconButton from './IconButton.svelte';
	import NoticeDot from './NoticeDot.svelte';
	import Pane from './Pane.svelte';
	import Splitter from './Splitter.svelte';
	import XIcon from './XIcon.svelte';

	const TAG_HEIGHT_STORAGE_KEY = 'slidercad-explorer-tag-height';

	const ROLE_META: Record<ExplorerRole, { label: string; icon: typeof LucideBox; iconClass: string }> = {
		model: { label: 'Models', icon: LucideBox, iconClass: 'text-primary-text' },
		component: { label: 'Components', icon: LucideComponent, iconClass: 'text-secondary-text' },
		spec: { label: 'Specs', icon: LucideTable2, iconClass: 'text-accent-text' },
	};

	function loadTagBarHeight(): number | null {
		const stored = Number(readStored(TAG_HEIGHT_STORAGE_KEY));
		return Number.isFinite(stored) && stored >= 28 ? stored : null;
	}

	function saveTagBarHeight(height: number | null) {
		writeStored(TAG_HEIGHT_STORAGE_KEY, height === null ? null : String(Math.round(height)));
	}

	let newModelOpen = $state(false);
	let newModelLibraryId = $state<string | undefined>(undefined);
	let newModelFolder = $state('');
	/** Where the New Folder dialog makes its folder; closed while there is nowhere. */
	let newFolderTarget = $state<{ libraryId: string; parent: string } | null>(null);
	let renameModelTarget = $state<ModelInfo | null>(null);
	let renameItemTarget = $state.raw<MovableItem | null>(null);
	let copyItemTarget = $state.raw<CopyableItem | null>(null);
	let editTagsTarget = $state<ModelInfo | null>(null);
	let editTagsReadOnly = $derived(
		Boolean(editTagsTarget && studio.readOnlyLibraryIds.has(editTagsTarget.library_id)),
	);
	let editTagsValue = $derived(editTagsTarget ? studio.editableModelTags(editTagsTarget) : { tags: [], locked: [] });
	// A preset's tags are edited from the Explorer's preset menu, through the same dialog.
	let tagsPreset = $derived(studio.presetForAction('tags'));
	let sidebarEl: HTMLElement | undefined = $state();
	let searchInputEl: HTMLInputElement | undefined = $state();
	let tagBarEl: HTMLDivElement | undefined = $state();
	let treeScrollEl: HTMLDivElement | undefined = $state();
	let tagBarMaxHeightPx = $state<number | null>(loadTagBarHeight());
	let contextMenu = $state<{
		open: boolean;
		x: number;
		y: number;
		target: ExplorerContextTarget | null;
	}>({ open: false, x: 0, y: 0, target: null });

	$effect(() => {
		if (
			!studio.hasLibraries
			&& (studio.explorer.searchQuery
				|| studio.explorer.filterDrawerOpen
				|| studio.explorer.hasActiveFilterDrawer)
		) {
			studio.explorer.searchQuery = '';
			studio.explorer.filterDrawerOpen = false;
			studio.explorer.clearFilterDrawer();
		}
	});

	$effect(() => {
		const req = studio.explorer.revealRequest;
		if (!req) return;
		void tick().then(() => {
			if (!treeScrollEl) return;
			const [attribute, key] =
				'modelId' in req
					? ['data-model-id', req.modelId]
					: 'folderKey' in req
						? ['data-folder-key', req.folderKey]
						: ['data-helper-key', req.helperKey];
			treeScrollEl
				.querySelector(`button[${attribute}="${CSS.escape(key)}"]`)
				?.scrollIntoView({ block: 'nearest' });
		});
	});

	function openNewModel(libraryId?: string, folder = '') {
		newModelLibraryId = libraryId;
		newModelFolder = folder;
		newModelOpen = true;
	}

	function closeNewModel() {
		newModelOpen = false;
		newModelLibraryId = undefined;
	}

	function handleContextMenu(event: MouseEvent, target: ExplorerContextTarget) {
		contextMenu = { open: true, x: event.clientX, y: event.clientY, target };
	}

	function closeContextMenu() {
		if (!contextMenu.open) return;
		contextMenu = { ...contextMenu, open: false };
	}

	function handleSearchKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			event.preventDefault();
			if (studio.explorer.searchQuery) {
				studio.explorer.searchQuery = '';
			} else {
				searchInputEl?.blur();
			}
		}
	}

	/** Returns what sets the tag list's height from how far its divider has moved since. */
	function startTagResize(): (distance: number) => void {
		const startHeight = tagBarEl ? tagBarEl.getBoundingClientRect().height : (tagBarMaxHeightPx ?? 112);
		const minH = 28;
		const maxH = Math.max(96, Math.floor((sidebarEl?.getBoundingClientRect().height ?? 500) * 0.55));
		return (distance) => (tagBarMaxHeightPx = Math.max(minH, Math.min(maxH, startHeight + distance)));
	}

	function resetTagBarHeight() {
		tagBarMaxHeightPx = null;
		saveTagBarHeight(null);
	}

	let hasTagContent = $derived(studio.explorer.tags.tags.length > 0 || studio.explorer.tags.untaggedCount > 0);
	let activeSummaryChipCount = $derived(
		studio.explorer.selectedRoles.length
			+ (studio.explorer.filterUntagged ? 1 : studio.explorer.selectedTagSlugs.length),
	);
	// Dropping into the empty space below the tree lands in the last visible library's root.
	let tailDropLibrary = $derived.by(() => {
		const tree = studio.explorer.tree;
		const last = tree[tree.length - 1];
		return last?.kind === 'folder' && last.nodeType === 'library' && !last.error ? last : null;
	});
</script>

<Pane pane="explorer" id="models-pane" bind:element={sidebarEl}>
	{#snippet actions()}
		{#if studio.hasLibraries}
			<IconButton icon={LucideFilePlus} label="Create New" onclick={() => openNewModel()} />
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

		{#if studio.hasLibraries}
			<CollapseAllButton
				anyOpen={studio.explorer.hasExpandedTreeNodes}
				canExpand={studio.explorer.canExpandFolders}
				onCollapse={() => studio.explorer.collapseAll()}
				onExpand={() => studio.explorer.expandAllFolders()}
			/>
		{/if}
	{/snippet}
	{#snippet toolbar()}
		{#if studio.hasLibraries}
			<div class="flex items-center gap-1">
				<input
					id="model-search-input"
					bind:this={searchInputEl}
					type="search"
					aria-label="Filter models, tags, and folders"
					bind:value={studio.explorer.searchQuery}
					onkeydown={handleSearchKeydown}
					placeholder={studio.config.libraries.length > 1
						? 'Filter libraries, models, tags...'
						: 'Filter models, tags, folders...'}
					title="Search models, presets, and tags (Ctrl/Cmd+F · Supports tag:<name>, is:component, is:spec, is:model, is:preset, is:helper)"
					class="input-bordered input min-w-0 flex-1 input-xs"
				/>
				<IconButton
					icon={LucideListFilter}
					label={studio.explorer.filterDrawerOpen ? 'Hide filters' : 'Filter by type & tags'}
					title={studio.explorer.filterDrawerOpen ? 'Hide filters' : 'Filter by type & tags'}
					pressed={studio.explorer.filterDrawerOpen || studio.explorer.hasActiveFilterDrawer}
					class={studio.explorer.filterDrawerOpen || studio.explorer.hasActiveFilterDrawer
						? 'bg-base-content/10 text-primary-text'
						: ''}
					onclick={() => {
						studio.explorer.filterDrawerOpen = !studio.explorer.filterDrawerOpen;
					}}
				/>
			</div>
		{/if}
		{#if studio.hasLibraries && !studio.explorer.filterDrawerOpen && studio.explorer.hasActiveFilterDrawer}
			<div class="explorer-tag-bar" role="group" aria-label="Active filters">
				{#each studio.explorer.selectedRoles as role (role)}
					{@const meta = ROLE_META[role]}
					{@const RoleIcon = meta.icon}
					<button
						type="button"
						class="explorer-tag-chip explorer-tag-chip--active"
						title="Remove filter"
						onclick={() => studio.explorer.toggleRoleFilter(role)}
					>
						<RoleIcon class="h-3 w-3 shrink-0" aria-hidden="true" />
						<span>{meta.label}</span>
						<XIcon class="h-2.5 w-2.5 shrink-0" />
					</button>
				{/each}
				{#if studio.explorer.filterUntagged}
					<button
						type="button"
						class="explorer-tag-chip explorer-tag-chip--active"
						title="Remove filter"
						onclick={() => studio.explorer.toggleUntaggedFilter()}
					>
						<span>Untagged</span>
						<XIcon class="h-2.5 w-2.5 shrink-0" />
					</button>
				{:else}
					{#each studio.explorer.tags.tags.filter((t) => t.selected) as tag (tag.slug)}
						<button
							type="button"
							class="explorer-tag-chip explorer-tag-chip--active"
							title="Remove filter"
							onclick={() => studio.explorer.toggleTagFilter(tag.slug)}
						>
							<span>{tag.label}</span>
							<XIcon class="h-2.5 w-2.5 shrink-0" />
						</button>
					{/each}
				{/if}
				{#if activeSummaryChipCount > 1}
					<button
						type="button"
						class="explorer-tag-bar__clear"
						onclick={() => studio.explorer.clearFilterDrawer()}
					>
						Clear
					</button>
				{/if}
			</div>
		{/if}
	{/snippet}

	{#if studio.hasLibraries && studio.explorer.filterDrawerOpen}
		<div class="explorer-filter-drawer shrink-0" class:explorer-filter-drawer--resizable={hasTagContent}>
			{#if studio.explorer.availableRoles.length > 1 || studio.explorer.hasHelpers}
				<div class="explorer-filter-drawer__roles" role="group" aria-label="Filter by type">
					{#each studio.explorer.availableRoles.length > 1 ? studio.explorer.availableRoles : [] as role (role)}
						{@const meta = ROLE_META[role]}
						{@const RoleIcon = meta.icon}
						{@const active = studio.explorer.selectedRoles.includes(role)}
						<button
							type="button"
							class="explorer-tag-chip"
							class:explorer-tag-chip--active={active}
							aria-pressed={active}
							onclick={() => studio.explorer.toggleRoleFilter(role)}
						>
							<RoleIcon class="h-3 w-3 shrink-0 {active ? '' : meta.iconClass}" aria-hidden="true" />
							<span>{meta.label}</span>
						</button>
					{/each}
					{#if studio.explorer.hasHelpers}
						<button
							type="button"
							class="explorer-tag-chip"
							class:explorer-tag-chip--active={studio.explorer.showHelpers}
							aria-pressed={studio.explorer.showHelpers}
							title="List helpers too: Python files for models to import"
							onclick={() => studio.explorer.toggleShowHelpers()}
						>
							<LucideFileCode2 class="h-3 w-3 shrink-0" aria-hidden="true" />
							<span>Show helpers</span>
						</button>
					{/if}
				</div>
			{/if}

			<div class="explorer-filter-drawer__bar">
				<span class="explorer-filter-drawer__heading">Tags</span>
				<div class="flex items-center gap-1">
					{#if studio.explorer.hasActiveFilterDrawer}
						<button
							type="button"
							class="explorer-tag-bar__clear"
							onclick={() => studio.explorer.clearFilterDrawer()}
						>
							Clear
						</button>
					{/if}
					{#if studio.explorer.tags.tags.length > 1}
						<button
							type="button"
							class="explorer-tag-bar__sort"
							aria-label={studio.explorer.tagSort === 'alpha'
								? 'Sorted alphabetically (switch to count)'
								: 'Sorted by count (switch to alphabetical)'}
							title={studio.explorer.tagSort === 'alpha'
								? 'Sorted A–Z · Click to sort by count'
								: 'Sorted by count · Click to sort A–Z'}
							onclick={() => studio.explorer.toggleTagSort()}
						>
							{#if studio.explorer.tagSort === 'alpha'}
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
					{studio.explorer.searchQuery.trim() !== '' || studio.explorer.hasActiveRoleFilter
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
					{#each studio.explorer.tags.tags as tag (tag.slug)}
						<button
							type="button"
							class="explorer-tag-chip"
							class:explorer-tag-chip--active={tag.selected}
							class:explorer-tag-chip--empty={!tag.selected && tag.count === 0}
							aria-pressed={tag.selected}
							disabled={!tag.selected && tag.count === 0}
							title={!tag.selected && tag.count === 0 ? 'No models match with selected tags' : undefined}
							onclick={() => studio.explorer.toggleTagFilter(tag.slug)}
						>
							<span>{tag.label}</span>
							<span class="explorer-tag-chip__count">{tag.count}</span>
						</button>
					{/each}
					{#if studio.explorer.tags.untaggedCount > 0}
						<button
							type="button"
							class="explorer-tag-chip"
							class:explorer-tag-chip--active={studio.explorer.filterUntagged}
							aria-pressed={studio.explorer.filterUntagged}
							onclick={() => studio.explorer.toggleUntaggedFilter()}
						>
							<span>Untagged</span>
							<span class="explorer-tag-chip__count">{studio.explorer.tags.untaggedCount}</span>
						</button>
					{/if}
				</div>
			{/if}
		</div>
		{#if hasTagContent}
			<Splitter
				orientation="horizontal"
				pane="tags"
				onStart={startTagResize}
				onEnd={() => saveTagBarHeight(tagBarMaxHeightPx)}
				onReset={resetTagBarHeight}
			/>
		{/if}
	{/if}

	{#if studio.readOnlyNotices.length > 0}
		<div class="nav-pane__notice space-y-2">
			{#each studio.readOnlyNotices as notice (notice.library_id)}
				<ReadOnlyChangeNotice {notice} />
			{/each}
		</div>
	{/if}

	<div
		class="nav-pane__scroll flex-1"
		class:nav-pane__scroll--dragging={studio.explorer.drag !== null}
		data-drop-folder-key={tailDropLibrary?.key}
		data-drop-library-id={tailDropLibrary?.libraryId}
		data-drop-rel-path={tailDropLibrary ? '' : undefined}
		bind:this={treeScrollEl}
		{@attach scrollOffset}
	>
		{#if !studio.hasLibraries}
			<div class="nav-pane__notice nav-pane__notice--text">No model libraries configured yet.</div>
		{:else if studio.modelsError}
			<div class="nav-pane__notice">
				<Alert variant="error" compact>{studio.modelsError}</Alert>
			</div>
		{:else if studio.modelsLoading && studio.models.length === 0 && studio.emptyFolders.length === 0}
			<div class="nav-pane__notice nav-pane__notice--text">Loading models...</div>
		{:else if studio.explorer.tree.length === 0}
			<div class="nav-pane__notice nav-pane__notice--text space-y-2">
				{#if studio.explorer.isFiltering}
					<div>
						No models match the current filter{#if studio.explorer.searchQuery.trim()}
							("{studio.explorer.searchQuery.trim()}"){/if}.
					</div>
					<button type="button" class="btn btn-outline btn-xs" onclick={() => studio.explorer.clearFilters()}>
						Clear filters
					</button>
				{:else}
					<div>No models found.</div>
					<button type="button" class="btn btn-outline btn-xs" onclick={() => openNewModel()}>
						+ Create New
					</button>
				{/if}
			</div>
		{:else}
			<ModelTreeNodes
				nodes={studio.explorer.tree}
				onContextMenu={handleContextMenu}
				onRenameModel={(model) => (renameModelTarget = model)}
				onRenameItem={(item) => (renameItemTarget = item)}
			/>
		{/if}
	</div>
</Pane>

{#if studio.explorer.drag}
	{@const { x, y } = studio.explorer.dragPoint}
	<div
		class="nav-tree__drag-pill"
		class:nav-tree__drag-pill--nowhere={!studio.explorer.dropTarget}
		style="left: {x}px; top: {y}px;"
		aria-hidden="true"
	>
		{studio.explorer.drag.item.label}
	</div>
{/if}

<ExplorerContextMenu
	open={contextMenu.open}
	x={contextMenu.x}
	y={contextMenu.y}
	target={contextMenu.target}
	onClose={closeContextMenu}
	onNewModel={openNewModel}
	onNewFolder={(libraryId, parent) => (newFolderTarget = { libraryId, parent })}
	onRenameModel={(model) => (renameModelTarget = model)}
	onRenameItem={(item) => (renameItemTarget = item)}
	onCopyItem={(item) => (copyItemTarget = item)}
	onEditTags={(model) => (editTagsTarget = model)}
/>

<NewModelModal
	open={newModelOpen}
	initialLibraryId={newModelLibraryId}
	initialFolder={newModelFolder}
	onClose={closeNewModel}
/>

<NewFolderModal target={newFolderTarget} onClose={() => (newFolderTarget = null)} />
<DeleteFolderModal />
<DeleteItemModal />
<MoveItemModal />
<RenameItemModal target={renameItemTarget} onClose={() => (renameItemTarget = null)} />
<CopyItemModal target={copyItemTarget} onClose={() => (copyItemTarget = null)} />

<AgentPromptModal />
<LibraryReadmeModal />

<RenameModelModal
	open={renameModelTarget !== null}
	model={renameModelTarget}
	onClose={() => (renameModelTarget = null)}
/>

<EditTagsModal
	open={editTagsTarget !== null}
	title="Edit Model Tags"
	subtitle={editTagsTarget?.name ?? ''}
	subtitleMono={editTagsTarget
		? [editTagsTarget.library_name, editTagsTarget.rel_path].filter(Boolean).join('/')
		: ''}
	label={editTagsReadOnly ? 'Tags' : 'Model Tags'}
	help={editTagsReadOnly
		? 'Library tags are read-only; tags you add are your own.'
		: 'Inherited by all presets for this model.'}
	tags={editTagsValue.tags}
	lockedTags={editTagsValue.locked}
	onSave={(tags) => studio.saveModelTags(editTagsTarget?.id ?? '', tags)}
	onClose={() => (editTagsTarget = null)}
/>
<EditTagsModal
	open={tagsPreset !== null}
	title="Edit Preset Tags"
	subtitle={tagsPreset?.label ?? ''}
	label="Preset Tags"
	help="Added to the model's own tags when you search or filter."
	tags={normalizeTags(tagsPreset?.tags)}
	onSave={(tags) => (tagsPreset ? studio.setPresetTags(tagsPreset, tags) : Promise.resolve())}
	onClose={() => (studio.presetActionTarget = null)}
/>
<RenamePresetModal />
<DeletePresetModal />
<RevertPresetModal />
<MovePresetModal />
