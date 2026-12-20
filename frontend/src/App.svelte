<script lang="ts">
	import { onMount, tick, type Snippet } from 'svelte';
	import Alert from './components/Alert.svelte';
	import CadViewport from './components/CadViewport.svelte';
	import ExportModal from './components/ExportModal.svelte';
	import Header from './components/Header.svelte';
	import ManageLibrariesModal from './components/ManageLibrariesModal.svelte';
	import ManagePresetsModal from './components/ManagePresetsModal.svelte';
	import ModelSidebar from './components/ModelSidebar.svelte';
	import ModelWorkspace from './components/ModelWorkspace.svelte';
	import OnboardingModal from './components/OnboardingModal.svelte';
	import ReadmePane from './components/ReadmePane.svelte';
	import PresetDetailsModal from './components/PresetDetailsModal.svelte';
	import ConfigProblemNotice from './components/ConfigProblemNotice.svelte';
	import CreatePresetModal from './components/CreatePresetModal.svelte';
	import UpdatePresetModal from './components/UpdatePresetModal.svelte';
	import SettingsModal from './components/SettingsModal.svelte';
	import Splitter from './components/Splitter.svelte';
	import UpdateSourceModal from './components/UpdateSourceModal.svelte';
	import WindowResizeHandles from './components/WindowResizeHandles.svelte';
	import { placementStyle, type PaneId, type WidthKey } from './lib/layout';
	import { studio } from './lib/studioState.svelte';
	import { isTextEntry } from './lib/textEntry';
	import { shouldShowWindowResizeHandles } from './lib/windowResize';
	import { workspaceLayout } from './lib/workspaceLayout.svelte';

	let workspaceEl: HTMLDivElement | undefined = $state();
	let grid = $derived(workspaceLayout.grid);
	let showWindowResizeHandles = $derived(
		shouldShowWindowResizeHandles(studio.hasDesktop, studio.os, studio.windowMaximized),
	);

	const COLUMN_NAMES: Record<WidthKey, string> = {
		sidebarWidth: 'the Explorer and parameters',
		modelsWidth: 'the Explorer',
		paramsWidth: 'the parameters',
		readmeWidth: 'the README',
	};

	function dialogOpen(): boolean {
		return (
			studio.onboardingOpen
			|| studio.settingsOpen
			|| studio.librariesOpen
			|| studio.presetDetailsModalOpen
			|| studio.createPresetModalOpen
			|| studio.updatePresetModalOpen
			|| studio.updateSourceModalOpen
			|| studio.managePresetsModalOpen
			|| studio.exportModalOpen
			|| document.querySelector('dialog[open]') !== null
		);
	}

	/** Back or forward by keyboard: Alt and an arrow, or ⌘[ and ⌘] on macOS, as browsers have it. */
	function navigationKey(e: KeyboardEvent): 'back' | 'forward' | null {
		if (e.shiftKey || e.ctrlKey) return null;
		const [held, other, back, forward] =
			studio.os === 'darwin' ? [e.metaKey, e.altKey, '[', ']'] : [e.altKey, e.metaKey, 'ArrowLeft', 'ArrowRight'];
		if (!held || other) return null;
		return e.key === back ? 'back' : e.key === forward ? 'forward' : null;
	}

	function navigate(direction: 'back' | 'forward') {
		if (dialogOpen()) return;
		if (direction === 'back') studio.goBack();
		else studio.goForward();
	}

	// A mouse's back and forward buttons. A browser would leave the app for the page before it.
	function handleMouseButton(e: MouseEvent) {
		if (e.button !== 3 && e.button !== 4) return;
		e.preventDefault();
		if (e.type === 'mouseup') navigate(e.button === 3 ? 'back' : 'forward');
	}

	function handleWindowKeydown(e: KeyboardEvent) {
		const direction = navigationKey(e);
		if (direction) {
			e.preventDefault();
			navigate(direction);
			return;
		}
		// An open list has already used the key.
		if (dialogOpen() || e.defaultPrevented) return;

		const mod = e.metaKey || e.ctrlKey;
		const key = e.key.toLowerCase();
		const target = e.target as HTMLElement | null;
		const inEditable = Boolean(target?.closest('input, textarea, select, [contenteditable="true"]'));

		if (mod && !e.altKey && key === 'f') {
			e.preventDefault();
			if (!studio.hasLibraries) return;
			void tick().then(() => {
				const searchEl = document.getElementById('model-search-input') as HTMLInputElement | null;
				searchEl?.focus();
				searchEl?.select();
			});
			return;
		}

		if (mod && !e.altKey && e.key === ',') {
			e.preventDefault();
			studio.settingsOpen = true;
			return;
		}

		// Save updates the selected preset (Ctrl+S); with Shift it creates a new one.
		if (mod && !e.altKey && key === 's') {
			e.preventDefault();
			if (
				studio.activeModel
				&& studio.activeModel.id === studio.activeModelId
				&& !studio.modelLoading
				&& !studio.activeModelBroken
				&& !studio.activeModelIsScript
			) {
				if (e.shiftKey) studio.createPresetModalOpen = true;
				else void studio.saveSelectedPreset();
			}
			return;
		}

		if (mod && !e.altKey && key === 'e') {
			e.preventDefault();
			if (
				studio.activeModel
				&& studio.activeModelRenderable
				&& !studio.activeModelBroken
				&& !studio.rendering
				&& !studio.exporting
				&& !studio.modelLoading
				&& studio.status.kind !== 'error'
			) {
				studio.exportModalOpen = true;
			}
			return;
		}

		// Undo/redo parameters (Ctrl+Z, Ctrl+Shift+Z, Ctrl+Y), except while typing, where the box keeps its own.
		if (mod && !e.altKey && (key === 'z' || key === 'y') && !isTextEntry(target)) {
			if (!studio.activeModel) return;
			e.preventDefault();
			if (key === 'y' || e.shiftKey) studio.redoParams();
			else studio.undoParams();
			return;
		}

		// The next or previous preset, except in a box or list, which may use the keys itself.
		if (e.altKey && !mod && !e.shiftKey && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
			if (isTextEntry(target) || target?.closest('select')) return;
			e.preventDefault();
			studio.stepPreset(e.key === 'ArrowDown' ? 1 : -1);
			return;
		}

		if (!inEditable && ((mod && !e.altKey && key === 'r') || e.key === 'F5')) {
			e.preventDefault();
			if (studio.activeModel && studio.activeModelRenderable && !studio.activeModelBroken) {
				void studio.triggerRender(false, true);
			}
		}
	}

	onMount(() => {
		void studio.init();

		const syncWorkspaceSize = () => {
			if (!workspaceEl) return;
			workspaceLayout.width = workspaceEl.clientWidth || window.innerWidth;
			workspaceLayout.height = workspaceEl.clientHeight || window.innerHeight;
		};
		syncWorkspaceSize();

		const ro = new ResizeObserver(syncWorkspaceSize);
		if (workspaceEl) ro.observe(workspaceEl);

		return () => {
			ro.disconnect();
			studio.destroy();
		};
	});
</script>

<svelte:window onkeydown={handleWindowKeydown} onmousedown={handleMouseButton} onmouseup={handleMouseButton} />

<Header />

{#if studio.workerError}
	<div class="shrink-0 border-b border-base-300 bg-base-200/70 px-3 py-1.5">
		<Alert variant="error" compact onDismiss={() => (studio.workerError = '')}>
			{#snippet action()}
				<button
					type="button"
					class="btn h-6 min-h-0 btn-ghost px-2 btn-xs"
					onclick={() => (studio.settingsOpen = true)}
				>
					Configure Python
				</button>
			{/snippet}
			<span class="font-mono break-words">{studio.workerError}</span>
		</Alert>
	</div>
{/if}

{#if studio.configProblem}
	<div class="shrink-0 border-b border-base-300 bg-base-200/70 px-3 py-1.5">
		<ConfigProblemNotice />
	</div>
{/if}

{#snippet pane(id: PaneId | 'viewport', content: Snippet)}
	<div
		class="workspace-pane"
		class:workspace-pane--corner={showWindowResizeHandles && grid.corner === id}
		style={placementStyle(grid.panes[id])}
	>
		{@render content()}
	</div>
{/snippet}

{#snippet explorer()}<ModelSidebar />{/snippet}
{#snippet params()}<ModelWorkspace />{/snippet}
{#snippet readme()}<ReadmePane />{/snippet}
{#snippet viewport()}<CadViewport />{/snippet}

<div
	id="workspace-root"
	bind:this={workspaceEl}
	class="workspace grid min-h-0 flex-1 overflow-hidden"
	class:workspace--cards={studio.sectionStyle === 'cards'}
	style="grid-template-columns: {grid.templateColumns}; grid-template-rows: {grid.templateRows};"
>
	<!-- The grid places these, so the order here never changes and the viewport is never remounted. -->
	{@render pane('explorer', explorer)}
	{@render pane('params', params)}
	{#if grid.panes.readme}
		{@render pane('readme', readme)}
	{/if}
	{@render pane('viewport', viewport)}

	{#if grid.explorerSplitter}
		<Splitter
			orientation="horizontal"
			pane="the Explorer"
			style={placementStyle(grid.explorerSplitter)}
			onStart={() => workspaceLayout.startExplorerResize()}
			onEnd={() => workspaceLayout.save()}
			onReset={() => workspaceLayout.resetExplorerHeight()}
		/>
	{/if}
	{#each grid.columnSplitters as { column, placement, side } (column.width)}
		<Splitter
			orientation="vertical"
			pane={COLUMN_NAMES[column.width]}
			style={placementStyle(placement)}
			onStart={() => workspaceLayout.startColumnResize(column, side)}
			onEnd={() => workspaceLayout.save()}
			onReset={() => workspaceLayout.resetColumn(column)}
		/>
	{/each}
</div>

<OnboardingModal />
<SettingsModal />
<ManageLibrariesModal />
<PresetDetailsModal />
<CreatePresetModal />
<UpdatePresetModal />
<UpdateSourceModal />
<ManagePresetsModal />
<ExportModal />
<WindowResizeHandles />
