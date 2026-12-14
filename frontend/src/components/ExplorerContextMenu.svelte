<script module lang="ts">
	import type { TreeFolderNode } from '../lib/modelTree';
	import type { ModelInfo } from '../lib/types';

	export type ExplorerContextTarget = { kind: 'model'; model: ModelInfo } | { kind: 'library'; node: TreeFolderNode };
</script>

<script lang="ts">
	import { isModelRenderable } from '../lib/modelTree';
	import { revealActionLabel } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import LucideArrowDownToLine from '~icons/lucide/arrow-down-to-line';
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

	const VIEWPORT_MARGIN = 8;
	const READ_ONLY_TITLE = 'This library is read-only. Turn that off in Manage Libraries to change it.';

	let menuEl: HTMLDivElement | undefined = $state();
	let posX = $state(0);
	let posY = $state(0);

	let revealLabel = $derived(revealActionLabel(studio.os));

	async function copyText(text: string): Promise<void> {
		if (navigator.clipboard?.writeText) {
			try {
				await navigator.clipboard.writeText(text);
				return;
			} catch {
				// Fall through to textarea fallback when Clipboard API is unavailable or blocked
			}
		}
		const textarea = document.createElement('textarea');
		textarea.value = text;
		textarea.setAttribute('readonly', '');
		textarea.style.position = 'fixed';
		textarea.style.opacity = '0';
		textarea.style.pointerEvents = 'none';
		document.body.appendChild(textarea);
		textarea.select();
		try {
			document.execCommand('copy');
		} finally {
			document.body.removeChild(textarea);
		}
	}

	// Clamp menu position inside viewport bounds whenever opened, moved, or target changes
	$effect(() => {
		if (!open || !target) return;
		const rawX = x;
		const rawY = y;
		const el = menuEl;
		if (!el) {
			posX = rawX;
			posY = rawY;
			return;
		}
		const rect = el.getBoundingClientRect();
		const maxX = Math.max(VIEWPORT_MARGIN, window.innerWidth - rect.width - VIEWPORT_MARGIN);
		const maxY = Math.max(VIEWPORT_MARGIN, window.innerHeight - rect.height - VIEWPORT_MARGIN);
		posX = Math.max(VIEWPORT_MARGIN, Math.min(rawX, maxX));
		posY = Math.max(VIEWPORT_MARGIN, Math.min(rawY, maxY));
	});

	// Global dismissal listeners: outside pointerdown/click, Escape, scroll, window blur/resize
	$effect(() => {
		if (!open || !target) return;

		const handleOutsidePointerDown = (e: PointerEvent) => {
			if (menuEl && e.target instanceof Node && menuEl.contains(e.target)) return;
			onClose();
		};

		const handleOutsideClick = (e: MouseEvent) => {
			if (menuEl && e.target instanceof Node && menuEl.contains(e.target)) return;
			onClose();
		};

		const handleKeyDown = (e: KeyboardEvent) => {
			if (e.key === 'Escape') {
				e.preventDefault();
				e.stopPropagation();
				onClose();
				return;
			}
			if (!menuEl) return;
			if (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Home' || e.key === 'End') {
				const items = Array.from(
					menuEl.querySelectorAll<HTMLButtonElement>('button[role="menuitem"]:not(:disabled)'),
				);
				if (items.length === 0) return;
				e.preventDefault();
				const activeIdx = items.findIndex((item) => item === document.activeElement);
				let nextIdx = 0;
				if (e.key === 'Home') {
					nextIdx = 0;
				} else if (e.key === 'End') {
					nextIdx = items.length - 1;
				} else if (e.key === 'ArrowDown') {
					nextIdx = activeIdx >= 0 ? (activeIdx + 1) % items.length : 0;
				} else {
					nextIdx = activeIdx >= 0 ? (activeIdx - 1 + items.length) % items.length : items.length - 1;
				}
				items[nextIdx]?.focus();
			}
		};

		const handleScroll = (e: Event) => {
			if (menuEl && e.target instanceof Node && menuEl.contains(e.target)) return;
			onClose();
		};

		const handleWindowDismiss = () => {
			onClose();
		};

		window.addEventListener('pointerdown', handleOutsidePointerDown, true);
		window.addEventListener('click', handleOutsideClick, true);
		window.addEventListener('keydown', handleKeyDown, true);
		window.addEventListener('scroll', handleScroll, true);
		window.addEventListener('blur', handleWindowDismiss);
		window.addEventListener('resize', handleWindowDismiss);

		queueMicrotask(() => {
			menuEl?.focus({ preventScroll: true });
		});

		return () => {
			window.removeEventListener('pointerdown', handleOutsidePointerDown, true);
			window.removeEventListener('click', handleOutsideClick, true);
			window.removeEventListener('keydown', handleKeyDown, true);
			window.removeEventListener('scroll', handleScroll, true);
			window.removeEventListener('blur', handleWindowDismiss);
			window.removeEventListener('resize', handleWindowDismiss);
		};
	});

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

{#if open && target}
	<div
		bind:this={menuEl}
		role="menu"
		tabindex="-1"
		aria-label={target.kind === 'model'
			? `Actions for ${target.model.name}`
			: `Actions for library ${target.node.label}`}
		class="menu-list fixed min-w-44 focus:outline-none"
		style="left: {posX}px; top: {posY}px;"
		oncontextmenu={(e) => e.preventDefault()}
	>
		{#if target.kind === 'model'}
			{@const model = target.model}
			{@const filePath = model.path}
			{@const isActive = studio.activeModelId === model.id}
			{@const isError = Boolean(model.parse_error)}
			{@const isRenderable = isModelRenderable(model)}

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

			<MenuItem
				icon={LucideFilePlus}
				label="New Model…"
				disabled={studio.readOnlyLibraryIds.has(node.libraryId)}
				title={studio.readOnlyLibraryIds.has(node.libraryId) ? READ_ONLY_TITLE : undefined}
				onclick={() => handleNewModel(node.libraryId)}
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
	</div>
{/if}
