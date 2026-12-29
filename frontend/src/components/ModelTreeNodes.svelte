<script lang="ts">
	import { movableItem, startExplorerDrag, type ExplorerItem, type MovableItem } from '../lib/explorerDrag';
	import type { TreeNode } from '../lib/modelTree';
	import { studio } from '../lib/studioState.svelte';
	import type { ModelInfo } from '../lib/types';
	import type { ExplorerContextTarget } from './ExplorerContextMenu.svelte';
	import LibrarySourceIcon from './LibrarySourceIcon.svelte';
	import MissingRequires from './MissingRequires.svelte';
	import ModelTreeNodes from './ModelTreeNodes.svelte';
	import LucideBox from '~icons/lucide/box';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import LucideChevronRight from '~icons/lucide/chevron-right';
	import LucideComponent from '~icons/lucide/component';
	import LucideFileCode2 from '~icons/lucide/file-code-2';
	import LucideFolder from '~icons/lucide/folder';
	import LucideFolderOpen from '~icons/lucide/folder-open';
	import LucideLayers from '~icons/lucide/layers';
	import LucideLock from '~icons/lucide/lock';
	import LucidePin from '~icons/lucide/pin';
	import LucideUser from '~icons/lucide/user';
	import LucideUserPen from '~icons/lucide/user-pen';
	import LucideTable2 from '~icons/lucide/table-2';
	import LucideSlidersHorizontal from '~icons/lucide/sliders-horizontal';
	import RowBadge from './RowBadge.svelte';
	import RowIcon from './RowIcon.svelte';
	import LucideCircleAlert from '~icons/lucide/circle-alert';
	import LucideTriangleAlert from '~icons/lucide/triangle-alert';

	interface Props {
		nodes: TreeNode[];
		onContextMenu?: (event: MouseEvent, target: ExplorerContextTarget) => void;
		onRenameModel?: (model: ModelInfo) => void;
		onRenameItem?: (item: MovableItem) => void;
	}

	let { nodes, onContextMenu, onRenameModel, onRenameItem }: Props = $props();

	function openContextMenu(event: MouseEvent, target: ExplorerContextTarget): void {
		event.preventDefault();
		onContextMenu?.(event, target);
	}

	/** Lets a row be dragged onto another folder or library root. */
	function handlePointerDown(press: PointerEvent, item: ExplorerItem, key: string): void {
		startExplorerDrag(press, movableItem(item), {
			key,
			explorer: studio.explorer,
			readOnlyIds: studio.readOnlyLibraryIds,
			onDrop: (moved, target) => void studio.dropExplorerItem(moved, target, key),
		});
	}

	/** F2 renames and Delete deletes the focused Explorer model, helper, or folder. */
	function handleRowKeydown(event: KeyboardEvent, item: ExplorerItem): void {
		if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || studio.refactoring) return;
		const libraryId =
			item.kind === 'folder'
				? item.node.libraryId
				: item.kind === 'model'
					? item.model.library_id
					: item.helper.library_id;
		if (studio.readOnlyLibraryIds.has(libraryId)) return;
		if (event.key === 'F2') {
			event.preventDefault();
			if (item.kind === 'model') onRenameModel?.(item.model);
			else onRenameItem?.(movableItem(item));
		} else if (event.key === 'Delete') {
			if (item.kind === 'folder') {
				event.preventDefault();
				void studio.askToDeleteFolder(item.node.libraryId, item.node.relPath);
			} else if (studio.hasDesktop) {
				event.preventDefault();
				if (item.kind === 'model') void studio.askToDeleteItem(item.model.library_id, 'model', item.model.id);
				else void studio.askToDeleteItem(item.helper.library_id, 'helper', item.helper.rel_path);
			}
		}
	}

	let holdsLibraries = $derived(nodes.some((node) => node.kind === 'folder' && node.nodeType === 'library'));
</script>

<div class:nav-pane__sections={holdsLibraries}>
	{#each nodes as node, i (node.key)}
		{#if node.kind === 'folder'}
			{@const collapsed = studio.explorer.isFolderCollapsed(node.key)}
			{@const isLibrary = node.nodeType === 'library'}
			{@const prevNode = i > 0 ? nodes[i - 1] : undefined}
			<!--
        Space above a library, to part its header from whatever the library before it
        left on screen. Not after a collapsed library: two header bands with a gap
        between them read as a missing row, where back-to-back bands divided by their
        own borders read as a list. The first library never gets it —
        it would push the tree off the top of the pane.
      -->
			{@const spaceAbove =
				isLibrary
				&& i > 0
				&& !(
					prevNode?.kind === 'folder'
					&& prevNode.nodeType === 'library'
					&& studio.explorer.isFolderCollapsed(prevNode.key)
				)}
			{@const isDropTarget = studio.explorer.dropTarget?.folderKey === node.key}
			<div
				class={isLibrary ? 'nav-pane__section' : ''}
				class:nav-pane__band-gap={spaceAbove}
				class:nav-tree__folder--drop-target={!isLibrary && isDropTarget}
				data-drop-folder-key={node.error ? undefined : node.key}
				data-drop-library-id={node.libraryId}
				data-drop-rel-path={node.relPath}
			>
				<!--
          Only library headers stick; sticky folders would stack up on deep paths.
          Both branches share nav-tree__row for the gutter, gap and row padding; the
          library header is also a nav-pane__band, as a section of the parameters is.
        -->
				<button
					type="button"
					class="nav-tree__row flex cursor-pointer items-center text-left transition-colors select-none focus:outline-none focus-visible:outline-2 focus-visible:outline-primary {isLibrary
						? 'nav-pane__band focus-visible:-outline-offset-2'
						: 'rounded-field'}"
					class:nav-tree__row--dragging={studio.explorer.drag?.key === node.key
						|| studio.movingKey === node.key}
					class:nav-tree__row--drop-target={isDropTarget}
					aria-expanded={!collapsed}
					data-folder-key={node.key}
					title={node.error ? `${node.path || node.label}\n${node.error}` : node.path || node.label}
					onclick={() => studio.explorer.toggleFolder(node.key)}
					onpointerdown={isLibrary
						? undefined
						: (e) => handlePointerDown(e, { kind: 'folder', node }, node.key)}
					onkeydown={isLibrary ? undefined : (e) => handleRowKeydown(e, { kind: 'folder', node })}
					oncontextmenu={(e) => openContextMenu(e, { kind: 'folder', node })}
				>
					<!--
            Node icon: library stack, or a directory folder. It is the row's only leading
            glyph, and it carries the disclosure state itself by swapping between a closed
            and an open folder. A separate chevron ahead of it would give directory rows a
            18px lead-in that no other row has, which pushes every model's icon off the
            glyph rail and leaves rows that sit at a folder's own level looking indented
            under it. The whole row stays clickable to collapse.
          -->
					{#if isLibrary}
						<LucideLayers
							class="h-3.5 w-3.5 shrink-0 opacity-75 {node.error ? 'tone-text--warning' : ''}"
							aria-hidden="true"
						/>
					{:else}
						{#if collapsed}
							<LucideFolder class="h-3.5 w-3.5 shrink-0 opacity-70" aria-hidden="true" />
						{:else}
							<LucideFolderOpen class="h-3.5 w-3.5 shrink-0 opacity-70" aria-hidden="true" />
						{/if}
					{/if}

					<span class="min-w-0 flex-1 truncate text-xs {isLibrary ? 'font-semibold' : 'font-medium'}">
						{node.label}
						{#if node.subtitle}
							<span class="ml-1 font-normal opacity-55">({node.subtitle})</span>
						{/if}
					</span>

					{#if isLibrary}
						<!-- Where the library comes from answers "why is this locked?". -->
						<LibrarySourceIcon
							status={studio.libraryStatuses[node.libraryId]}
							class="row-icon row-icon--muted"
							showUpdateDot
						/>
					{/if}

					{#if isLibrary && studio.readOnlyLibraryIds.has(node.libraryId)}
						<RowIcon icon={LucideLock} title="Read-only: SliderCAD will not change files in this library" />
					{/if}

					{#if studio.movingKey === node.key}
						<span class="loading loading-xs shrink-0 loading-spinner text-primary-text" aria-hidden="true"
						></span>
					{:else if node.error}
						<RowIcon icon={LucideTriangleAlert} tone="warning" title={node.error} />
					{:else}
						<RowBadge title="{node.modelCount} model{node.modelCount === 1 ? '' : 's'}">
							{node.modelCount}
						</RowBadge>
					{/if}
				</button>

				{#if !collapsed}
					<!-- A library's children are not indented; nav-tree__subtree steps the rest. -->
					<div class={isLibrary ? 'nav-pane__section-body' : 'nav-tree__subtree'}>
						{#if isLibrary && (studio.libraryStatuses[node.libraryId]?.missing_requires.length ?? 0) > 0}
							<div class="nav-tree__message space-y-1">
								<MissingRequires libraryId={node.libraryId} showManage />
							</div>
						{/if}
						{#if node.error}
							<div class="nav-tree__message tone-text--warning text-2xs break-words opacity-90">
								{node.error}
							</div>
						{:else if node.children.length === 0 && isLibrary && !studio.readOnlyLibraryIds.has(node.libraryId)}
							<!-- The user's own empty library: the moment to show how models get made. -->
							<div class="nav-tree__message text-2xs">
								<span class="italic opacity-50">No models yet.</span>
								<button
									type="button"
									class="quiet-action link"
									onclick={() => studio.askForNewModel(node.libraryId)}
								>
									Ask your AI agent for one…
								</button>
							</div>
						{:else if node.children.length === 0}
							<div class="nav-tree__message text-2xs italic opacity-50">
								{isLibrary ? 'No models found' : 'Empty folder'}
							</div>
						{:else}
							<ModelTreeNodes nodes={node.children} {onContextMenu} {onRenameModel} {onRenameItem} />
						{/if}
					</div>
				{/if}
			</div>
		{:else if node.kind === 'preset'}
			{@const isPresetActive =
				studio.activeModelId === node.model.id && studio.selectedPresetKey === node.preset.key}
			<button
				type="button"
				class="nav-tree__row flex cursor-pointer items-center rounded-field text-left text-base-content transition-colors select-none focus:outline-none focus-visible:outline-2 focus-visible:outline-primary {isPresetActive
					? 'nav-tree__row--active font-semibold'
					: 'font-normal'}"
				aria-current={isPresetActive ? 'true' : undefined}
				title={node.preset.description ? `${node.preset.label}\n${node.preset.description}` : node.preset.label}
				onclick={() => studio.selectModel(node.model.id, node.preset.key)}
				oncontextmenu={(e) => openContextMenu(e, { kind: 'preset', model: node.model, preset: node.preset })}
			>
				<LucideSlidersHorizontal class="h-3.5 w-3.5 shrink-0 opacity-70" aria-hidden="true" />
				<span class="min-w-0 flex-1 truncate text-xs {isPresetActive ? 'font-semibold' : 'font-normal'}">
					{node.preset.label}
				</span>
				{#if node.preset.user_layer}
					<RowIcon
						icon={LucideUserPen}
						title="Your customizations to this library preset. Right-click to revert."
					/>
				{:else if node.preset.source === 'user'}
					<RowIcon icon={LucideUser} title="Your personal preset" />
				{/if}
				{#if studio.preferredPresetOf(node.model) === node.preset.key}
					<RowIcon icon={LucidePin} title="Preferred: the model opens with this preset" />
				{/if}
			</button>
		{:else if node.kind === 'helper'}
			{@const { helper } = node}
			<button
				type="button"
				data-helper-key={node.key}
				class="nav-tree__row nav-tree__row--helper flex cursor-pointer items-center rounded-field text-left text-base-content transition-colors select-none focus:outline-none focus-visible:outline-2 focus-visible:outline-primary"
				class:nav-tree__row--dragging={studio.explorer.drag?.key === node.key || studio.movingKey === node.key}
				title={[helper.rel_path, node.subtitle].filter(Boolean).join('\n')}
				onclick={() => void studio.openModelInEditor(helper.path)}
				onpointerdown={(e) => handlePointerDown(e, { kind: 'helper', helper }, node.key)}
				onkeydown={(e) => handleRowKeydown(e, { kind: 'helper', helper })}
				oncontextmenu={(e) => openContextMenu(e, { kind: 'helper', helper })}
			>
				<span class="flex h-4 shrink-0 items-center" title="Helper">
					<LucideFileCode2 class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
					<span class="sr-only">Helper</span>
				</span>
				<span class="min-w-0 flex-1 truncate text-xs">{helper.name}</span>
				{#if studio.movingKey === node.key}
					<span class="loading loading-xs shrink-0 loading-spinner text-primary-text" aria-hidden="true"
					></span>
				{/if}
			</button>
		{:else}
			{@const isActive = studio.activeModelId === node.model.id}
			{@const isComponent = node.model.role === 'component'}
			{@const isSpec = node.model.role === 'spec'}
			{@const roleLabel = isComponent ? 'Component' : isSpec ? 'Spec' : 'Model'}
			{@const hasError = Boolean(node.model.parse_error)}
			{@const roleIconClass = `h-3.5 w-3.5 shrink-0 ${hasError ? 'tone-text--error' : isComponent ? 'text-secondary-text' : isSpec ? 'text-accent-text' : 'text-primary-text'}`}
			{@const hasPresets = Boolean(node.presets && node.presets.length > 0)}
			{@const defaultCollapsed = !node.presetsExpandedByDefault}
			{@const presetsCollapsed = hasPresets ? studio.explorer.isNodeCollapsed(node.key, defaultCollapsed) : true}
			{@const hasVisibleActivePreset =
				isActive
				&& !presetsCollapsed
				&& Boolean(node.presets?.some((p) => p.preset.key === studio.selectedPresetKey))}
			{#if hasPresets}
				<div>
					<div
						class="nav-tree__row flex items-start rounded-field text-left text-base-content transition-colors select-none {isActive
						&& !hasVisibleActivePreset
							? 'nav-tree__row--active font-semibold'
							: hasVisibleActivePreset
								? 'nav-tree__row--active-ancestor font-semibold'
								: 'font-normal'}"
						class:nav-tree__row--dragging={studio.explorer.drag?.key === node.key
							|| studio.movingKey === node.key}
					>
						<button
							type="button"
							data-model-id={node.model.id}
							class="nav-tree__row-select flex min-w-0 flex-1 cursor-pointer items-start rounded-field text-left focus:outline-none focus-visible:outline-2 focus-visible:outline-primary"
							aria-current={isActive && !hasVisibleActivePreset ? 'true' : undefined}
							title={[node.model.rel_path, node.model.parse_error || node.subtitle]
								.filter(Boolean)
								.join('\n')}
							aria-expanded={isActive ? !presetsCollapsed : undefined}
							onclick={() =>
								// The open model behaves like a folder: clicking it again shows or hides its
								// presets. One still loading, or that failed to, loads again instead.
								studio.activeModel?.id === node.model.id && !studio.modelLoading
									? studio.explorer.toggleNodeCollapsed(node.key, defaultCollapsed)
									: studio.selectModel(node.model.id)}
							onpointerdown={(e) => handlePointerDown(e, { kind: 'model', model: node.model }, node.key)}
							onkeydown={(e) => handleRowKeydown(e, { kind: 'model', model: node.model })}
							oncontextmenu={(e) => openContextMenu(e, { kind: 'model', model: node.model })}
						>
							<span class="flex h-4 shrink-0 items-center" title={roleLabel}>
								{#if isComponent}
									<LucideComponent class={roleIconClass} aria-hidden="true" />
								{:else if isSpec}
									<LucideTable2 class={roleIconClass} aria-hidden="true" />
								{:else}
									<LucideBox class={roleIconClass} aria-hidden="true" />
								{/if}
								<span class="sr-only">{roleLabel}</span>
							</span>

							<span class="flex min-w-0 flex-1 flex-col gap-0.5">
								<span class="flex w-full min-w-0 items-center gap-1.5">
									<span
										class="min-w-0 flex-1 truncate text-xs {isActive
											? 'font-semibold'
											: 'font-medium'}"
										class:tone-text--error={hasError}
									>
										{node.model.name}
									</span>
									{#if studio.movingKey === node.key}
										<span
											class="loading loading-xs shrink-0 loading-spinner text-primary-text"
											aria-hidden="true"
										></span>
									{:else if hasError}
										<RowIcon
											icon={LucideCircleAlert}
											tone="error"
											title={node.model.parse_error ?? ''}
										/>
									{:else if node.model.parametric === false}
										<RowBadge title="Standalone build123d script (no @dataclass parameters)">
											Script
										</RowBadge>
									{/if}
								</span>
								{#if hasError}
									<span class="tone-text--error w-full truncate text-2xs font-normal opacity-85">
										{node.model.parse_error}
									</span>
								{/if}
							</span>
						</button>
						<button
							type="button"
							class="nav-tree__preset-toggle focus:outline-none focus-visible:outline-2 focus-visible:outline-primary"
							class:nav-tree__preset-toggle--expanded={!presetsCollapsed}
							aria-expanded={!presetsCollapsed}
							aria-label={`${node.presets?.length ?? 0} preset${node.presets?.length === 1 ? '' : 's'} of ${node.model.name}`}
							title={presetsCollapsed
								? `Show ${node.presets?.length ?? 0} preset${(node.presets?.length ?? 0) === 1 ? '' : 's'}`
								: 'Hide presets'}
							onclick={() => studio.explorer.toggleNodeCollapsed(node.key, defaultCollapsed)}
						>
							<span
								class="nav-tree__preset-count"
								class:nav-tree__preset-count--visible={studio.explorer.isFiltering}
							>
								{node.presets?.length ?? 0}
							</span>
							{#if presetsCollapsed}
								<LucideChevronRight class="h-3 w-3 shrink-0" aria-hidden="true" />
							{:else}
								<LucideChevronDown class="h-3 w-3 shrink-0" aria-hidden="true" />
							{/if}
						</button>
					</div>
					{#if !presetsCollapsed && node.presets}
						<div class="nav-tree__subtree">
							<ModelTreeNodes nodes={node.presets} {onContextMenu} {onRenameModel} {onRenameItem} />
						</div>
					{/if}
				</div>
			{:else}
				<!-- The role icon shares the one glyph rail: nav-tree__row, as a folder row. -->
				<button
					type="button"
					data-model-id={node.model.id}
					class="nav-tree__row flex cursor-pointer items-start rounded-field text-left text-base-content transition-colors select-none focus:outline-none focus-visible:outline-2 focus-visible:outline-primary {isActive
						? 'nav-tree__row--active font-semibold'
						: 'font-normal'}"
					class:nav-tree__row--dragging={studio.explorer.drag?.key === node.key
						|| studio.movingKey === node.key}
					aria-current={isActive ? 'true' : undefined}
					title={[node.model.rel_path, node.model.parse_error || node.subtitle].filter(Boolean).join('\n')}
					onclick={() => studio.selectModel(node.model.id)}
					onpointerdown={(e) => handlePointerDown(e, { kind: 'model', model: node.model }, node.key)}
					onkeydown={(e) => handleRowKeydown(e, { kind: 'model', model: node.model })}
					oncontextmenu={(e) => openContextMenu(e, { kind: 'model', model: node.model })}
				>
					<!-- Role icon: answers model vs component vs spec; interface and health are badges. -->
					<span class="flex h-4 shrink-0 items-center" title={roleLabel}>
						{#if isComponent}
							<LucideComponent class={roleIconClass} aria-hidden="true" />
						{:else if isSpec}
							<LucideTable2 class={roleIconClass} aria-hidden="true" />
						{:else}
							<LucideBox class={roleIconClass} aria-hidden="true" />
						{/if}
						<span class="sr-only">{roleLabel}</span>
					</span>

					<span class="flex min-w-0 flex-1 flex-col gap-0.5">
						<span class="flex w-full min-w-0 items-center gap-1.5">
							<span
								class="min-w-0 flex-1 truncate text-xs {isActive ? 'font-semibold' : 'font-medium'}"
								class:tone-text--error={hasError}
							>
								{node.model.name}
							</span>
							{#if studio.movingKey === node.key}
								<span
									class="loading loading-xs shrink-0 loading-spinner text-primary-text"
									aria-hidden="true"
								></span>
							{:else if hasError}
								<RowIcon icon={LucideCircleAlert} tone="error" title={node.model.parse_error ?? ''} />
							{:else if node.model.parametric === false}
								<RowBadge title="Standalone build123d script (no @dataclass parameters)">
									Script
								</RowBadge>
							{/if}
						</span>
						<!--
            A healthy row is one line: the description moved to the row's tooltip so the
            list stays dense. A parse error keeps its second line, because a broken file
            is exactly what you should not have to hover to find out about.
          -->
						{#if hasError}
							<span class="tone-text--error w-full truncate text-2xs font-normal opacity-85">
								{node.model.parse_error}
							</span>
						{/if}
					</span>
				</button>
			{/if}
		{/if}
	{/each}
</div>
