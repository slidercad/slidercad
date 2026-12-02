<script lang="ts">
  import { tick } from 'svelte';
  import type { TreeFolderNode } from '../lib/modelTree';
  import { studio } from '../lib/studioState.svelte';
  import type { BrowseMode, ModelInfo, RoleFilter } from '../lib/types';
  import Alert from './Alert.svelte';
  import ExplorerContextMenu, { type ExplorerContextTarget } from './ExplorerContextMenu.svelte';
  import ModelTreeNodes from './ModelTreeNodes.svelte';
  import NewModelModal from './NewModelModal.svelte';
  import RenameModelModal from './RenameModelModal.svelte';

  interface Props {
    style?: string;
  }

  let { style = '' }: Props = $props();

  const ROLE_OPTIONS: { value: RoleFilter; label: string }[] = [
    { value: 'all', label: 'All' },
    { value: 'model', label: 'Models' },
    { value: 'component', label: 'Components' },
  ];
  const BROWSE_OPTIONS: { value: BrowseMode; label: string }[] = [
    { value: 'folder', label: 'Folder' },
    { value: 'category', label: 'Category' },
  ];

  let newModelOpen = $state(false);
  let newModelLibraryId = $state<string | undefined>(undefined);
  let renameModelTarget = $state<ModelInfo | null>(null);
  let searchInputEl: HTMLInputElement | undefined = $state();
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

<section
  id="models-pane"
  class="bg-base-100 flex flex-col w-full h-full min-h-0 min-w-0 overflow-hidden"
  {style}
>
  <div class="px-2.5 py-2 border-b border-base-300/70 shrink-0 space-y-2">
    <div class="flex items-center justify-between gap-1 min-h-6">
      <span class="text-xs font-semibold uppercase tracking-wider opacity-70 truncate">
        Explorer
      </span>
      <div class="flex items-center gap-0.5 shrink-0">
        {#if studio.hasLibraries}
          <button
            type="button"
            class="btn btn-ghost btn-xs btn-square"
            class:text-primary={studio.searchOpen}
            class:bg-base-200={studio.searchOpen}
            title={studio.searchOpen ? 'Close search (Esc)' : 'Search models (Ctrl/Cmd+K)'}
            aria-label={studio.searchOpen ? 'Close search' : 'Search models'}
            aria-pressed={studio.searchOpen}
            onclick={toggleSearch}
          >
            <svg
              xmlns="http://www.w3.org/2000/svg"
              class="h-3.5 w-3.5"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="2"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <circle cx="11" cy="11" r="8" />
              <path d="m21 21-4.3-4.3" />
            </svg>
          </button>

          <button
            type="button"
            class="btn btn-ghost btn-xs btn-square"
            title="New Model"
            aria-label="New Model"
            onclick={() => openNewModel()}
          >
            <svg
              xmlns="http://www.w3.org/2000/svg"
              class="h-3.5 w-3.5"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="2"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z" />
              <path d="M14 2v4a2 2 0 0 0 2 2h4" />
              <path d="M9 15h6" />
              <path d="M12 18v-6" />
            </svg>
          </button>
        {/if}

        {#if hasExpandable && !studio.searchQuery.trim()}
          <button
            type="button"
            class="btn btn-ghost btn-xs btn-square"
            title={allCollapsed ? 'Expand all folders' : 'Collapse all folders'}
            aria-label={allCollapsed ? 'Expand all folders' : 'Collapse all folders'}
            onclick={() =>
              allCollapsed ? studio.expandAllFolders() : studio.collapseAllFolders()}
          >
            <svg
              xmlns="http://www.w3.org/2000/svg"
              class="h-3.5 w-3.5"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="2"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              {#if allCollapsed}
                <path d="m7 15 5 5 5-5" />
                <path d="m7 9 5-5 5 5" />
              {:else}
                <path d="m7 20 5-5 5 5" />
                <path d="m7 4 5 5 5-5" />
              {/if}
            </svg>
          </button>
        {/if}

        <button
          type="button"
          class="btn btn-ghost btn-xs btn-square"
          title="Refresh libraries & models"
          aria-label="Refresh libraries and models"
          disabled={studio.modelsLoading}
          onclick={() => studio.refreshModels()}
        >
          <svg
            xmlns="http://www.w3.org/2000/svg"
            class="h-3.5 w-3.5"
            class:animate-spin={studio.modelsLoading}
            fill="none"
            viewBox="0 0 24 24"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8" />
            <path d="M21 3v5h-5" />
          </svg>
        </button>

        <button
          type="button"
          class="btn btn-ghost btn-xs btn-square"
          title="Manage libraries"
          aria-label="Manage libraries"
          onclick={() => (studio.librariesOpen = true)}
        >
          <svg
            xmlns="http://www.w3.org/2000/svg"
            class="h-3.5 w-3.5"
            fill="none"
            viewBox="0 0 24 24"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path d="M12 10v6" />
            <path d="M9 13h6" />
            <path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z" />
          </svg>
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
        title="Add is:component to match only components"
        class="input input-bordered input-xs w-full"
      />
    {/if}
    {#if studio.hasLibraries}
      <div class="join w-full" role="group" aria-label="Filter by role">
        {#each ROLE_OPTIONS as option (option.value)}
          {@const selected = studio.roleFilter === option.value}
          <button
            type="button"
            class="btn btn-xs join-item flex-auto px-1 font-medium {option.value === 'component'
              ? 'min-w-0'
              : 'shrink-0'} {selected ? 'btn-active' : 'btn-ghost border-base-300 opacity-70'}"
            aria-pressed={selected}
            title={option.label}
            onclick={() => studio.setRoleFilter(option.value)}
          >
            <span class="truncate">{option.label}</span>
          </button>
        {/each}
      </div>
      <div class="flex flex-wrap items-center justify-between gap-1">
        <span class="text-[11px] opacity-60 whitespace-nowrap">Browse by</span>
        <div class="join" role="group" aria-label="Browse by">
          {#each BROWSE_OPTIONS as option (option.value)}
            {@const selected = studio.browseMode === option.value}
            <button
              type="button"
              class="btn btn-xs join-item px-2 font-medium {selected
                ? 'btn-active'
                : 'btn-ghost border-base-300 opacity-70'}"
              aria-pressed={selected}
              onclick={() => studio.setBrowseMode(option.value)}
            >
              {option.label}
            </button>
          {/each}
        </div>
      </div>
    {/if}
  </div>

  <div class="flex-1 overflow-y-auto">
    {#if !studio.hasLibraries}
      <div class="px-2.5 py-3 text-xs opacity-60">No model libraries configured yet.</div>
    {:else if studio.modelsError}
      <div class="p-2">
        <Alert variant="error" compact>{studio.modelsError}</Alert>
      </div>
    {:else if studio.modelsLoading && studio.models.length === 0}
      <div class="px-2.5 py-3 text-xs opacity-60">Loading models...</div>
    {:else if studio.modelTree.length === 0}
      <div class="px-2.5 py-3 text-xs opacity-60 space-y-2">
        <div>
          No models found{#if studio.searchQuery.trim()} matching "{studio.searchQuery.trim()}"{/if}.
        </div>
        {#if !studio.searchQuery.trim()}
          <button
            type="button"
            class="btn btn-xs btn-outline"
            onclick={() => openNewModel()}
          >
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

<NewModelModal
  open={newModelOpen}
  initialLibraryId={newModelLibraryId}
  onClose={closeNewModel}
/>

<RenameModelModal
  open={renameModelTarget !== null}
  model={renameModelTarget}
  onClose={() => (renameModelTarget = null)}
/>
