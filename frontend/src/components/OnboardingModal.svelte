<script lang="ts">
  import { untrack } from 'svelte';
  import * as api from '../lib/api';
  import {
    findFolderClash,
    normalizePathKey,
    pathBasename,
    pathsEqual,
    suggestLibraryName,
  } from '../lib/paths';
  import { studio } from '../lib/studioState.svelte';
  import type {
    DetectedProject,
    Library,
    ProjectDirInfo,
    SetupDefaultsResponse,
  } from '../lib/types';
  import Alert from './Alert.svelte';
  import LibraryListEditor, {
    nextLibraryDraftUid,
    type LibraryDraft,
  } from './LibraryListEditor.svelte';
  import AgentSkillPanel from './AgentSkillPanel.svelte';
  import DialogShell from './DialogShell.svelte';
  import PythonEnvPanel from './PythonEnvPanel.svelte';

  type Step = 1 | 2 | 3;

  let step = $state<Step>(1);
  let loadingDefaults = $state(false);
  let defaults = $state<SetupDefaultsResponse | null>(null);

  // Step 1: libraries + optional starter library download + optional offline demo + optional global export override
  let libraries = $state<LibraryDraft[]>([]);
  let autoDetectedOnOpen = $state(false);
  let includeStarter = $state(false);
  let includeDemo = $state(false);
  let starterDir = $state('');
  let demoDir = $state('');
  let starterDirInfo = $state<ProjectDirInfo | null>(null);
  let inspectingStarter = $state(false);
  let starterDownloadedPath = $state('');
  let downloading = $state(false);
  let demoTargetDir = $state('');
  let step1Error = $state('');

  // The user's own library, created empty so new models and agent work have somewhere that is theirs.
  let includeMyModels = $state(false);
  let myModelsDir = $state('');
  let creatingMyModels = $state(false);

  let exportDir = $state('');

  // Step 3: AI agent skill
  let skillPanel: AgentSkillPanel | undefined = $state();
  let selectedSkillIds = $state<string[]>([]);
  let installingSkills = $state(false);
  let addLibraryContext = $state(true);

  // Libraries whose folders are missing AGENTS.md. An undefined flag means
  // the folder was never inspected, so it is left alone.
  let librariesNeedingContext = $derived(
    libraries.filter((l) => l.hasAgentsMD === false && !l.readOnly)
  );

  // Step 2: Python environment
  let selectedPythonPath = $state('');
  let envReady = $state(false);
  let installing = $state(false);
  let justInstalledVenv = $state(false);

  let completing = $state(false);
  let scaffoldingDemo = $state(false);
  let completeError = $state('');
  let busyNotice = $state('');

  let inspectTimer: ReturnType<typeof setTimeout> | null = null;

  let currentOs = $derived(studio.os || defaults?.os || '');
  let busy = $derived(
    downloading || installing || completing || scaffoldingDemo || installingSkills || creatingMyModels
  );
  let showSkipButton = $derived(studio.needsOnboarding);
  let detectedProjects = $derived<DetectedProject[]>(defaults?.detected_projects ?? []);
  let unaddedDetectedProjects = $derived(
    detectedProjects.filter(
      (proj) => !libraries.some((l) => pathsEqual(l.path, proj.path, currentOs))
    )
  );

  let defaultDemoDir = $derived.by(() => {
    const dl = defaults?.default_download_dir?.trim() ?? '';
    if (!dl) return '';
    const sep = dl.includes('\\') ? '\\' : '/';
    const clean = dl.replace(/[\\/]+$/, '');
    const idx = Math.max(clean.lastIndexOf('/'), clean.lastIndexOf('\\'));
    if (idx <= 0) return '';
    return `${clean.slice(0, idx)}${sep}demo`;
  });

  let demoAdded = $derived(
    (Boolean(demoTargetDir) &&
      libraries.some((l) => pathsEqual(l.path, demoTargetDir, currentOs))) ||
      (Boolean(demoDir.trim()) &&
        libraries.some((l) => pathsEqual(l.path, demoDir.trim(), currentOs))) ||
      (Boolean(defaultDemoDir) &&
        libraries.some((l) => pathsEqual(l.path, defaultDemoDir, currentOs)))
  );

  let downloadProgressPct = $derived.by<number | null>(() => {
    const p = studio.setupProgress;
    if (!p || p.task !== 'download') return null;
    if (
      p.stage === 'downloading' &&
      p.total_bytes &&
      p.total_bytes > 0 &&
      p.bytes_downloaded !== undefined
    ) {
      return Math.min(100, Math.round((p.bytes_downloaded / p.total_bytes) * 100));
    }
    if (
      p.stage === 'extracting' &&
      p.total_files &&
      p.total_files > 0 &&
      p.files_extracted !== undefined
    ) {
      return Math.min(100, Math.round((p.files_extracted / p.total_files) * 100));
    }
    return null;
  });

  let needsStarterDownload = $derived(
    includeStarter &&
      starterDir.trim() !== '' &&
      !pathsEqual(starterDownloadedPath, starterDir, currentOs)
  );
  let needsDemoScaffold = $derived(includeDemo && !demoAdded);
  let myModelsAdded = $derived(
    Boolean(myModelsDir.trim()) &&
      libraries.some((l) => pathsEqual(l.path, myModelsDir.trim(), currentOs))
  );
  let needsMyModels = $derived(includeMyModels && myModelsDir.trim() !== '' && !myModelsAdded);

  /**
   * Two of the folders Step 1 is about to create or fill are the same. Only the ones in use
   * count, so an unchecked option's default path never blocks the step.
   */
  let folderClash = $derived(
    findFolderClash(
      [
        ...(needsMyModels ? [{ label: 'My Models', path: myModelsDir }] : []),
        ...(needsStarterDownload ? [{ label: 'SliderCAD Models', path: starterDir }] : []),
        ...(needsDemoScaffold ? [{ label: 'the demo library', path: demoDir }] : []),
      ],
      currentOs
    )
  );

  let step1Blocked = $derived.by(() => {
    if (busy) return true;
    const validManualLibs = libraries.filter((l) => l.path.trim() !== '').length;
    const hasStarter = includeStarter && starterDir.trim() !== '';
    const hasDemo = (includeDemo && demoDir.trim() !== '') || demoAdded;
    const hasMyModels = includeMyModels && myModelsDir.trim() !== '';
    if (validManualLibs === 0 && !hasStarter && !hasDemo && !hasMyModels) return true;
    if (folderClash) return true;
    if (needsStarterDownload) {
      if (starterDirInfo?.exists && !starterDirInfo.is_dir) return true;
      if (starterDirInfo?.exists && !starterDirInfo.is_empty) return true;
    }
    return false;
  });

  function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  function effectiveLibraryRoots(): string[] {
    const out: string[] = [];
    const seen = new Set<string>();
    for (const lib of libraries) {
      const p = lib.path.trim();
      const key = normalizePathKey(p, currentOs);
      if (key && !seen.has(key)) {
        seen.add(key);
        out.push(p);
      }
    }
    if (includeStarter) {
      const sp = (starterDownloadedPath || starterDir).trim();
      const key = normalizePathKey(sp, currentOs);
      if (key && !seen.has(key)) {
        seen.add(key);
        out.push(sp);
      }
    }
    return out;
  }

  function finalLibrariesPayload(): Library[] {
    const out: Library[] = [];
    const seen = new Set<string>();
    for (const lib of libraries) {
      const p = lib.path.trim();
      const key = normalizePathKey(p, currentOs);
      if (!key || seen.has(key)) continue;
      seen.add(key);
      out.push({ id: lib.id, name: lib.name.trim(), path: p, read_only: Boolean(lib.readOnly) });
    }
    if (includeStarter) {
      const sp = (starterDownloadedPath || starterDir).trim();
      const key = normalizePathKey(sp, currentOs);
      if (key && !seen.has(key)) {
        seen.add(key);
        // Downloaded, so not the user's to edit: an update replaces it, and agents must not
        // put the user's work in it. The user can clear this in Manage Libraries.
        out.push({ id: '', name: 'SliderCAD Models', path: sp, read_only: true });
      }
    }
    return out;
  }

  // Reset the wizard each time it opens; DialogShell owns the native <dialog> state.
  let wasOpen = false;
  $effect(() => {
    const isOpen = studio.onboardingOpen;
    if (isOpen && !wasOpen) {
      wasOpen = true;
      untrack(() => void initializeWizard());
    } else if (!isOpen && wasOpen) {
      wasOpen = false;
      if (inspectTimer !== null) {
        clearTimeout(inspectTimer);
        inspectTimer = null;
      }
    }
  });

  async function initializeWizard() {
    step = 1;
    step1Error = '';
    starterDownloadedPath = '';
    includeDemo = false;
    includeMyModels = false;
    autoDetectedOnOpen = false;
    demoTargetDir = '';
    completeError = '';
    busyNotice = '';
    justInstalledVenv = false;
    starterDirInfo = null;
    studio.clearSetupStream();

    loadingDefaults = true;
    try {
      const def = await api.getSetupDefaults();
      defaults = def;
      starterDir = def.default_download_dir;
      myModelsDir = def.default_my_models_dir;
      demoDir = defaultDemoDir;
      exportDir = studio.config.export_dir ?? '';
      selectedPythonPath = studio.config.python_path || '';

      if ((studio.config.libraries?.length ?? 0) > 0) {
        const persisted = studio.config.libraries;
        const inspected = await Promise.all(
          persisted.map((lib) => api.inspectSetupDir(lib.path).catch(() => null))
        );
        libraries = persisted.map((lib, idx) => ({
          uid: nextLibraryDraftUid(),
          id: lib.id,
          name: lib.name,
          path: lib.path,
          modelCount: inspected[idx]?.ok ? inspected[idx].info.model_count : undefined,
          hasAgentsMD: inspected[idx]?.ok ? inspected[idx].info.has_agents_md : undefined,
          readOnly: Boolean(lib.read_only),
        }));
        includeStarter = false;
      } else if (def.detected_projects.length > 0) {
        autoDetectedOnOpen = true;
        libraries = def.detected_projects.map((p) => ({
          uid: nextLibraryDraftUid(),
          id: '',
          name: p.name,
          path: p.path,
          modelCount: p.model_count,
          hasAgentsMD: p.has_agents_md,
          readOnly: Boolean(p.source),
        }));
        includeStarter = false;
      } else {
        libraries = [];
        includeStarter = true;
      }
      // First setup: give the user a library of their own unless one they can edit was detected.
      // Detected published libraries start read-only, so they do not count.
      includeMyModels =
        (studio.config.libraries?.length ?? 0) === 0 && !libraries.some((l) => !l.readOnly);

      if (includeStarter && starterDir) {
        void runInspectStarterDir(starterDir);
      }
    } catch (err) {
      step1Error = err instanceof Error ? err.message : String(err);
    } finally {
      loadingDefaults = false;
    }
  }

  function scheduleInspectStarter(path: string) {
    if (inspectTimer !== null) {
      clearTimeout(inspectTimer);
      inspectTimer = null;
    }
    inspectTimer = setTimeout(() => {
      void runInspectStarterDir(path);
    }, 180);
  }

  async function runInspectStarterDir(path: string) {
    const trimmed = path.trim();
    if (!trimmed) {
      starterDirInfo = null;
      return;
    }
    inspectingStarter = true;
    try {
      const resp = await api.inspectSetupDir(trimmed);
      if (resp.ok) {
        starterDirInfo = resp.info;
      }
    } catch {
      starterDirInfo = null;
    } finally {
      inspectingStarter = false;
    }
  }

  function handleStarterDirInput(val: string) {
    starterDir = val;
    step1Error = '';
    if (!pathsEqual(starterDownloadedPath, val, currentOs)) {
      starterDownloadedPath = '';
    }
    scheduleInspectStarter(val);
  }

  function toggleIncludeStarter() {
    includeStarter = !includeStarter;
    step1Error = '';
    if (includeStarter && starterDir) {
      void runInspectStarterDir(starterDir);
    }
  }

  function addDetectedProject(proj: DetectedProject) {
    step1Error = '';
    if (libraries.some((l) => pathsEqual(l.path, proj.path, currentOs))) return;
    libraries = [
      ...libraries,
      {
        uid: nextLibraryDraftUid(),
        id: '',
        name: suggestLibraryName(
          proj.path,
          libraries.map((l) => l.name)
        ),
        path: proj.path,
        modelCount: proj.model_count,
        hasAgentsMD: proj.has_agents_md,
        readOnly: Boolean(proj.source),
      },
    ];
  }

  async function handleBrowseStarterDir() {
    try {
      const resp = await api.browseProject(starterDir);
      if (!resp.cancelled && resp.path) {
        handleStarterDirInput(resp.path);
      }
    } catch (err) {
      step1Error = err instanceof Error ? err.message : String(err);
    }
  }

  async function handleBrowseMyModelsDir() {
    try {
      const resp = await api.browseProject(myModelsDir);
      if (!resp.cancelled && resp.path) {
        myModelsDir = resp.path;
        step1Error = '';
      }
    } catch (err) {
      step1Error = err instanceof Error ? err.message : String(err);
    }
  }

  async function handleBrowseDemoDir() {
    try {
      const resp = await api.browseProject(demoDir || defaultDemoDir);
      if (!resp.cancelled && resp.path) {
        demoDir = resp.path;
        step1Error = '';
      }
    } catch (err) {
      step1Error = err instanceof Error ? err.message : String(err);
    }
  }

  async function handleBrowseExportDir() {
    try {
      const resp = await api.browseExportDir(exportDir || studio.defaultExportDir);
      if (!resp.cancelled && resp.path) {
        exportDir = resp.path;
      }
    } catch (err) {
      step1Error = err instanceof Error ? err.message : String(err);
    }
  }

  async function handleStep1Next() {
    step1Error = '';
    if (step1Blocked) return;

    if (needsMyModels) {
      creatingMyModels = true;
      try {
        const resp = await api.createLibrary(myModelsDir.trim());
        const path = resp.info?.path || myModelsDir.trim();
        // First in the list, so New Model and the starter prompt default to it.
        libraries = [
          {
            uid: nextLibraryDraftUid(),
            id: '',
            name: 'My Models',
            path,
            modelCount: resp.info?.model_count,
            hasAgentsMD: resp.info?.has_agents_md,
          },
          ...libraries,
        ];
        myModelsDir = path;
      } catch (err) {
        step1Error = err instanceof Error ? err.message : String(err);
        return;
      } finally {
        creatingMyModels = false;
      }
    }

    if (needsStarterDownload) {
      downloading = true;
      studio.clearSetupStream();
      try {
        const resp = await api.downloadStarterProject(
          starterDir.trim(),
          defaults?.default_archive_url ?? ''
        );
        if (!resp.ok) {
          if (!resp.cancelled) {
            step1Error = resp.error || 'Failed to download SliderCAD starter models.';
          }
          return;
        }
        if (resp.project_info) {
          starterDirInfo = resp.project_info;
          starterDir = resp.project_info.path;
          starterDownloadedPath = resp.project_info.path;
        } else {
          starterDownloadedPath = starterDir.trim();
        }
      } catch (err) {
        step1Error = err instanceof Error ? err.message : String(err);
        return;
      } finally {
        downloading = false;
      }
    }

    if (needsDemoScaffold) {
      scaffoldingDemo = true;
      try {
        const resp = await studio.scaffoldDemo(demoDir.trim() || undefined, {
          selectModel: false,
        });
        const targetDir = resp.target_dir?.trim() ?? '';
        if (targetDir) {
          demoTargetDir = targetDir;
          if (!libraries.some((l) => pathsEqual(l.path, targetDir, currentOs))) {
            libraries = [
              ...libraries,
              {
                uid: nextLibraryDraftUid(),
                id: resp.library_id || '',
                name: pathBasename(targetDir) || 'demo',
                path: targetDir,
                modelCount: 1,
                hasAgentsMD: true,
              },
            ];
          }
        }
      } catch (err) {
        step1Error = err instanceof Error ? err.message : String(err);
        return;
      } finally {
        scaffoldingDemo = false;
      }
    }

    step = 2;
  }

  async function handleCancelActiveTask() {
    try {
      await api.cancelSetupTask();
    } catch {
      // ignore
    }
  }

  /**
   * Finishes setup. Skills are installed first so a failure keeps the user on
   * Step 3 with Steps 1-2 still editable; library context runs after
   * completeSetup, because library IDs are assigned server-side on save.
   */
  async function handleFinish(installSkills = false) {
    completeError = '';
    if (installSkills && selectedSkillIds.length > 0) {
      const installed = await skillPanel?.install();
      if (!installed) return;
    }
    completing = true;
    try {
      const resp = await api.completeSetup({
        libraries: finalLibrariesPayload(),
        export_dir: exportDir.trim(),
        python_path: selectedPythonPath.trim(),
      });
      if (addLibraryContext && librariesNeedingContext.length > 0) {
        // Drafts carry no ID until the server assigns one, so resolve IDs from
        // the saved config by path rather than trusting the drafts.
        const ids = (resp.config.libraries ?? [])
          .filter((lib) =>
            librariesNeedingContext.some((draft) => pathsEqual(lib.path, draft.path, currentOs))
          )
          .map((lib) => lib.id)
          .filter(Boolean);
        if (ids.length > 0) {
          try {
            await api.initLibraryContext(ids);
          } catch {
            // Scaffolding is a convenience; never block finishing setup.
          }
        }
      }
      await studio.finishOnboarding(resp);
    } catch (err) {
      completeError = err instanceof Error ? err.message : String(err);
    } finally {
      completing = false;
    }
  }

  function handleCloseWizard() {
    if (busy) {
      busyNotice = 'Please wait for the active setup step to finish or click Cancel first.';
      return;
    }
    if (showSkipButton) {
      void studio.skipOnboarding();
      return;
    }
    studio.clearSetupStream();
    studio.onboardingOpen = false;
  }

  async function handleSkip() {
    if (busy) {
      busyNotice = 'Please wait for the active setup step to finish or click Cancel first.';
      return;
    }
    await studio.skipOnboarding();
  }

  /** Completed steps are clickable; forward jumps stay blocked. */
  function goToStep(target: Step) {
    if (busy || target >= step) return;
    step = target;
    completeError = '';
    busyNotice = '';
  }

  const STEPS: ReadonlyArray<{ n: Step; label: string }> = [
    { n: 1, label: 'Model Libraries' },
    { n: 2, label: 'Python & build123d' },
    { n: 3, label: 'AI Agent' },
  ];

  function stepDone(n: Step): boolean {
    return n < step || (n === 2 && step === 2 && envReady && !installing);
  }
</script>

<DialogShell
  bind:open={studio.onboardingOpen}
  title="Welcome to SliderCAD"
  subtitle="Choose your build123d model libraries and configure the Python CAD environment."
  {busy}
  draggable
  resizable
  storageKey="onboarding"
  onclose={handleCloseWizard}
>
  {#snippet nav()}
    <div role="group" aria-label="Setup steps" class="tabs tabs-border tabs-sm border-b border-base-300/70">
      {#each STEPS as { n, label } (n)}
        {@const done = stepDone(n)}
        <button
          type="button"
          class="tab h-8 gap-2 px-3 text-xs {step === n ? 'tab-active font-semibold' : ''}"
          class:tab-disabled={n > step}
          aria-current={step === n ? 'step' : undefined}
          disabled={n > step || (n < step && busy)}
          onclick={() => goToStep(n)}
        >
          <span
            class="w-4 h-4 rounded-full flex items-center justify-center text-[10px] font-bold shrink-0 {done
              ? 'bg-success text-success-content'
              : step === n
                ? 'bg-primary text-primary-content'
                : 'bg-base-300 text-base-content'}"
          >
            {#if done}
              <svg xmlns="http://www.w3.org/2000/svg" class="w-2.5 h-2.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="3.2" aria-hidden="true">
                <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
              </svg>
            {:else}
              {n}
            {/if}
          </span>
          <span>{label}</span>
        </button>
      {/each}
    </div>
  {/snippet}

  <div class="space-y-4">
    {#if busyNotice}
      <Alert variant="warning">{busyNotice}</Alert>
    {/if}

    {#if step === 1}
      <!-- STEP 1: Multi-Library Selection -->
      <div class="space-y-4">
        {#if loadingDefaults}
          <div class="flex items-center gap-2 text-xs opacity-70 py-4">
            <span class="loading loading-spinner loading-xs"></span>
            <span>Detecting local libraries…</span>
          </div>
        {:else}
          <!-- Unadded detected local libraries -->
          {#if unaddedDetectedProjects.length > 0}
            <div class="space-y-1.5">
              <div class="text-[11px] font-semibold opacity-75">
                Detected local {unaddedDetectedProjects.length === 1 ? 'library' : 'libraries'}
              </div>
              <div class="space-y-1.5">
                {#each unaddedDetectedProjects as proj (proj.path)}
                  <div
                    class="w-full rounded-field border border-base-300 bg-base-100 px-3 py-2 flex items-center justify-between gap-2"
                  >
                    <div class="flex items-center gap-2 min-w-0">
                      <span class="font-mono text-xs truncate">{proj.path}</span>
                      <span class="badge badge-xs badge-neutral shrink-0">
                        {proj.model_count} model{proj.model_count === 1 ? '' : 's'}
                      </span>
                    </div>
                    <button
                      type="button"
                      class="btn btn-xs btn-ghost shrink-0"
                      disabled={busy}
                      onclick={() => addDetectedProject(proj)}
                    >
                      + Add
                    </button>
                  </div>
                {/each}
              </div>
            </div>
          {/if}

          <!-- The user's own library: where new models and agent work go -->
          {#if !myModelsAdded}
            <div
              class="rounded-box border p-3 space-y-2.5 transition-colors {includeMyModels
                ? 'border-primary bg-base-200/50'
                : 'border-base-300'}"
            >
              <label class="flex items-start gap-2.5 cursor-pointer">
                <input
                  type="checkbox"
                  class="checkbox checkbox-xs checkbox-primary mt-0.5 shrink-0"
                  bind:checked={includeMyModels}
                  disabled={busy}
                  onchange={() => (step1Error = '')}
                />
                <div class="space-y-0.5 min-w-0">
                  <div class="font-semibold text-xs">Create a library for your own models</div>
                  <p class="text-[11px] opacity-70 leading-snug">
                    An empty <strong>My Models</strong> folder. Models you create, and the ones your
                    AI assistant writes for you, go here.
                  </p>
                </div>
              </label>
              {#if includeMyModels}
                <div class="pl-6">
                  <div class="join w-full">
                    <input
                      id="onboarding-my-models-dir"
                      type="text"
                      bind:value={myModelsDir}
                      oninput={() => (step1Error = '')}
                      disabled={busy}
                      aria-label="Folder for your own models"
                      class="input input-bordered input-xs join-item w-full font-mono text-[11px]"
                      placeholder="/path/to/my-models"
                    />
                    {#if studio.hasDesktop}
                      <button
                        type="button"
                        class="btn btn-xs btn-neutral join-item"
                        disabled={busy}
                        onclick={handleBrowseMyModelsDir}
                      >
                        Browse
                      </button>
                    {/if}
                  </div>
                </div>
              {/if}
            </div>
          {/if}

          <!-- Starter Library Option (primary recommended path) -->
          <div
            class="rounded-box border p-3 space-y-2.5 transition-colors {includeStarter
              ? 'border-primary bg-base-200/50'
              : 'border-base-300'}"
          >
            <label class="flex items-start gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                class="checkbox checkbox-xs checkbox-primary mt-0.5 shrink-0"
                checked={includeStarter}
                disabled={busy}
                onchange={toggleIncludeStarter}
              />
              <div class="space-y-0.5 min-w-0">
                <div class="font-semibold text-xs">
                  Download SliderCAD starter models
                </div>
                <p class="text-[11px] opacity-70 leading-snug">
                  Download the official SliderCAD models from GitHub to use and learn from. It is
                  read-only, so updates never overwrite your work; your presets still save.
                </p>
              </div>
            </label>

            {#if includeStarter}
              <div class="pl-6 space-y-1.5">
                <div class="join w-full">
                  <input
                    id="onboarding-starter-dir"
                    type="text"
                    value={starterDir}
                    oninput={(e) => handleStarterDirInput((e.currentTarget as HTMLInputElement).value)}
                    disabled={busy}
                    class="input input-bordered input-xs join-item w-full font-mono text-[11px]"
                    placeholder="/path/to/slidercad-models"
                  />
                  {#if studio.hasDesktop}
                    <button
                      type="button"
                      class="btn btn-xs btn-neutral join-item"
                      disabled={busy}
                      onclick={handleBrowseStarterDir}
                    >
                      Browse
                    </button>
                  {/if}
                </div>

                {#if inspectingStarter || (starterDownloadedPath && pathsEqual(starterDownloadedPath, starterDir, currentOs)) || (starterDirInfo?.exists && (!starterDirInfo.is_dir || !starterDirInfo.is_empty))}
                  <div class="text-[11px]">
                    {#if inspectingStarter}
                      <span class="opacity-60">Checking destination folder…</span>
                    {:else if starterDownloadedPath && pathsEqual(starterDownloadedPath, starterDir, currentOs)}
                      <span class="text-success font-medium">
                        ✓ Starter library downloaded ({starterDirInfo?.model_count ?? 0} models found).
                      </span>
                    {:else if starterDirInfo?.exists && !starterDirInfo.is_dir}
                      <span class="text-error">Path exists and is a file, not a folder.</span>
                    {:else if starterDirInfo?.exists && !starterDirInfo.is_empty}
                      <Alert variant="warning" title="Folder is not empty" class="mt-1">
                        <p>
                          {#if starterDirInfo.has_models}
                            This folder already has {starterDirInfo.model_count} model{starterDirInfo.model_count === 1 ? '' : 's'}.
                          {:else}
                            This folder is not empty.
                          {/if}
                          The library downloads into a folder of its own, so it never mixes with
                          your files. Choose a new folder name, such as
                          <code>slidercad-models-2</code>.
                        </p>
                      </Alert>
                    {/if}
                  </div>
                {/if}
              </div>
            {/if}
          </div>

          <!-- Offline Built-in Demo Option (secondary fallback) -->
          <div
            class="rounded-box border p-3 space-y-2.5 transition-colors {includeDemo || demoAdded
              ? 'border-primary bg-base-200/50'
              : 'border-base-300'}"
          >
            <label class="flex items-start gap-2.5 {demoAdded ? 'cursor-default' : 'cursor-pointer'}">
              <input
                type="checkbox"
                class="checkbox checkbox-xs checkbox-primary mt-0.5 shrink-0"
                checked={includeDemo || demoAdded}
                disabled={busy || demoAdded}
                onchange={() => {
                  includeDemo = !includeDemo;
                  step1Error = '';
                }}
              />
              <div class="space-y-0.5 min-w-0">
                <div class="font-semibold text-xs flex items-center gap-2">
                  <span>Include offline demo library</span>
                  {#if demoAdded}
                    <span class="badge badge-xs badge-success badge-outline">Added</span>
                  {/if}
                </div>
                <p class="text-[11px] opacity-70 leading-snug">
                  Create the built-in parametric demo library locally (no internet required).
                </p>
              </div>
            </label>

            {#if includeDemo && !demoAdded}
              <div class="pl-6">
                <div class="join w-full">
                  <input
                    id="onboarding-demo-dir"
                    type="text"
                    bind:value={demoDir}
                    oninput={() => (step1Error = '')}
                    disabled={busy}
                    class="input input-bordered input-xs join-item w-full font-mono text-[11px]"
                    placeholder="/path/to/demo"
                  />
                  {#if studio.hasDesktop}
                    <button
                      type="button"
                      class="btn btn-xs btn-neutral join-item"
                      disabled={busy}
                      onclick={handleBrowseDemoDir}
                    >
                      Browse
                    </button>
                  {/if}
                </div>
              </div>
            {/if}
          </div>

          <!-- Selected Local Libraries List -->
          {#snippet localLibrariesSubtitle()}
            {#if autoDetectedOnOpen && libraries.length > 0}
              <p class="text-[11px] opacity-65 mt-0.5">
                Setup automatically detected and added the local libraries below.
              </p>
            {/if}
          {/snippet}

          <LibraryListEditor
            bind:libraries
            title="Local Libraries"
            subtitle={localLibrariesSubtitle}
            os={currentOs}
            {busy}
            onError={(msg) => (step1Error = msg)}
          />

          <!-- Optional Export Folder -->
          <div class="form-control">
            <label class="label py-1" for="onboarding-export-dir">
              <span class="label-text text-xs font-semibold">Export Folder (optional)</span>
            </label>
            <div class="join w-full">
              <input
                id="onboarding-export-dir"
                type="text"
                bind:value={exportDir}
                disabled={busy}
                class="input input-bordered input-sm join-item w-full font-mono text-xs"
                placeholder={studio.defaultExportDir}
              />
              {#if studio.hasDesktop}
                <button
                  type="button"
                  class="btn btn-sm btn-neutral join-item"
                  disabled={busy}
                  onclick={handleBrowseExportDir}
                >
                  Browse
                </button>
              {/if}
            </div>
          </div>

          <!-- Download Progress -->
          {#if downloading}
            <div class="rounded-box bg-base-200 border border-base-300 p-3 space-y-2 text-xs">
              <div class="flex items-center justify-between gap-2">
                <span class="font-medium truncate">
                  {studio.setupProgress?.message || 'Downloading SliderCAD starter models…'}
                </span>
                <button
                  type="button"
                  class="btn btn-xs btn-ghost text-error"
                  onclick={handleCancelActiveTask}
                >
                  Cancel
                </button>
              </div>
              {#if downloadProgressPct !== null}
                <progress
                  class="progress progress-primary w-full"
                  value={downloadProgressPct}
                  max="100"
                ></progress>
              {:else}
                <progress class="progress progress-primary w-full"></progress>
              {/if}
              {#if studio.setupProgress?.bytes_downloaded}
                <div class="text-[11px] opacity-70 font-mono">
                  {formatBytes(studio.setupProgress.bytes_downloaded)}
                  {#if studio.setupProgress.total_bytes && studio.setupProgress.total_bytes > 0}
                    / {formatBytes(studio.setupProgress.total_bytes)}
                  {/if}
                </div>
              {/if}
            </div>
          {/if}

          {#if folderClash}
            <Alert variant="warning">{folderClash}</Alert>
          {/if}
          {#if step1Error}
            <Alert variant="error">{step1Error}</Alert>
          {/if}
        {/if}
      </div>

    {:else if step === 2}
      <!-- STEP 2: Python & build123d Environment -->
      <div class="space-y-4">
        <PythonEnvPanel
          bind:selectedPythonPath
          bind:envReady
          bind:installing
          bind:justInstalledVenv
          installSuccessHint="Click Continue to set up your AI coding agent."
          libraryRoots={effectiveLibraryRoots()}
          os={currentOs}
          studioVenvDirFallback={defaults?.studio_venv_dir ?? ''}
          disabled={completing}
          autoProbe={true}
        />

        <!-- Ready Banner -->
        {#if envReady && !installing && !justInstalledVenv}
          <Alert variant="success">
            Click <strong>Continue</strong> to set up your AI coding agent.
          </Alert>
        {/if}

        {#if completeError}
          <Alert variant="error">{completeError}</Alert>
        {/if}
      </div>

    {:else}
      <!-- STEP 3: AI Coding Agent Skill -->
      <div class="space-y-4">
        <div class="space-y-1">
          <p class="text-xs opacity-80">
            SliderCAD ships a skill that teaches a local coding agent how to write its models.
            Install it for the agent you use, then open your library folder in that agent. Or skip
            and do it later from Settings.
          </p>
        </div>

        <AgentSkillPanel
          bind:this={skillPanel}
          variant="wizard"
          bind:selectedIds={selectedSkillIds}
          bind:installing={installingSkills}
        />

        {#if librariesNeedingContext.length > 0}
          <label class="flex items-start gap-2 cursor-pointer pt-1 border-t border-base-300/70">
            <input
              type="checkbox"
              class="checkbox checkbox-xs mt-0.5 shrink-0"
              disabled={busy}
              bind:checked={addLibraryContext}
            />
            <span class="text-[11px]">
              Add <code>AGENTS.md</code> to
              {librariesNeedingContext.length === 1
                ? '1 library that is missing it'
                : `${librariesNeedingContext.length} libraries that are missing it`}. Existing
              files are never overwritten.
            </span>
          </label>
        {/if}

        {#if completeError}
          <Alert variant="error">{completeError}</Alert>
        {/if}
      </div>

    {/if}
  </div>

  {#snippet footer()}
    {#if step === 1}
      <div class="flex items-center justify-between gap-2">
        {#if showSkipButton}
          <button
            type="button"
            class="btn btn-sm btn-ghost"
            disabled={busy}
            onclick={handleSkip}
          >
            Skip for now
          </button>
        {:else}
          <div></div>
        {/if}
        <button
          type="button"
          class="btn btn-sm btn-primary"
          disabled={step1Blocked || loadingDefaults}
          onclick={handleStep1Next}
        >
          {#if downloading}
            <span class="loading loading-spinner loading-xs"></span>
            Downloading…
          {:else if scaffoldingDemo}
            <span class="loading loading-spinner loading-xs"></span>
            Creating demo…
          {:else if needsStarterDownload}
            Download & Continue
          {:else}
            Continue
          {/if}
        </button>
      </div>
    {:else if step === 2}
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="btn btn-sm btn-ghost"
            disabled={busy}
            onclick={() => goToStep(1)}
          >
            Back
          </button>
          {#if showSkipButton}
            <button
              type="button"
              class="btn btn-sm btn-ghost opacity-75"
              disabled={busy}
              onclick={handleSkip}
            >
              Skip for now
            </button>
          {/if}
        </div>

        <button
          type="button"
          class="btn btn-sm btn-primary"
          disabled={busy || !envReady}
          onclick={() => {
            completeError = '';
            step = 3;
          }}
        >
          Continue
        </button>
      </div>
    {:else}
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="btn btn-sm btn-ghost"
            disabled={busy}
            onclick={() => goToStep(2)}
          >
            Back
          </button>
          <button
            type="button"
            class="btn btn-sm btn-ghost opacity-75"
            disabled={busy}
            onclick={() => void handleFinish(false)}
          >
            Skip &amp; Finish
          </button>
        </div>

        <button
          type="button"
          class="btn btn-sm btn-primary"
          disabled={busy}
          onclick={() => void handleFinish(true)}
        >
          {#if completing || installingSkills}
            <span class="loading loading-spinner loading-xs"></span>
            {installingSkills ? 'Installing…' : 'Saving…'}
          {:else if selectedSkillIds.length > 0}
            Install &amp; Finish
          {:else}
            Finish
          {/if}
        </button>
      </div>
    {/if}
  {/snippet}
</DialogShell>
