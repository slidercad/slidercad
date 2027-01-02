<script lang="ts">
	import { onMount, tick } from 'svelte';
	import AgentPane from './components/AgentPane.svelte';
	import Alert from './components/Alert.svelte';
	import AppBanner from './components/AppBanner.svelte';
	import CadViewport from './components/CadViewport.svelte';
	import ExportModal from './components/ExportModal.svelte';
	import GitDiffModal from './components/GitDiffModal.svelte';
	import Header from './components/Header.svelte';
	import ManageLayoutsModal from './components/ManageLayoutsModal.svelte';
	import ManageLibrariesModal from './components/ManageLibrariesModal.svelte';
	import ManagePresetsModal from './components/ManagePresetsModal.svelte';
	import ManageVariablesModal from './components/ManageVariablesModal.svelte';
	import ModelSidebar from './components/ModelSidebar.svelte';
	import ModelWorkspace from './components/ModelWorkspace.svelte';
	import OnboardingModal from './components/OnboardingModal.svelte';
	import PaneDragPreview from './components/PaneDragPreview.svelte';
	import PaneDock from './components/PaneDock.svelte';
	import ReadmePane from './components/ReadmePane.svelte';
	import PresetDetailsModal from './components/PresetDetailsModal.svelte';
	import ConfigProblemNotice from './components/ConfigProblemNotice.svelte';
	import ComparePresetModal from './components/ComparePresetModal.svelte';
	import CreatePresetModal from './components/CreatePresetModal.svelte';
	import DiagnosticsButton from './components/DiagnosticsButton.svelte';
	import DiagnosticsModal from './components/DiagnosticsModal.svelte';
	import UpdatePresetModal from './components/UpdatePresetModal.svelte';
	import SaveLayoutModal from './components/SaveLayoutModal.svelte';
	import SettingsModal from './components/SettingsModal.svelte';
	import SourceControlPane from './components/SourceControlPane.svelte';
	import Splitter from './components/Splitter.svelte';
	import StatusBar from './components/StatusBar.svelte';
	import TerminalPane from './components/TerminalPane.svelte';
	import UpdateSourceModal from './components/UpdateSourceModal.svelte';
	import VariablesPane from './components/VariablesPane.svelte';
	import WindowResizeHandles from './components/WindowResizeHandles.svelte';
	import { reportOpenModel } from './lib/api';
	import { PANE_IDS, placementStyle } from './lib/layout';
	import { isAllPanesKey, paneForKey } from './lib/paneHints';
	import { noteBeforeSlide } from './lib/paneMotion';
	import { sourceControl } from './lib/sourceControlState.svelte';
	import { studio } from './lib/studioState.svelte';
	import { isTextEntry } from './lib/textEntry';
	import { workspaceLayout } from './lib/workspaceLayout.svelte';

	let workspaceEl: HTMLDivElement | undefined = $state();
	let grid = $derived(workspaceLayout.grid);

	function dialogOpen(): boolean {
		return (
			studio.onboardingOpen
			|| studio.settingsOpen
			|| studio.librariesOpen
			|| studio.presetDetailsModalOpen
			|| studio.createPresetModalOpen
			|| studio.updatePresetModalOpen
			|| studio.comparePresetModalOpen
			|| studio.updateSourceModalOpen
			|| studio.managePresetsModalOpen
			|| studio.variables.modalOpen
			|| studio.exportModalOpen
			|| sourceControl.diffOpen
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

	// The panes stay where they are during a drag, and slide to their new places once it ends.
	let dragged = workspaceLayout.drag;
	$effect.pre(() => {
		const { drag } = workspaceLayout;
		if (workspaceEl && dragged && !drag) {
			void tick().then(noteBeforeSlide(workspaceEl, dragged.panes));
		}
		dragged = drag;
	});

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

	// The pane that Ctrl+F searches, which is the one of the two that was used last.
	let searchablePane: 'explorer' | 'params' = 'explorer';
	function notePaneUse({ target }: Event) {
		if (!(target instanceof Element)) return;
		const pane = target.closest<HTMLElement>('[data-workspace-pane]')?.dataset.workspacePane;
		if (pane === 'explorer' || pane === 'params') searchablePane = pane;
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
			if (searchablePane === 'params' && studio.canSearchParams) {
				studio.showTab('params');
				void studio.paramSearch.open();
			} else if (studio.hasLibraries) {
				studio.showTab('explorer');
				void studio.explorer.search.open();
			}
			return;
		}

		// Collapses all panes or opens them again (Ctrl+0). In a browser the key resets its zoom.
		if (studio.hasDesktop && isAllPanesKey(e)) {
			e.preventDefault();
			workspaceLayout.toggleAll();
			return;
		}

		// Shows a pane or collapses it (Ctrl+1 to Ctrl+6, following the dock order). In a browser the keys switch tabs.
		const pane = studio.hasDesktop ? paneForKey(e, workspaceLayout.dockIcons) : undefined;
		if (pane) {
			e.preventDefault();
			studio.togglePane(pane);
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
			if (studio.canExport) studio.exportModalOpen = true;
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
				void studio.rebuild();
			}
		}
	}

	// The user may come back from an editor or a terminal that used git.
	function handleWindowFocus() {
		if (studio.hasDesktop) sourceControl.refreshSoon();
	}

	// Lets slidercad-cli say what is on screen, once the values come to rest. A report that fails is made good
	// by the next one.
	$effect(() => {
		if (!studio.hasDesktop) return;
		const report = studio.openModelReport;
		const timer = setTimeout(() => void reportOpenModel(report).catch(() => {}), 200);
		return () => clearTimeout(timer);
	});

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

<svelte:window
	onkeydown={handleWindowKeydown}
	onmousedown={handleMouseButton}
	onmouseup={handleMouseButton}
	onfocus={handleWindowFocus}
	onpointerdown={notePaneUse}
	onfocusin={notePaneUse}
/>

<Header />

{#if studio.previousCrash}
	<AppBanner>
		<Alert variant="warning" compact onDismiss={() => studio.dismissPreviousCrash()}>
			{#snippet action()}
				<DiagnosticsButton class="h-6 min-h-0 btn-ghost px-2 btn-xs" />
			{/snippet}
			SliderCAD closed unexpectedly last time.
		</Alert>
	</AppBanner>
{/if}

{#if studio.viewWasOutdated}
	<AppBanner>
		<Alert variant="warning" compact onDismiss={() => studio.dismissOutdatedView()}>
			The 3D view was out of date and is being redrawn. Your export is up to date, as exports are built from
			scratch.
		</Alert>
	</AppBanner>
{/if}

{#if studio.workerError}
	<AppBanner>
		<Alert variant="error" compact onDismiss={() => (studio.workerError = '')}>
			{#snippet action()}
				<DiagnosticsButton class="h-6 min-h-0 btn-ghost px-2 btn-xs" />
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
	</AppBanner>
{/if}

{#if studio.configProblem}
	<AppBanner>
		<ConfigProblemNotice />
	</AppBanner>
{/if}

<div class="flex min-h-0 flex-1">
	<PaneDock />
	<!-- What a drag shows may reach over the dock. -->
	<div class="relative flex min-w-0 flex-1">
		<div
			id="workspace-root"
			bind:this={workspaceEl}
			class="workspace relative grid min-h-0 min-w-0 flex-1 grid-rows-1 overflow-hidden"
			class:workspace--cards={studio.sectionStyle === 'cards'}
			class:workspace--dragging={workspaceLayout.drag !== null}
			style="grid-template-columns: {grid.templateColumns};"
		>
			<!-- Each pane places itself in the grid, so the order here never changes and nothing is remounted by a move. -->
			<ModelSidebar />
			<ModelWorkspace />
			{#if workspaceLayout.frontOf('readme') === 'readme'}
				<ReadmePane />
			{/if}
			{#if PANE_IDS.includes('agent')}
				<AgentPane />
			{/if}
			{#if PANE_IDS.includes('terminal')}
				<TerminalPane />
			{/if}
			{#if PANE_IDS.includes('git')}
				<SourceControlPane />
			{/if}
			<VariablesPane />
			<div class="workspace-viewport" style={placementStyle(grid.viewport)}>
				<CadViewport />
			</div>

			{#each grid.slotSplitters as { side, column, slot, name, placement } (`${side}-${column}-${slot}`)}
				<Splitter
					orientation="horizontal"
					{side}
					pane={name}
					style={placementStyle(placement)}
					onStart={() => workspaceLayout.startSlotResize(side, column, slot)}
					onEnd={() => workspaceLayout.save()}
					onReset={() => workspaceLayout.resetSlots(side, column, slot)}
				/>
			{/each}
			{#each grid.columnSplitters as { side, column, name, placement } (`${side}-${column}`)}
				<Splitter
					orientation="vertical"
					{side}
					pane={name}
					style={placementStyle(placement)}
					onStart={() => workspaceLayout.startColumnResize(side, column)}
					onEnd={() => workspaceLayout.save()}
					onReset={() => workspaceLayout.resetColumn(side, column)}
				/>
			{/each}
		</div>
		<PaneDragPreview />
	</div>
</div>

<StatusBar />

<OnboardingModal />
<SettingsModal />
<ManageLibrariesModal />
<SaveLayoutModal />
<ManageLayoutsModal />
<PresetDetailsModal />
<CreatePresetModal />
<UpdatePresetModal />
<ComparePresetModal />
<UpdateSourceModal />
<ManagePresetsModal />
<ManageVariablesModal />
<ExportModal />
<GitDiffModal />
<DiagnosticsModal />
<WindowResizeHandles />
