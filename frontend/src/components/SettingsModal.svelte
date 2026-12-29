<script lang="ts">
	import { tick, untrack } from 'svelte';
	import * as api from '../lib/api';
	import { formatAppVersion } from '../lib/appVersion';
	import { errorMessage } from '../lib/errors';
	import { onOpen } from '../lib/onOpen.svelte';
	import { nextTabIndex, pickInitialTab, SETTINGS_TABS, type SettingsTab } from '../lib/settingsTabs';
	import { studio } from '../lib/studioState.svelte';
	import type { ExportQuality } from '../lib/types';
	import { AGENT_GUIDE_URL } from '../lib/agentSkills';
	import Alert from './Alert.svelte';
	import AgentSkillPanel from './AgentSkillPanel.svelte';
	import DocLink from './DocLink.svelte';
	import AppearancePanel from './AppearancePanel.svelte';
	import AppUpdatePanel from './AppUpdatePanel.svelte';
	import CliCommandPanel from './CliCommandPanel.svelte';
	import DialogShell from './DialogShell.svelte';
	import PythonEnvPanel from './PythonEnvPanel.svelte';
	import ExportFolderField from './ExportFolderField.svelte';
	import FormField from './FormField.svelte';
	import HelpPanel from './HelpPanel.svelte';

	const TAB_LABELS: Record<SettingsTab, string> = {
		general: 'General',
		appearance: 'Appearance',
		python: 'Python',
		agents: 'AI Agents',
		help: 'Help',
	};

	let pythonPanel: PythonEnvPanel | undefined = $state();
	let skillPanel: AgentSkillPanel | undefined = $state();
	let updatePanel: AppUpdatePanel | undefined = $state();
	let cliPanel: CliCommandPanel | undefined = $state();
	let tabEls: Array<HTMLButtonElement | undefined> = $state([]);

	let activeTab = $state<SettingsTab>('general');
	let userPickedTab = false;

	let pythonPath = $state('');
	let envReady = $state(false);
	// False until the probe that runs on open has finished, so the Python tab
	// does not flash amber for a healthy environment.
	let envKnown = $state(false);
	let installingPython = $state(false);
	let installingSkills = $state(false);
	let editorCommand = $state('');
	let slicerCommand = $state('');
	let exportQuality = $state<ExportQuality>('standard');
	let exportDir = $state('');
	let checkForUpdates = $state(false);
	let saving = $state(false);
	let justSaved = $state(false);
	let savedTimer: ReturnType<typeof setTimeout> | undefined;
	let formError = $state('');

	function flashSaved(): void {
		justSaved = true;
		clearTimeout(savedTimer);
		savedTimer = setTimeout(() => (justSaved = false), 2000);
	}

	let libraryRoots = $derived((studio.config.libraries ?? []).map((l) => l.path));
	let busy = $derived(saving || installingPython || installingSkills);
	let versionLabel = $derived(
		`SliderCAD ${formatAppVersion(studio.appVersion)}${studio.os ? ` (${studio.os})` : ''}`,
	);

	function selectTab(tab: SettingsTab) {
		activeTab = tab;
		userPickedTab = true;
	}

	async function handleTabKeydown(e: KeyboardEvent, index: number) {
		const next = nextTabIndex(e.key, index, SETTINGS_TABS.length);
		if (next === null) return;
		e.preventDefault();
		selectTab(SETTINGS_TABS[next]);
		await tick();
		tabEls[next]?.focus();
	}

	async function initializeSettings() {
		pythonPath = studio.config.python_path || '';
		editorCommand = studio.config.editor_command ?? '';
		slicerCommand = studio.config.slicer_command ?? '';
		exportQuality = studio.config.export_quality ?? 'standard';
		exportDir = studio.config.export_dir;
		checkForUpdates = studio.updatesCheckEnabled;
		formError = '';
		justSaved = false;
		clearTimeout(savedTimer);
		userPickedTab = false;
		skillPanel?.reset();
		updatePanel?.reset();
		void cliPanel?.refresh();
		// Until this open's probe lands, assume a previously unknown env is fine.
		const picked = pickInitialTab({
			envReady: envKnown ? envReady : true,
			hasPendingAppUpdate: studio.hasPendingAppUpdate,
			hasPendingSkillUpdate: studio.hasPendingSkillUpdate,
		});
		activeTab = picked;
		await pythonPanel?.runProbe(pythonPath);
		await tick();
		if (studio.settingsOpen && !userPickedTab && !envReady) {
			activeTab = 'python';
		}
		envKnown = true;
	}

	// Seeing General acknowledges a new release; its Updates section still offers it.
	$effect(() => {
		if (studio.settingsOpen && envKnown && activeTab === 'general' && studio.hasPendingAppUpdate) {
			untrack(() => void studio.acknowledgeAppUpdate());
		}
	});

	// Seeing the AI Agents tab acknowledges a skill update; its rows still list what is out of date.
	$effect(() => {
		if (studio.settingsOpen && envKnown && activeTab === 'agents' && studio.hasPendingSkillUpdate) {
			untrack(() => void studio.acknowledgeSkillUpdate());
		}
	});

	onOpen(
		() => studio.settingsOpen && pythonPanel !== undefined,
		() => {
			void initializeSettings();
			void studio.refreshSkillsStatus();
		},
	);
	$effect(() => {
		// The next open probes again; until it lands the Python tab must not flash amber.
		if (!studio.settingsOpen) envKnown = false;
	});

	async function persistCurrentConfig(): Promise<void> {
		const resp = await api.saveConfig(studio.config.libraries ?? [], pythonPath.trim(), exportDir.trim(), {
			editor_command: editorCommand.trim(),
			slicer_command: slicerCommand.trim(),
			export_quality: exportQuality,
			// Sent only when changed, so an untouched setting keeps following the mode's default.
			check_for_updates: checkForUpdates !== studio.updatesCheckEnabled ? checkForUpdates : undefined,
		});
		pythonPath = resp.config.python_path;
		editorCommand = resp.config.editor_command ?? '';
		slicerCommand = resp.config.slicer_command ?? '';
		exportQuality = resp.config.export_quality ?? 'standard';
		exportDir = resp.config.export_dir;
		checkForUpdates = Boolean(resp.updates_check_enabled);
		await studio.applySavedConfig(resp);
	}

	function isDirty(): boolean {
		return (
			pythonPath.trim() !== (studio.config.python_path ?? '').trim()
			|| editorCommand.trim() !== (studio.config.editor_command ?? '')
			|| slicerCommand.trim() !== (studio.config.slicer_command ?? '')
			|| exportQuality !== (studio.config.export_quality ?? 'standard')
			|| exportDir.trim() !== studio.config.export_dir
			|| checkForUpdates !== studio.updatesCheckEnabled
		);
	}

	/**
	 * Settings apply as they are changed: selects and the interpreter commit on
	 * change, text commands on blur or Enter. A failed write leaves the field as
	 * typed and reports why, so nothing is lost silently.
	 */
	async function commit(): Promise<void> {
		if (saving || !studio.settingsOpen || !isDirty()) return;
		await reportSave(persistCurrentConfig());
	}

	/** Shows Saving…, then Saved or the error, for a write already under way. */
	async function reportSave(write: Promise<void>): Promise<void> {
		saving = true;
		formError = '';
		try {
			await write;
			flashSaved();
		} catch (err) {
			formError = errorMessage(err);
		} finally {
			saving = false;
		}
	}

	/** Enter commits the focused command field without closing the dialog. */
	function commitOnEnter(e: KeyboardEvent) {
		if (e.key !== 'Enter') return;
		e.preventDefault();
		(e.currentTarget as HTMLInputElement).blur();
	}

	async function openSetupWizard() {
		if (busy) return;
		await commit();
		if (formError) return;
		studio.openOnboarding();
	}

	function closeModal() {
		if (busy) return;
		studio.settingsOpen = false;
	}
</script>

<DialogShell
	bind:open={studio.settingsOpen}
	title="Settings"
	{busy}
	draggable
	resizable
	storageKey="settings"
	onclose={closeModal}
>
	{#snippet nav()}
		<div role="tablist" aria-label="Settings sections" class="tabs-border tabs border-b border-base-300/70 tabs-sm">
			{#each SETTINGS_TABS as tab, i (tab)}
				<button
					bind:this={tabEls[i]}
					type="button"
					role="tab"
					id="settings-tab-{tab}"
					class="tab h-8 px-3 text-xs {activeTab === tab ? 'tab-active font-semibold' : ''}"
					aria-selected={activeTab === tab}
					aria-controls="settings-panel-{tab}"
					tabindex={activeTab === tab ? 0 : -1}
					onclick={() => selectTab(tab)}
					onkeydown={(e) => void handleTabKeydown(e, i)}
				>
					{TAB_LABELS[tab]}
				</button>
			{/each}
		</div>
	{/snippet}

	<!-- All panels stay mounted: PythonEnvPanel owns a running install and its SSE log. -->
	<div class="flex flex-1 flex-col text-xs">
		<div
			role="tabpanel"
			id="settings-panel-general"
			aria-labelledby="settings-tab-general"
			hidden={activeTab !== 'general'}
			class="min-h-[min(32rem,calc(100vh-15rem))] flex-1 space-y-5"
		>
			<FormField label="Default STL / 3MF Quality" for="settings-export-quality">
				{#snippet help()}Mesh detail used when exporting STL or 3MF files. You can still change it for each
					model in the Export dialog.{/snippet}
				<select
					id="settings-export-quality"
					bind:value={exportQuality}
					onchange={() => void commit()}
					class="select-bordered select w-full text-xs select-sm"
				>
					<option value="draft">Draft (fast, coarser mesh)</option>
					<option value="standard">Standard (balanced)</option>
					<option value="fine">Fine (high detail, larger files)</option>
					{#if exportQuality === 'custom'}
						<option value="custom">Custom</option>
					{/if}
				</select>
			</FormField>

			<!-- Desktop only: in a browser exports download, and the editor and slicer run on another computer. -->
			{#if studio.hasDesktop}
				<ExportFolderField
					bind:value={exportDir}
					id="settings-export-dir"
					disabled={saving}
					oncommit={() => void commit()}
					onerror={(m) => (formError = m)}
				/>

				<FormField label="Editor Command" for="settings-editor-command">
					{#snippet help()}Program launched by <strong>Open in Editor</strong>, such as <code>code</code> or
						<code>zed</code>.{/snippet}
					<input
						id="settings-editor-command"
						type="text"
						bind:value={editorCommand}
						onblur={() => void commit()}
						onkeydown={commitOnEnter}
						class="input-bordered input w-full font-mono text-xs input-sm"
						placeholder="Auto-detect"
					/>
				</FormField>

				<FormField label="Slicer Command" for="settings-slicer-command">
					{#snippet help()}Program launched by <strong>Export to Slicer</strong> and
						<strong>Open in Slicer</strong>, such as
						<code>orca-slicer</code>.{/snippet}
					<input
						id="settings-slicer-command"
						type="text"
						bind:value={slicerCommand}
						onblur={() => void commit()}
						onkeydown={commitOnEnter}
						class="input-bordered input w-full font-mono text-xs input-sm"
						placeholder="Auto-detect"
					/>
				</FormField>
			{/if}

			<AppUpdatePanel
				bind:this={updatePanel}
				bind:checkForUpdates
				disabled={saving}
				onToggle={() => void commit()}
			/>
		</div>

		<div
			role="tabpanel"
			id="settings-panel-appearance"
			aria-labelledby="settings-tab-appearance"
			hidden={activeTab !== 'appearance'}
			class="min-h-[min(32rem,calc(100vh-15rem))] flex-1 space-y-5"
		>
			<AppearancePanel onSave={(write) => void reportSave(write)} />
		</div>

		<div
			role="tabpanel"
			id="settings-panel-python"
			aria-labelledby="settings-tab-python"
			hidden={activeTab !== 'python'}
			class="min-h-[min(32rem,calc(100vh-15rem))] flex-1 space-y-3"
		>
			<p class="text-xs opacity-75">
				The Python interpreter and build123d engine SliderCAD uses to run your models.
			</p>
			<PythonEnvPanel
				bind:this={pythonPanel}
				bind:selectedPythonPath={pythonPath}
				bind:envReady
				bind:installing={installingPython}
				{libraryRoots}
				disabled={saving}
				onSelectionChange={() => void commit()}
			/>
			<!-- The command runs on this computer, so a browser on another one has no use for it. -->
			{#if studio.hasDesktop}
				<CliCommandPanel bind:this={cliPanel} disabled={busy} />
			{/if}
		</div>

		<div
			role="tabpanel"
			id="settings-panel-agents"
			aria-labelledby="settings-tab-agents"
			hidden={activeTab !== 'agents'}
			class="min-h-[min(32rem,calc(100vh-15rem))] flex-1 space-y-3"
		>
			<p class="text-xs opacity-75">
				Set up your AI agent to create SliderCAD models: install the skill below, and open your SliderCAD folder
				in the agent. See the <DocLink href={AGENT_GUIDE_URL}>setup guide</DocLink> for details.
			</p>
			<AgentSkillPanel bind:this={skillPanel} variant="settings" bind:installing={installingSkills} />
		</div>

		<div
			role="tabpanel"
			id="settings-panel-help"
			aria-labelledby="settings-tab-help"
			hidden={activeTab !== 'help'}
			class="min-h-[min(32rem,calc(100vh-15rem))] flex-1 space-y-3"
		>
			<HelpPanel />
		</div>
	</div>

	{#snippet footer()}
		{#if formError}
			<Alert variant="error" compact class="mb-2">{formError}</Alert>
		{/if}
		<!-- Settings apply as they change, so the footer closes rather than commits
         and the only primary button is the open tab's own action. -->
		<!-- Equal side columns keep the version centred whatever the buttons weigh. -->
		<div class="grid grid-cols-[auto_1fr_auto] items-center gap-3">
			<button
				type="button"
				class="quiet-action btn justify-self-start btn-ghost whitespace-nowrap btn-sm"
				disabled={busy}
				onclick={() => void openSetupWizard()}
			>
				Run Setup Wizard…
			</button>
			<span
				class="path-text min-w-0 justify-self-center truncate select-text"
				title="SliderCAD {studio.appVersion}"
			>
				{versionLabel}
			</span>
			<div class="flex items-center justify-end gap-2 justify-self-end">
				<span class="hint" aria-live="polite">
					{#if saving}
						Saving…
					{:else if justSaved}
						Saved
					{/if}
				</span>
				<button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={closeModal}> Close </button>
			</div>
		</div>
	{/snippet}
</DialogShell>
