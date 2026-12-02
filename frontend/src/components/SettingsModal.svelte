<script lang="ts">
  import { tick, untrack } from 'svelte';
  import * as api from '../lib/api';
  import { nextTabIndex, pickInitialTab, SETTINGS_TABS, type SettingsTab } from '../lib/settingsTabs';
  import { studio } from '../lib/studioState.svelte';
  import type { ExportQuality } from '../lib/types';
  import Alert from './Alert.svelte';
  import AgentSkillPanel from './AgentSkillPanel.svelte';
  import DialogShell from './DialogShell.svelte';
  import PythonEnvPanel from './PythonEnvPanel.svelte';

  const TAB_LABELS: Record<SettingsTab, string> = {
    general: 'General',
    python: 'Python',
    agents: 'AI Agents',
  };

  let pythonPanel: PythonEnvPanel | undefined = $state();
  let skillPanel: AgentSkillPanel | undefined = $state();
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
    `SliderCAD ${studio.appVersion}${studio.os ? ` (${studio.os})` : ''}`
  );

  // Amber while an update is pending, green once the skill is installed and
  // current in at least one agent, no dot when it is not installed anywhere.
  let agentsDot = $derived<'ok' | 'warn' | 'none'>(
    studio.hasPendingSkillUpdate
      ? 'warn'
      : studio.skillsStatus?.targets.some((t) => t.status === 'up_to_date')
        ? 'ok'
        : 'none'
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
    formError = '';
    justSaved = false;
    clearTimeout(savedTimer);
    userPickedTab = false;
    skillPanel?.reset();
    // Until this open's probe lands, assume a previously unknown env is fine.
    const picked = pickInitialTab({
      envReady: envKnown ? envReady : true,
      hasPendingSkillUpdate: studio.hasPendingSkillUpdate,
    });
    activeTab = picked;
    await pythonPanel?.runProbe(pythonPath);
    await tick();
    envKnown = true;
    if (studio.settingsOpen && !userPickedTab && !envReady) {
      activeTab = 'python';
    }
  }

  let wasOpen = false;
  $effect(() => {
    const isOpen = studio.settingsOpen;
    if (!pythonPanel) return;
    if (isOpen && !wasOpen) {
      wasOpen = true;
      untrack(() => void initializeSettings());
      void studio.refreshSkillsStatus();
    } else if (!isOpen && wasOpen) {
      wasOpen = false;
    }
  });

  async function persistCurrentConfig(): Promise<void> {
    const resp = await api.saveConfig(
      studio.config.libraries ?? [],
      pythonPath.trim(),
      studio.config.export_dir ?? '',
      {
        editor_command: editorCommand.trim(),
        slicer_command: slicerCommand.trim(),
        export_quality: exportQuality,
      }
    );
    pythonPath = resp.config.python_path;
    editorCommand = resp.config.editor_command ?? '';
    slicerCommand = resp.config.slicer_command ?? '';
    exportQuality = resp.config.export_quality ?? 'standard';
    await studio.applySavedConfig(resp);
  }

  function isDirty(): boolean {
    return (
      pythonPath.trim() !== (studio.config.python_path ?? '').trim() ||
      editorCommand.trim() !== (studio.config.editor_command ?? '') ||
      slicerCommand.trim() !== (studio.config.slicer_command ?? '') ||
      exportQuality !== (studio.config.export_quality ?? 'standard')
    );
  }

  /**
   * Settings apply as they are changed: selects and the interpreter commit on
   * change, text commands on blur or Enter. A failed write leaves the field as
   * typed and reports why, so nothing is lost silently.
   */
  async function commit(): Promise<void> {
    if (saving || !studio.settingsOpen || !isDirty()) return;
    saving = true;
    formError = '';
    try {
      await persistCurrentConfig();
      flashSaved();
    } catch (err) {
      formError = err instanceof Error ? err.message : String(err);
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

<!-- The dot keeps its space while the probe and the skill check are in flight,
     so landing results colour it in place instead of widening the tab strip. -->
{#snippet tabDot(kind: 'ok' | 'warn' | 'none', label: string)}
  <span
    class="inline-block size-1.5 rounded-full {kind === 'none'
      ? 'invisible'
      : kind === 'ok'
        ? 'bg-success'
        : 'bg-warning'}"
    title={kind === 'none' ? undefined : label}
    role="img"
    aria-label={kind === 'none' ? '' : label}
    aria-hidden={kind === 'none'}
  ></span>
{/snippet}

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
    <div
      role="tablist"
      aria-label="Settings sections"
      class="tabs tabs-border tabs-sm border-b border-base-300/70"
    >
      {#each SETTINGS_TABS as tab, i (tab)}
        <button
          bind:this={tabEls[i]}
          type="button"
          role="tab"
          id="settings-tab-{tab}"
          class="tab h-8 gap-1.5 px-3 text-xs {activeTab === tab ? 'tab-active font-semibold' : ''}"
          aria-selected={activeTab === tab}
          aria-controls="settings-panel-{tab}"
          tabindex={activeTab === tab ? 0 : -1}
          onclick={() => selectTab(tab)}
          onkeydown={(e) => void handleTabKeydown(e, i)}
        >
          {TAB_LABELS[tab]}
          {#if tab === 'python'}
            {@render tabDot(
              !envKnown ? 'none' : envReady ? 'ok' : 'warn',
              envReady ? 'Python environment ready' : 'Python environment needs attention'
            )}
          {:else if tab === 'agents'}
            {@render tabDot(
              agentsDot,
              agentsDot === 'warn' ? 'Skill update available' : 'Skill installed'
            )}
          {/if}
        </button>
      {/each}
    </div>
  {/snippet}

  <!-- All panels stay mounted: PythonEnvPanel owns a running install and its SSE log. -->
  <div class="flex-1 flex flex-col text-xs">
    <div
      role="tabpanel"
      id="settings-panel-general"
      aria-labelledby="settings-tab-general"
      hidden={activeTab !== 'general'}
      class="flex-1 min-h-[min(32rem,calc(100vh-15rem))] space-y-5"
    >
      <div class="flex flex-col gap-1.5">
        <div class="space-y-0.5">
          <label class="text-xs font-semibold" for="settings-export-quality">
            Default STL / 3MF Quality
          </label>
          <p class="text-[11px] opacity-70">
            Mesh detail used when exporting STL or 3MF files. You can still change it for each export.
          </p>
        </div>
        <select
          id="settings-export-quality"
          bind:value={exportQuality}
          onchange={() => void commit()}
          class="select select-bordered select-sm w-full text-xs"
        >
          <option value="draft">Draft (fast, coarser mesh)</option>
          <option value="standard">Standard (balanced)</option>
          <option value="fine">Fine (high detail, larger files)</option>
          {#if exportQuality === 'custom'}
            <option value="custom">Custom</option>
          {/if}
        </select>
      </div>

      {#if studio.hasDesktop}
        <div class="flex flex-col gap-1.5">
          <div class="space-y-0.5">
            <label class="text-xs font-semibold" for="settings-editor-command">
              Editor Command (optional)
            </label>
            <p class="text-[11px] opacity-70">
              Program launched by <strong>Open in Editor</strong>. Leave blank to auto-detect.
            </p>
          </div>
          <input
            id="settings-editor-command"
            type="text"
            bind:value={editorCommand}
            onblur={() => void commit()}
            onkeydown={commitOnEnter}
            class="input input-bordered input-sm w-full font-mono text-xs"
            placeholder="Auto-detect (e.g. code, zed)"
          />
        </div>

        <div class="flex flex-col gap-1.5">
          <div class="space-y-0.5">
            <label class="text-xs font-semibold" for="settings-slicer-command">
              Slicer Command (optional)
            </label>
            <p class="text-[11px] opacity-70">
              Program launched by <strong>Open in Slicer</strong>. Leave blank to auto-detect.
            </p>
          </div>
          <input
            id="settings-slicer-command"
            type="text"
            bind:value={slicerCommand}
            onblur={() => void commit()}
            onkeydown={commitOnEnter}
            class="input input-bordered input-sm w-full font-mono text-xs"
            placeholder="Auto-detect (e.g. orca-slicer)"
          />
        </div>
      {/if}
    </div>

    <div
      role="tabpanel"
      id="settings-panel-python"
      aria-labelledby="settings-tab-python"
      hidden={activeTab !== 'python'}
      class="flex-1 min-h-[min(32rem,calc(100vh-15rem))] space-y-3"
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
    </div>

    <div
      role="tabpanel"
      id="settings-panel-agents"
      aria-labelledby="settings-tab-agents"
      hidden={activeTab !== 'agents'}
      class="flex-1 min-h-[min(32rem,calc(100vh-15rem))] space-y-3"
    >
      <p class="text-xs opacity-75">
        Teaches a local coding agent to write SliderCAD models in your own library folders.
      </p>
      <AgentSkillPanel bind:this={skillPanel} variant="settings" bind:installing={installingSkills} />
    </div>
  </div>

  {#snippet footer()}
    {#if formError}
      <Alert variant="error" compact class="mb-2">{formError}</Alert>
    {/if}
    <!-- Settings apply as they change, so the footer closes rather than commits
         and the only primary button is the open tab's own action. -->
    <!-- Equal side columns keep the version centred whatever the buttons weigh. -->
    <div class="grid grid-cols-[1fr_auto_1fr] items-center gap-3">
      <button
        type="button"
        class="btn btn-sm btn-ghost justify-self-start"
        disabled={busy}
        onclick={() => void openSetupWizard()}
      >
        Run Setup Wizard…
      </button>
      <span
        class="min-w-0 truncate justify-self-center text-[11px] font-mono opacity-60 select-text"
        title={versionLabel}
      >
        {versionLabel}
      </span>
      <div class="flex items-center justify-end gap-2 justify-self-end">
        <span class="text-[11px] opacity-60" aria-live="polite">
          {#if saving}
            Saving…
          {:else if justSaved}
            Saved
          {/if}
        </span>
        <button type="button" class="btn btn-sm btn-ghost" disabled={busy} onclick={closeModal}>
          Close
        </button>
      </div>
    </div>
  {/snippet}
</DialogShell>
