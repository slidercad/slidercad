<script lang="ts">
  import type { TreeFolderNode, TreeNode } from '../lib/modelTree';
  import { studio } from '../lib/studioState.svelte';
  import type { ModelInfo } from '../lib/types';
  import ModelTreeNodes from './ModelTreeNodes.svelte';

  interface Props {
    nodes: TreeNode[];
    onModelContextMenu?: (event: MouseEvent, model: ModelInfo) => void;
    onLibraryContextMenu?: (event: MouseEvent, node: TreeFolderNode) => void;
  }

  let { nodes, onModelContextMenu, onLibraryContextMenu }: Props = $props();
</script>

<div>
  {#each nodes as node, i (node.key)}
    {#if node.kind === 'folder'}
      {@const collapsed = studio.isFolderCollapsed(node.key)}
      {@const isLibrary = node.nodeType === 'library'}
      {@const countNoun = studio.roleFilter === 'component' ? 'component' : 'model'}
      {@const prevNode = i > 0 ? nodes[i - 1] : undefined}
      <!--
        Space above a library, to part its header from whatever the library before it
        left on screen. Not after a collapsed library: two tinted header bands with a
        transparent gap between them read as a missing row, where back-to-back bands
        divided by their own borders read as a list. The first library never gets it —
        it would push the tree off the top of the pane.
      -->
      {@const spaceAbove =
        isLibrary &&
        i > 0 &&
        !(
          prevNode?.kind === 'folder' &&
          prevNode.nodeType === 'library' &&
          studio.isFolderCollapsed(prevNode.key)
        )}
      <div class={spaceAbove ? 'mt-4' : ''}>
        <!--
          Only library headers stick; sticky folders would stack up on deep paths.
          Padding lives in both branches rather than once on the shared class: two
          competing py- utilities are resolved by stylesheet order, not by the order
          they are written in here.
        -->
        <button
          type="button"
          class="w-full flex items-center gap-1.5 text-left transition-colors cursor-pointer select-none focus:outline-none focus-visible:outline-2 focus-visible:outline-primary {isLibrary
            ? 'sticky top-0 z-10 px-2 py-2 bg-base-200 border-b border-base-300 hover:bg-base-300 focus-visible:-outline-offset-2'
            : 'rounded-field px-1.5 py-1 hover:bg-base-200/80'}"
          aria-expanded={!collapsed}
          title={node.error ? `${node.path || node.label}\n${node.error}` : (node.path || node.label)}
          onclick={() => studio.toggleFolder(node.key)}
          oncontextmenu={isLibrary
            ? (e) => {
                e.preventDefault();
                onLibraryContextMenu?.(e, node);
              }
            : undefined}
        >
          <!--
            Chevron, on directory rows only. A library row is a section header, not a tree
            node: a disclosure triangle on it reads as a row that failed to indent rather
            than as a heading, and it costs the indent the zero-indent header was meant to
            save. The whole header stays clickable to collapse.
          -->
          {#if !isLibrary}
            <svg
              xmlns="http://www.w3.org/2000/svg"
              class="h-3 w-3 shrink-0 opacity-60 transition-transform duration-100"
              class:rotate-90={!collapsed}
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="2.2"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <polyline points="9 6 15 12 9 18" />
            </svg>
          {/if}

          <!-- Node Icon (Library vs Category vs Directory) -->
          {#if isLibrary}
            <svg
              xmlns="http://www.w3.org/2000/svg"
              class="h-3.5 w-3.5 shrink-0 opacity-75"
              class:text-warning={Boolean(node.error)}
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="1.9"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path d="M12 2 2 7l10 5 10-5-10-5Z" />
              <path d="m2 17 10 5 10-5" />
              <path d="m2 12 10 5 10-5" />
            </svg>
          {:else if node.nodeType === 'category'}
            <svg
              xmlns="http://www.w3.org/2000/svg"
              class="h-3.5 w-3.5 shrink-0 opacity-70"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="1.9"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path d="M12.59 2.59A2 2 0 0 0 11.17 2H4a2 2 0 0 0-2 2v7.17a2 2 0 0 0 .59 1.42l8.7 8.7a2.43 2.43 0 0 0 3.42 0l6.58-6.58a2.43 2.43 0 0 0 0-3.42z" />
              <path d="M7.5 7.5h.01" />
            </svg>
          {:else}
            <svg
              xmlns="http://www.w3.org/2000/svg"
              class="h-3.5 w-3.5 shrink-0 opacity-70"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="1.9"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              {#if collapsed}
                <path d="M4 20h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.93a2 2 0 0 1-1.66-.9l-.82-1.2A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13c0 1.1.9 2 2 2Z" />
              {:else}
                <path d="m6 14 1.5-2.9A2 2 0 0 1 9.24 10H20a2 2 0 0 1 1.94 2.5l-1.54 6a2 2 0 0 1-1.95 1.5H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H18a2 2 0 0 1 2 2v2" />
              {/if}
            </svg>
          {/if}

          <span
            class="text-xs truncate min-w-0 flex-1 {isLibrary ? 'font-semibold' : 'font-medium'}"
          >
            {node.label}
            {#if node.subtitle}
              <span class="font-normal opacity-55 ml-1">({node.subtitle})</span>
            {/if}
          </span>

          {#if node.error}
            <span
              class="badge badge-xs badge-warning shrink-0"
              title={node.error}
            >
              !
            </span>
          {:else}
            <span
              class="rounded-full bg-base-content/10 text-base-content/70 px-1.5 py-0.5 text-[10px] font-medium leading-none tabular-nums shrink-0"
              title="{node.modelCount} {countNoun}{node.modelCount === 1 ? '' : 's'}"
            >
              {node.modelCount}
            </span>
          {/if}
        </button>

        {#if !collapsed}
          <!-- A library's children are not indented; each level below costs 12px. -->
          <div class={isLibrary ? '' : 'ml-2.5 pl-px border-l border-base-content/10'}>
            {#if node.error}
              <div class="text-[11px] text-warning/90 px-2 py-1 break-words">
                {node.error}
              </div>
            {:else if node.children.length === 0}
              <div class="text-[11px] opacity-50 italic px-2 py-1">
                No {countNoun}s found
              </div>
            {:else}
              <ModelTreeNodes
                nodes={node.children}
                {onModelContextMenu}
                {onLibraryContextMenu}
              />
            {/if}
          </div>
        {/if}
      </div>
    {:else}
      {@const isActive = studio.activeModelId === node.model.id}
      {@const isComponent = node.model.role === 'component'}
      {@const hasError = Boolean(node.model.parse_error)}
      <!-- pl-6 puts the role icon on the same rail as sibling folder icons. -->
      <button
        type="button"
        class="w-full flex items-start gap-1.5 rounded-field pl-6 pr-2 py-1 text-left transition-colors cursor-pointer select-none focus:outline-none focus-visible:outline-2 focus-visible:outline-primary {isActive
          ? 'bg-base-content/10 text-base-content font-semibold'
          : 'text-base-content hover:bg-base-content/10 font-normal'}"
        aria-current={isActive ? 'true' : undefined}
        title={[node.model.rel_path, node.model.parse_error || node.subtitle]
          .filter(Boolean)
          .join('\n')}
        onclick={() => studio.selectModel(node.model.id)}
        oncontextmenu={(e) => {
          e.preventDefault();
          onModelContextMenu?.(e, node.model);
        }}
      >
        <!-- Role icon: answers model vs component only; interface and health are badges. -->
        <span class="flex h-4 items-center shrink-0" title={isComponent ? 'Component' : 'Model'}>
          <svg
            xmlns="http://www.w3.org/2000/svg"
            class="h-3.5 w-3.5 shrink-0 {hasError
              ? 'text-error'
              : isComponent
                ? 'text-secondary/90'
                : 'text-primary'}"
            fill="none"
            viewBox="0 0 24 24"
            stroke="currentColor"
            stroke-width="1.9"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            {#if isComponent}
              <path d="M5.5 8.5 9 12l-3.5 3.5L2 12l3.5-3.5Z" />
              <path d="m12 2 3.5 3.5L12 9 8.5 5.5 12 2Z" />
              <path d="M18.5 8.5 22 12l-3.5 3.5L15 12l3.5-3.5Z" />
              <path d="m12 15 3.5 3.5L12 22l-3.5-3.5L12 15Z" />
            {:else}
              <path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z" />
              <path d="m3.3 7 8.7 5 8.7-5" />
              <path d="M12 22V12" />
            {/if}
          </svg>
          <span class="sr-only">{isComponent ? 'Component' : 'Model'}</span>
        </span>

        <span class="flex flex-col gap-0.5 flex-1 min-w-0">
          <span class="flex items-center gap-1.5 w-full min-w-0">
            <span
              class="text-xs truncate flex-1 min-w-0 {isActive ? 'font-semibold' : 'font-medium'}"
              class:text-error={hasError}
            >
              {node.model.name}
            </span>
            {#if hasError}
              <span
                class="badge badge-xs badge-error shrink-0"
                title={node.model.parse_error}
              >
                !
              </span>
            {:else if node.model.parametric === false}
              <span
                class="badge badge-xs badge-ghost opacity-70 shrink-0"
                title="Standalone build123d script (no @dataclass parameters)"
              >
                Script
              </span>
            {/if}
            {#if isActive}
              <svg
                xmlns="http://www.w3.org/2000/svg"
                class="h-3.5 w-3.5 shrink-0 text-primary"
                fill="none"
                viewBox="0 0 24 24"
                stroke="currentColor"
                stroke-width="2.5"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <path d="M20 6 9 17l-5-5" />
              </svg>
            {/if}
          </span>
          <!--
            A healthy row is one line: the description moved to the row's tooltip so the
            list stays dense. A parse error keeps its second line, because a broken file
            is exactly what you should not have to hover to find out about.
          -->
          {#if hasError}
            <span class="text-[11px] font-normal text-error/85 truncate w-full">{node.model.parse_error}</span>
          {/if}
        </span>
      </button>
    {/if}
  {/each}
</div>
