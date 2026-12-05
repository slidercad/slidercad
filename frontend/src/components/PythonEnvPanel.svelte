<script lang="ts">
  import { onMount } from 'svelte';
  import * as api from '../lib/api';
  import { pathsEqual } from '../lib/paths';
  import { studio } from '../lib/studioState.svelte';
  import type { PythonCandidate, SetupProbeResponse } from '../lib/types';
  import Alert from './Alert.svelte';

  interface Props {
    selectedPythonPath?: string;
    envReady?: boolean;
    installing?: boolean;
    justInstalledVenv?: boolean;
    installSuccessHint?: string;
    libraryRoots: string[];
    os?: string;
    studioVenvDirFallback?: string;
    disabled?: boolean;
    autoProbe?: boolean;
    onSelectionChange?: () => void;
  }

  let {
    selectedPythonPath = $bindable<string>(''),
    envReady = $bindable<boolean>(false),
    installing = $bindable<boolean>(false),
    justInstalledVenv = $bindable<boolean>(false),
    installSuccessHint = '',
    libraryRoots,
    os = studio.os,
    studioVenvDirFallback = '',
    disabled = false,
    autoProbe = false,
    onSelectionChange,
  }: Props = $props();

  const selectId = $props.id();

  let probing = $state(false);
  let probe = $state<SetupProbeResponse | null>(null);
  let probeError = $state('');
  let installError = $state('');
  let showInstallLogs = $state(true);
  let showManagedVenvOption = $state(false);
  let interpreterPickerOpen = $state(false);
  let interpreterPickerInitialized = $state(false);
  let logContainerEl: HTMLPreElement | undefined = $state();

  let selectedCandidate = $derived.by<PythonCandidate | null>(() => {
    if (!probe || probe.candidates.length === 0) return null;
    if (selectedPythonPath) {
      const exact = probe.candidates.find((c) => pathsEqual(c.path, selectedPythonPath, os));
      if (exact) return exact;
    }
    return probe.recommended ?? probe.candidates[0] ?? null;
  });

  let managedPythonVersion = $derived(probe?.managed_python_version || '3.14');

  function isBuild123dOk(cand: PythonCandidate | null): boolean {
    if (!cand || cand.error || !cand.version_ok || !cand.has_build123d) return false;
    return cand.build123d_version_ok !== false;
  }

  let isReady = $derived(isBuild123dOk(selectedCandidate));

  let build123dOutdated = $derived(
    Boolean(
      selectedCandidate &&
        !selectedCandidate.error &&
        selectedCandidate.version_ok &&
        selectedCandidate.has_build123d &&
        selectedCandidate.build123d_version_ok === false
    )
  );

  // build123d alone cannot render: the worker tessellates only through ocp_tessellate.
  let canRender = $derived(
    Boolean(isReady && selectedCandidate?.has_ocp_tessellate)
  );

  let canInstallEnv = $derived(!canRender);
  let hasReadyStudioVenv = $derived(
    Boolean(
      probe?.candidates.some(
        (c) => c.source === 'studio_venv' && isBuild123dOk(c) && c.has_ocp_tessellate
      )
    )
  );
  let canOfferOptionalManagedVenv = $derived(
    Boolean(
      probe &&
        canRender &&
        selectedCandidate?.source !== 'studio_venv' &&
        !hasReadyStudioVenv
    )
  );

  $effect(() => {
    envReady = canRender;
  });

  // Auto-scroll live install log box as new SSE lines arrive
  $effect(() => {
    const _len = studio.setupLogs.length;
    if (logContainerEl && showInstallLogs && _len > 0) {
      logContainerEl.scrollTop = logContainerEl.scrollHeight;
    }
  });

  onMount(() => {
    if (autoProbe) {
      void runProbe(selectedPythonPath);
    }
  });

  function sourceLabel(cand: PythonCandidate): string {
    switch (cand.source) {
      case 'studio_venv':
        return 'Managed venv';
      case 'library_venv':
        return cand.source_detail ? `Library .venv (${cand.source_detail})` : 'Library .venv';
      case 'configured':
        return 'Selected';
      case 'path':
        return 'System PATH';
      case 'conda':
        return 'Conda';
      case 'pyenv':
        return 'pyenv';
      case 'system':
        return 'System';
      default:
        return cand.source || 'Python';
    }
  }

  export async function runProbe(explicitPython = selectedPythonPath): Promise<void> {
    probing = true;
    probeError = '';
    try {
      const resp = await api.probeSetup(libraryRoots, explicitPython);
      probe = resp;
      if (resp.recommended) {
        selectedPythonPath = resp.recommended.path;
      } else if (resp.candidates.length > 0) {
        selectedPythonPath = resp.candidates[0].path;
      }
      if (!interpreterPickerInitialized) {
        const active =
          resp.candidates.find((c) => pathsEqual(c.path, selectedPythonPath, os)) ??
          resp.recommended ??
          resp.candidates[0] ??
          null;
        interpreterPickerOpen = !isBuild123dOk(active);
        interpreterPickerInitialized = true;
      }
    } catch (err) {
      probeError = err instanceof Error ? err.message : String(err);
    } finally {
      probing = false;
    }
  }

  function selectCandidate(path: string) {
    selectedPythonPath = path;
    onSelectionChange?.();
  }

  async function handleBrowsePython() {
    try {
      const resp = await api.browsePython(selectedPythonPath || libraryRoots[0] || '');
      if (!resp.cancelled && resp.path) {
        selectedPythonPath = resp.path;
        onSelectionChange?.();
        await runProbe(resp.path);
      }
    } catch (err) {
      probeError = err instanceof Error ? err.message : String(err);
    }
  }

  async function handleInstallEnv() {
    installError = '';
    justInstalledVenv = false;
    installing = true;
    showInstallLogs = true;
    studio.clearSetupStream();

    try {
      const resp = await api.installSetupEnv({
        library_roots: libraryRoots,
      });
      if (!resp.ok) {
        if (!resp.cancelled) {
          installError = resp.error || 'Failed to set up Python environment.';
        }
        return;
      }
      if (resp.python_path) {
        selectedPythonPath = resp.python_path;
      }
      await runProbe(resp.python_path || '');
      showManagedVenvOption = false;
      justInstalledVenv = true;
      interpreterPickerOpen = false;
      showInstallLogs = false;
      onSelectionChange?.();
    } catch (err) {
      installError = err instanceof Error ? err.message : String(err);
    } finally {
      installing = false;
    }
  }

  async function handleCancelActiveTask() {
    try {
      await api.cancelSetupTask();
    } catch {
      // ignore
    }
  }
</script>

<div class="space-y-3">
  <div class="rounded-box bg-base-200 border border-base-300 p-4 space-y-3">
    <div class="flex items-start justify-between gap-2">
      <span class="text-xs font-semibold uppercase tracking-wider opacity-75">
        Python Environment
      </span>
      <button
        type="button"
        class="btn btn-ghost btn-xs btn-square"
        title="Re-check Python environment"
        aria-label="Re-check Python environment"
        disabled={disabled || probing || installing}
        onclick={() => void runProbe(selectedPythonPath)}
      >
        <svg
          xmlns="http://www.w3.org/2000/svg"
          class="h-3.5 w-3.5"
          class:animate-spin={probing}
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
    </div>

    {#if !studio.hasDesktop}
      <div class="join w-full">
        <input
          type="text"
          bind:value={selectedPythonPath}
          disabled={disabled || probing || installing}
          onblur={() => onSelectionChange?.()}
          placeholder="/path/to/python3 (or venv/bin/python)"
          aria-label="Python executable path"
          class="input input-bordered input-xs join-item w-full font-mono text-[11px]"
          onkeydown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault();
              onSelectionChange?.();
              void runProbe(selectedPythonPath);
            }
          }}
        />
        <button
          type="button"
          class="btn btn-xs btn-neutral join-item"
          disabled={disabled || probing || installing || !selectedPythonPath.trim()}
          onclick={() => {
            onSelectionChange?.();
            void runProbe(selectedPythonPath);
          }}
        >
          Check
        </button>
      </div>
    {/if}

    {#if (probing && !probe) || (!probe && !probeError)}
      <div class="flex items-center gap-2 text-xs opacity-75 py-2">
        <span class="loading loading-spinner loading-xs"></span>
        <span>Scanning for Python and build123d…</span>
      </div>
    {:else}
      {@const pythonOk = Boolean(selectedCandidate && !selectedCandidate.error && selectedCandidate.version_ok)}
      {@const showPythonOk = pythonOk && !installing}
      {@const showBuild123dOk = isReady && !installing}
      {@const hasTessellate = Boolean(selectedCandidate && !selectedCandidate.error && selectedCandidate.has_ocp_tessellate)}
      {@const showTessellateOk = hasTessellate && !installing}
      <div class="space-y-3 transition-opacity" class:opacity-55={installing}>
      <!-- Check 1: Python interpreter -->
      <div class="flex items-start gap-2.5 text-xs">
        <span
          class="w-4 h-4 rounded-full flex items-center justify-center shrink-0 mt-0.5"
          class:bg-success={showPythonOk}
          class:text-success-content={showPythonOk}
          class:bg-base-300={!showPythonOk && !(selectedCandidate?.error && !installing)}
          class:text-base-content={!showPythonOk && !(selectedCandidate?.error && !installing)}
          class:bg-error={!installing && !pythonOk && Boolean(selectedCandidate?.error)}
          class:text-error-content={!installing && !pythonOk && Boolean(selectedCandidate?.error)}
          aria-hidden="true"
        >
          {#if showPythonOk}
            <svg xmlns="http://www.w3.org/2000/svg" class="w-2.5 h-2.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="3.2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
            </svg>
          {:else if installing}
            <span class="loading loading-spinner w-2.5 h-2.5 opacity-70"></span>
          {:else if selectedCandidate?.error}
            <svg xmlns="http://www.w3.org/2000/svg" class="w-2.5 h-2.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="3.2">
              <line x1="6" y1="6" x2="18" y2="18" />
              <line x1="18" y1="6" x2="6" y2="18" />
            </svg>
          {:else}
            <span class="w-1.5 h-1.5 rounded-full bg-current opacity-50"></span>
          {/if}
        </span>
        <div class="min-w-0 flex-1 space-y-0.5">
          <div class="flex flex-wrap items-center gap-2">
            {#if selectedCandidate && !selectedCandidate.error}
              <span class="font-semibold">Python {selectedCandidate.version}</span>
              <span class="badge badge-xs badge-outline">
                {sourceLabel(selectedCandidate)}
              </span>
            {:else if selectedCandidate?.error}
              <span class="font-semibold">Python</span>
              <span class="text-error">Selected interpreter failed check</span>
            {:else}
              <span class="font-semibold">Python</span>
              <span class="opacity-70">Not detected — SliderCAD will install Python {managedPythonVersion} automatically</span>
            {/if}
          </div>
          {#if selectedCandidate && !selectedCandidate.error}
            <div class="font-mono text-[11px] opacity-70 break-all">
              {selectedCandidate.path}
            </div>
            {#if !selectedCandidate.version_ok}
              <div class="text-error text-[11px]">
                Python 3.10 or newer is required by build123d.
              </div>
            {/if}
          {:else if selectedCandidate?.error}
            <div class="text-error text-[11px] font-mono break-all">
              {selectedCandidate.error}
            </div>
          {/if}
        </div>
      </div>

      <!-- Check 2: build123d -->
      <div class="flex items-start gap-2.5 text-xs">
        <span
          class="w-4 h-4 rounded-full flex items-center justify-center shrink-0 mt-0.5"
          class:bg-success={showBuild123dOk}
          class:text-success-content={showBuild123dOk}
          class:bg-warning={!installing && !isReady && pythonOk}
          class:text-warning-content={!installing && !isReady && pythonOk}
          class:bg-base-300={installing || (!isReady && !pythonOk)}
          class:text-base-content={installing || (!isReady && !pythonOk)}
          aria-hidden="true"
        >
          {#if showBuild123dOk}
            <svg xmlns="http://www.w3.org/2000/svg" class="w-2.5 h-2.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="3.2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
            </svg>
          {:else if installing}
            <span class="loading loading-spinner w-2.5 h-2.5 opacity-70"></span>
          {:else if pythonOk}
            <span class="text-[10px] font-bold leading-none">!</span>
          {:else}
            <span class="w-1.5 h-1.5 rounded-full bg-current opacity-50"></span>
          {/if}
        </span>
        <div class="min-w-0 flex-1 space-y-0.5">
          <div class="flex flex-wrap items-center gap-2">
            <span class="font-semibold">build123d CAD Engine</span>
            {#if isReady && selectedCandidate}
              <span class="badge badge-xs badge-success badge-soft font-mono">
                {selectedCandidate.build123d_version
                  ? `v${selectedCandidate.build123d_version}`
                  : 'Installed'}
              </span>
            {:else if build123dOutdated && selectedCandidate}
              <span class="badge badge-xs badge-warning badge-soft font-mono">
                v{selectedCandidate.build123d_version} (0.12+ required)
              </span>
            {:else if pythonOk}
              <span class="text-warning">Not installed in this Python environment</span>
            {:else}
              <span class="opacity-60">Will be installed automatically</span>
            {/if}
          </div>
          {#if isReady}
            <div class="text-[11px] opacity-75">
              Ready — build123d is installed and available.
            </div>
          {:else if build123dOutdated}
            <div class="text-[11px] opacity-75">
              build123d 0.12 or newer is required by the shipped models. Upgrade this environment or
              let SliderCAD create a managed Python {managedPythonVersion} virtual environment below.
            </div>
          {:else}
            <div class="text-[11px] opacity-75">
              SliderCAD can create a managed Python {managedPythonVersion} virtual environment and install
              <code>build123d</code> + <code>ocp_tessellate</code> automatically.
            </div>
          {/if}
        </div>
      </div>

      <!-- Check 3: 3D tessellation (ocp_tessellate — required to render) -->
      <div class="flex items-start gap-2.5 text-xs">
        <span
          class="w-4 h-4 rounded-full flex items-center justify-center shrink-0 mt-0.5"
          class:bg-success={showTessellateOk}
          class:text-success-content={showTessellateOk}
          class:bg-base-300={!showTessellateOk && !(isReady && !hasTessellate && !installing)}
          class:text-base-content={!showTessellateOk && !(isReady && !hasTessellate && !installing)}
          class:bg-error={isReady && !hasTessellate && !installing}
          class:text-error-content={isReady && !hasTessellate && !installing}
          aria-hidden="true"
        >
          {#if showTessellateOk}
            <svg xmlns="http://www.w3.org/2000/svg" class="w-2.5 h-2.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="3.2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
            </svg>
          {:else if installing}
            <span class="loading loading-spinner w-2.5 h-2.5 opacity-70"></span>
          {:else}
            <span class="w-1.5 h-1.5 rounded-full bg-current opacity-50"></span>
          {/if}
        </span>
        <div class="min-w-0 flex-1 space-y-0.5">
          <div class="flex flex-wrap items-center gap-2">
            <span class="font-semibold">3D Tessellation</span>
            <code class="text-[11px] opacity-75">ocp_tessellate</code>
            <span class="badge badge-xs badge-ghost">Required</span>
          </div>
          {#if hasTessellate}
            <div class="text-[11px] opacity-75">
              Installed — builds the 3D viewport mesh with NumPy.
            </div>
          {:else if isReady}
            <div class="text-[11px] opacity-75">
              Not installed — renders will fail until it is. Run
              <code>pip install 'ocp_tessellate&gt;=3.0,&lt;4.0'</code> in this environment, or let
              SliderCAD install a managed one below.
            </div>
          {:else if pythonOk}
            <div class="text-[11px] opacity-75">
              Included automatically when SliderCAD installs <code>build123d</code>.
            </div>
          {:else}
            <div class="text-[11px] opacity-60">
              Required for 3D viewport rendering (installed automatically with build123d).
            </div>
          {/if}
        </div>
      </div>
      </div>

      <!-- Interpreter switcher when candidates discovered -->
      {#if probe && probe.candidates.length >= 1}
        {#snippet createIsolatedButton()}
          {#if canOfferOptionalManagedVenv && !showManagedVenvOption}
            <button
              type="button"
              class="btn btn-xs btn-ghost px-1.5 -mr-1.5 opacity-75 hover:opacity-100 shrink-0"
              title="Optionally create an isolated virtual environment for SliderCAD"
              disabled={disabled || probing || installing}
              onclick={() => (showManagedVenvOption = true)}
            >
              Create an isolated environment…
            </button>
          {/if}
        {/snippet}
        {#snippet interpreterSelect()}
          <fieldset class="space-y-0.5" disabled={disabled || installing}>
            <legend class="text-[11px] opacity-75 pb-1">Detected Python environments</legend>
            {#each probe?.candidates ?? [] as cand (cand.path)}
              {@const chosen = selectedCandidate?.path === cand.path}
              <label
                class="flex items-start gap-2 rounded-field px-2 py-1.5 cursor-pointer hover:bg-base-300/40 {chosen
                  ? 'bg-base-300/50'
                  : ''}"
              >
                <input
                  type="radio"
                  name={selectId}
                  class="radio radio-xs mt-0.5 shrink-0"
                  checked={chosen}
                  onchange={() => selectCandidate(cand.path)}
                />
                <span class="min-w-0 flex-1">
                  <span class="block text-xs font-medium">
                    {sourceLabel(cand)} — Python {cand.version || '?'}{isBuild123dOk(cand)
                      ? ' ✓ build123d'
                      : cand.has_build123d && cand.build123d_version_ok === false
                        ? ` ! build123d ${cand.build123d_version} (0.12+ required)`
                        : ''}
                  </span>
                  <span class="block font-mono text-[10px] opacity-55 break-all">{cand.path}</span>
                </span>
              </label>
            {/each}
            {#if studio.hasDesktop}
              <button
                type="button"
                class="btn btn-xs btn-ghost px-2 opacity-75 hover:opacity-100"
                disabled={disabled || probing || installing}
                onclick={handleBrowsePython}
              >
                Manually select Python…
              </button>
            {/if}
          </fieldset>
        {/snippet}

        <div class="pt-2 border-t border-base-300/70">
          <div class="flex items-start justify-between gap-2">
            <details class="min-w-0 flex-1" bind:open={interpreterPickerOpen}>
              <summary class="text-[11px] opacity-75 cursor-pointer select-none py-1">
                Change interpreter
              </summary>
              <div class="pt-1">
                {@render interpreterSelect()}
              </div>
            </details>
            {@render createIsolatedButton()}
          </div>
        </div>
      {:else if studio.hasDesktop}
        <div class="flex items-center justify-end -mt-1">
          <button
            type="button"
            class="btn btn-xs btn-ghost px-1.5 -mr-1.5 opacity-75 hover:opacity-100"
            title="Choose a specific Python executable file on your computer"
            disabled={disabled || probing || installing}
            onclick={handleBrowsePython}
          >
            Manually select Python…
          </button>
        </div>
      {/if}
    {/if}
  </div>

  <!-- Optional Isolated Venv Info Alert (when a working Python is already selected) -->
  {#if probe && canOfferOptionalManagedVenv && (showManagedVenvOption || installing)}
    <Alert
      variant="info"
      title="Create an Isolated Virtual Environment"
      onDismiss={!installing ? () => (showManagedVenvOption = false) : undefined}
    >
      <p>
        Creates a self-contained <strong>Python {managedPythonVersion}</strong> environment
        dedicated to SliderCAD, keeping <code>build123d</code> isolated from system Python updates
        and other projects.
      </p>

      {#if installing}
        <div class="space-y-1.5 pt-1">
          <div class="flex items-center gap-2 text-xs">
            <span class="loading loading-spinner loading-xs"></span>
            <span class="truncate">
              {studio.setupProgress?.message || 'Setting up Python environment…'}
            </span>
          </div>
          <progress class="progress progress-primary w-full"></progress>
        </div>
      {/if}

      {#if studio.setupLogs.length > 0}
        <div class="space-y-1 pt-1">
          <button
            type="button"
            class="link link-hover text-[11px] opacity-80"
            onclick={() => (showInstallLogs = !showInstallLogs)}
          >
            {showInstallLogs ? 'Hide installer logs' : 'Show installer logs'}
          </button>
          {#if showInstallLogs}
            <pre
              bind:this={logContainerEl}
              class="bg-base-300/70 text-base-content rounded-field p-2 text-[10px] font-mono max-h-36 overflow-auto whitespace-pre-wrap break-all"
            >{studio.setupLogs.join('\n')}</pre>
          {/if}
        </div>
      {/if}

      {#if installError}
        <div class="text-error font-medium pt-0.5">{installError}</div>
      {/if}

      <div class="flex justify-end pt-1">
        {#if installing}
          <button
            type="button"
            class="btn btn-xs btn-ghost text-error"
            onclick={handleCancelActiveTask}
          >
            Cancel
          </button>
        {:else}
          <button
            type="button"
            class="btn btn-xs btn-primary"
            {disabled}
            onclick={handleInstallEnv}
          >
            Create
          </button>
        {/if}
      </div>
    </Alert>
  {:else if justInstalledVenv && !installing}
    <Alert
      variant="success"
      title="Isolated virtual environment ready"
      onDismiss={() => (justInstalledVenv = false)}
    >
      <p>
        Created and selected SliderCAD's managed Python {managedPythonVersion} environment.
        {#if installSuccessHint}
          {' '}{installSuccessHint}
        {/if}
      </p>
      {#if studio.setupLogs.length > 0}
        <div class="space-y-1 pt-0.5">
          <button
            type="button"
            class="link link-hover text-[11px] opacity-80"
            onclick={() => (showInstallLogs = !showInstallLogs)}
          >
            {showInstallLogs ? 'Hide installer logs' : 'Show installer logs'}
          </button>
          {#if showInstallLogs}
            <pre
              bind:this={logContainerEl}
              class="bg-base-300/70 text-base-content rounded-field p-2 text-[10px] font-mono max-h-36 overflow-auto whitespace-pre-wrap break-all"
            >{studio.setupLogs.join('\n')}</pre>
          {/if}
        </div>
      {/if}
    </Alert>
  {/if}

  <!-- One-click SliderCAD Venv Installer (when no ready Python is available) -->
  {#if probe && !isReady && canInstallEnv}
    <div class="rounded-box border border-primary/40 bg-base-200/50 p-3.5 space-y-2.5">
      <div class="flex items-start justify-between gap-3">
        <div class="space-y-0.5 text-xs">
          <div class="font-semibold">Automatic Python Setup</div>
          <p class="text-[11px] opacity-75">
            Creates <code class="font-mono break-all">{probe?.studio_venv_dir || studioVenvDirFallback || 'Managed venv'}</code>
            with managed <strong>Python {managedPythonVersion}</strong>
            and installs <code>build123d</code> &amp; <code>ocp_tessellate</code> via <code>uv</code>{#if !probe?.has_uv}{' '}(downloads <code>uv</code> automatically){/if}.
            {#if (probe?.requirements_files?.length ?? 0) > 0}
              Also installs dependencies from {probe?.requirements_files.length} <code>requirements.txt</code> file{(probe?.requirements_files.length ?? 0) === 1 ? '' : 's'}.
            {/if}
          </p>
        </div>
        {#if installing}
          <button
            type="button"
            class="btn btn-xs btn-ghost text-error shrink-0"
            onclick={handleCancelActiveTask}
          >
            Cancel
          </button>
        {:else}
          <button
            type="button"
            class="btn btn-sm btn-primary shrink-0"
            {disabled}
            onclick={handleInstallEnv}
          >
            Install build123d
          </button>
        {/if}
      </div>

      {#if installing}
        <div class="space-y-1.5">
          <div class="flex items-center gap-2 text-xs">
            <span class="loading loading-spinner loading-xs"></span>
            <span class="truncate">
              {studio.setupProgress?.message || 'Setting up Python environment…'}
            </span>
          </div>
          <progress class="progress progress-primary w-full"></progress>
        </div>
      {/if}

      {#if studio.setupLogs.length > 0}
        <div class="space-y-1">
          <button
            type="button"
            class="link text-[11px] opacity-75"
            onclick={() => (showInstallLogs = !showInstallLogs)}
          >
            {showInstallLogs ? 'Hide installer logs' : `Show installer logs (${studio.setupLogs.length} lines)`}
          </button>
          {#if showInstallLogs}
            <pre
              bind:this={logContainerEl}
              class="bg-base-300/70 rounded p-2 text-[10px] font-mono max-h-36 overflow-y-auto whitespace-pre-wrap break-all leading-relaxed"
            >{studio.setupLogs.join('\n')}</pre>
          {/if}
        </div>
      {/if}
    </div>
  {/if}

  {#if probeError}
    <Alert variant="error">{probeError}</Alert>
  {/if}

  {#if installError}
    <Alert variant="error">{installError}</Alert>
  {/if}
</div>
