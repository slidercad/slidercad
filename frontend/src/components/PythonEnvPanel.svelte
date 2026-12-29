<script lang="ts">
	import { onMount } from 'svelte';
	import * as api from '../lib/api';
	import { cadPackageUpdates, describeUpdates, type CadPackage, type CadPackageUpdates } from '../lib/envUpgrade';
	import { errorMessage } from '../lib/errors';
	import { pathsEqual } from '../lib/paths';
	import { STATUS_BADGES } from '../lib/statusBadges';
	import { studio } from '../lib/studioState.svelte';
	import type { PythonCandidate, SetupProbeResponse } from '../lib/types';
	import Alert from './Alert.svelte';
	import DiagnosticsButton from './DiagnosticsButton.svelte';
	import LucideChevronRight from '~icons/lucide/chevron-right';
	import LucideRotateCw from '~icons/lucide/rotate-cw';
	import Badge from './Badge.svelte';
	import PathInput from './PathInput.svelte';
	import RowNotice from './RowNotice.svelte';
	import StatusStep from './StatusStep.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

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
	// Updates to the CAD packages in the managed environment, found by a dry run after each probe.
	let cadUpdates = $state<CadPackageUpdates>({});
	let checkingUpdates = false;
	let updating = $state(false);
	let updateError = $state('');
	let updateDone = $state(false);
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
			selectedCandidate
			&& !selectedCandidate.error
			&& selectedCandidate.version_ok
			&& selectedCandidate.has_build123d
			&& selectedCandidate.build123d_version_ok === false,
		),
	);

	// build123d alone cannot render: the worker tessellates only through ocp_tessellate.
	let canRender = $derived(Boolean(isReady && selectedCandidate?.has_ocp_tessellate));

	let canInstallEnv = $derived(!canRender);
	let hasReadyStudioVenv = $derived(
		Boolean(probe?.candidates.some((c) => c.source === 'studio_venv' && isBuild123dOk(c) && c.has_ocp_tessellate)),
	);
	let canOfferOptionalManagedVenv = $derived(
		Boolean(probe && canRender && selectedCandidate?.source !== 'studio_venv' && !hasReadyStudioVenv),
	);

	// Only SliderCAD's own environment is updated here; any other interpreter is the user's to manage.
	let canUpdateCadPackages = $derived(Boolean(canRender && selectedCandidate?.source === 'studio_venv'));
	let hasCadUpdates = $derived(Object.keys(cadUpdates).length > 0);
	let build123dUntested = $derived(
		Boolean(selectedCandidate?.has_build123d && selectedCandidate.build123d_tested === false),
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
					resp.candidates.find((c) => pathsEqual(c.path, selectedPythonPath, os))
					?? resp.recommended
					?? resp.candidates[0]
					?? null;
				interpreterPickerOpen = !isBuild123dOk(active);
				interpreterPickerInitialized = true;
			}
		} catch (err) {
			probeError = errorMessage(err);
		} finally {
			probing = false;
		}
		void checkForUpdates();
	}

	// Looks for newer CAD packages without blocking the panel. A check that fails, or that cannot
	// reach the package index, shows nothing: the installed versions work as they are.
	async function checkForUpdates(): Promise<void> {
		cadUpdates = {};
		if (!canUpdateCadPackages || checkingUpdates) return;
		checkingUpdates = true;
		try {
			const resp = await api.previewEnvUpgrade(libraryRoots);
			if (resp.ok && resp.has_updates) cadUpdates = cadPackageUpdates(resp.summary_lines ?? []);
		} catch {
			// Nothing to show.
		} finally {
			checkingUpdates = false;
		}
	}

	function handleRecheck() {
		updateDone = false;
		void runProbe(selectedPythonPath);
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
			probeError = errorMessage(err);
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
			installError = errorMessage(err);
		} finally {
			installing = false;
		}
	}

	async function handleUpdate() {
		updateError = '';
		updateDone = false;
		updating = true;
		installing = true;
		showInstallLogs = true;
		studio.clearSetupStream();
		try {
			const resp = await api.installSetupEnv({ library_roots: libraryRoots, upgrade: true });
			if (!resp.ok) {
				if (!resp.cancelled) updateError = resp.error || 'Failed to update the CAD packages.';
				return;
			}
			await runProbe(selectedPythonPath);
			updateDone = true;
		} catch (err) {
			updateError = errorMessage(err);
		} finally {
			updating = false;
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

{#snippet setupProgress()}
	<div class="space-y-1.5">
		<div class="flex items-center gap-2 text-xs">
			<span class="loading loading-xs loading-spinner"></span>
			<span class="truncate">
				{studio.setupProgress?.message || 'Setting up Python environment…'}
			</span>
		</div>
		<progress class="progress w-full progress-primary"></progress>
	</div>
{/snippet}

{#snippet updateMarks(pkg: CadPackage)}
	{@const update = cadUpdates[pkg]}
	{#if update}
		<Badge tone={STATUS_BADGES.updateAvailable.tone} title="{pkg} {update.to} is available">
			{STATUS_BADGES.updateAvailable.label}
		</Badge>
		<span class="hint font-mono">→ {update.to}</span>
	{/if}
{/snippet}

{#snippet installLogs()}
	{#if studio.setupLogs.length > 0}
		<div class="space-y-1 pt-0.5">
			<button type="button" class="hint link link-hover" onclick={() => (showInstallLogs = !showInstallLogs)}>
				{showInstallLogs ? 'Hide installer logs' : `Show installer logs (${studio.setupLogs.length} lines)`}
			</button>
			{#if showInstallLogs}
				<pre
					bind:this={logContainerEl}
					class="max-h-36 overflow-auto rounded-field bg-base-300/70 p-2 font-mono text-3xs break-all whitespace-pre-wrap text-base-content">{studio.setupLogs.join(
						'\n',
					)}</pre>
			{/if}
		</div>
	{/if}
{/snippet}

<div class="space-y-3">
	<div class="space-y-3 rounded-box border border-base-300 bg-base-200 p-4">
		<div class="flex items-start justify-between gap-2">
			<span class="text-xs font-semibold tracking-wider uppercase opacity-75"> Python Environment </span>
			<div class="flex items-center gap-1">
				<button
					type="button"
					class="btn btn-square btn-ghost btn-xs"
					title="Re-check environment and updates"
					aria-label="Re-check environment and updates"
					disabled={disabled || probing || installing}
					onclick={handleRecheck}
				>
					<LucideRotateCw class="h-3.5 w-3.5 {probing ? 'animate-spin' : ''}" aria-hidden="true" />
				</button>
			</div>
		</div>

		{#if !studio.hasDesktop}
			<PathInput
				bind:value={selectedPythonPath}
				label="Python executable path"
				placeholder="/path/to/python3 (or venv/bin/python)"
				disabled={disabled || probing || installing}
				size="xs"
				onblur={() => onSelectionChange?.()}
				onkeydown={(e) => {
					if (e.key === 'Enter') {
						e.preventDefault();
						onSelectionChange?.();
						void runProbe(selectedPythonPath);
					}
				}}
				actionLabel="Check"
				onaction={() => {
					onSelectionChange?.();
					void runProbe(selectedPythonPath);
				}}
				actionDisabled={disabled || probing || installing || !selectedPythonPath.trim()}
			/>
		{/if}

		{#if (probing && !probe) || (!probe && !probeError)}
			<div class="flex items-center gap-2 py-2 text-xs opacity-75">
				<span class="loading loading-xs loading-spinner"></span>
				<span>Scanning for Python and build123d…</span>
			</div>
		{:else}
			{@const pythonOk = Boolean(selectedCandidate && !selectedCandidate.error && selectedCandidate.version_ok)}
			{@const showPythonOk = pythonOk && !installing}
			{@const showBuild123dOk = isReady && !installing}
			{@const hasTessellate = Boolean(
				selectedCandidate && !selectedCandidate.error && selectedCandidate.has_ocp_tessellate,
			)}
			{@const showTessellateOk = hasTessellate && !installing}
			<div class="space-y-3 transition-opacity" class:opacity-55={installing}>
				<!-- Check 1: Python interpreter -->
				<div class="flex items-start gap-2.5 text-xs">
					<span class="mt-0.5">
						<StatusStep
							state={showPythonOk
								? 'ok'
								: installing
									? 'working'
									: selectedCandidate?.error
										? 'error'
										: 'pending'}
						/>
					</span>
					<div class="min-w-0 flex-1 space-y-0.5">
						<div class="flex flex-wrap items-center gap-2">
							{#if selectedCandidate && !selectedCandidate.error}
								<span class="font-semibold">Python {selectedCandidate.version}</span>
								<Badge variant="outline">
									{sourceLabel(selectedCandidate)}
								</Badge>
							{:else if selectedCandidate?.error}
								<span class="font-semibold">Python</span>
								<span class="tone-text--error">Selected interpreter failed check</span>
							{:else}
								<span class="font-semibold">Python</span>
								<span class="opacity-70">
									Not detected — SliderCAD will install Python {managedPythonVersion} automatically
								</span>
							{/if}
						</div>
						{#if selectedCandidate && !selectedCandidate.error}
							<div class="path-text break-all">
								{selectedCandidate.path}
							</div>
							{#if !selectedCandidate.version_ok}
								<div class="hint hint--error">SliderCAD needs Python 3.11 or newer.</div>
							{/if}
						{:else if selectedCandidate?.error}
							<div class="hint hint--error font-mono break-all">
								{selectedCandidate.error}
							</div>
						{/if}
					</div>
				</div>

				<!-- Check 2: build123d -->
				<div class="flex items-start gap-2.5 text-xs">
					<span class="mt-0.5">
						<StatusStep
							state={showBuild123dOk ? 'ok' : installing ? 'working' : pythonOk ? 'warning' : 'pending'}
						/>
					</span>
					<div class="min-w-0 flex-1 space-y-0.5">
						<div class="flex flex-wrap items-center gap-2">
							<span class="font-semibold">build123d CAD Engine</span>
							{#if isReady && selectedCandidate}
								<Badge tone="success" class="font-mono">
									{selectedCandidate.build123d_version
										? `v${selectedCandidate.build123d_version}`
										: 'Installed'}
								</Badge>
								{@render updateMarks('build123d')}
							{:else if build123dOutdated && selectedCandidate}
								<Badge tone="warning" class="font-mono">
									v{selectedCandidate.build123d_version} (0.12+ required)
								</Badge>
							{:else if pythonOk}
								<span class="tone-text--warning">Not installed in this Python environment</span>
							{:else}
								<span class="opacity-60">Will be installed automatically</span>
							{/if}
						</div>
						{#if build123dUntested && probe}
							<div class="hint hint--warning">
								Newer than SliderCAD has been tested with (up to {probe.build123d_tested_up_to})
							</div>
						{/if}
						{#if isReady}
							<div class="hint">Ready — build123d is installed and available.</div>
						{:else if build123dOutdated}
							<div class="hint">
								build123d 0.12 or newer is required by the shipped models. Upgrade this environment or
								let SliderCAD create a managed Python {managedPythonVersion} virtual environment below.
							</div>
						{:else}
							<div class="hint">
								SliderCAD can create a managed Python {managedPythonVersion} virtual environment and install
								<code>build123d</code> + <code>ocp_tessellate</code> automatically.
							</div>
						{/if}
					</div>
				</div>

				<!-- Check 3: 3D tessellation (ocp_tessellate — required to render) -->
				<div class="flex items-start gap-2.5 text-xs">
					<span class="mt-0.5">
						<StatusStep
							state={showTessellateOk
								? 'ok'
								: installing
									? 'working'
									: isReady && !hasTessellate
										? 'error'
										: 'pending'}
						/>
					</span>
					<div class="min-w-0 flex-1 space-y-0.5">
						<div class="flex flex-wrap items-center gap-2">
							<span class="font-semibold">3D Tessellation</span>
							<code class="hint">ocp_tessellate</code>
							<Badge variant="ghost">Required</Badge>
							{#if cadUpdates.ocp_tessellate}
								<Badge tone="success" class="font-mono">v{cadUpdates.ocp_tessellate.from}</Badge>
								{@render updateMarks('ocp_tessellate')}
							{/if}
						</div>
						{#if hasTessellate}
							<div class="hint">Installed — builds the 3D viewport mesh with NumPy.</div>
						{:else if isReady}
							<div class="hint">
								Not installed — renders will fail until it is. Run
								<code>pip install ocp_tessellate</code> in this environment, or let SliderCAD install a managed
								one below.
							</div>
						{:else if pythonOk}
							<div class="hint">
								Included automatically when SliderCAD installs <code>build123d</code>.
							</div>
						{:else}
							<div class="hint">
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
							class="btn -mr-1.5 shrink-0 btn-ghost px-1.5 opacity-75 btn-xs hover:opacity-100"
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
						<legend class="hint pb-1">Detected Python environments</legend>
						{#each probe?.candidates ?? [] as cand (cand.path)}
							{@const chosen = selectedCandidate?.path === cand.path}
							<label
								class="flex cursor-pointer items-start gap-2 rounded-field px-2 py-1.5 hover:bg-base-300/40 {chosen
									? 'bg-base-300/50'
									: ''}"
							>
								<input
									type="radio"
									name={selectId}
									class="radio mt-0.5 shrink-0 radio-xs"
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
									<span class="block font-mono text-3xs break-all opacity-55">{cand.path}</span>
								</span>
							</label>
						{/each}
						{#if studio.hasDesktop}
							<button
								type="button"
								class="btn btn-ghost px-2 opacity-75 btn-xs hover:opacity-100"
								disabled={disabled || probing || installing}
								onclick={handleBrowsePython}
							>
								Manually select Python…
							</button>
						{/if}
					</fieldset>
				{/snippet}

				<div class="border-t border-base-300/70 pt-2">
					<div class="flex items-start justify-between gap-2">
						<details class="min-w-0 flex-1" bind:open={interpreterPickerOpen}>
							<summary class="hint disclosure__summary py-1">
								<LucideChevronRight class="disclosure__chevron" aria-hidden="true" />
								<span>Change interpreter</span>
							</summary>
							<div class="pt-1">
								{@render interpreterSelect()}
							</div>
						</details>
						{@render createIsolatedButton()}
					</div>
				</div>
			{:else if studio.hasDesktop}
				<div class="-mt-1 flex items-center justify-end">
					<button
						type="button"
						class="btn -mr-1.5 btn-ghost px-1.5 opacity-75 btn-xs hover:opacity-100"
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

	{#if hasCadUpdates || updateError || updateDone}
		<div class="space-y-1.5 rounded-box border border-base-300 bg-base-200 px-4 py-3">
			{#if updating}
				{@render setupProgress()}
				{@render installLogs()}
				<div class="flex justify-end">
					<ToolbarButton label="Cancel" quiet onclick={() => void handleCancelActiveTask()} />
				</div>
			{:else}
				{#if hasCadUpdates}
					<RowNotice>
						{describeUpdates(cadUpdates)}
						<span class="block">
							The 3D viewport restarts while it updates, and there is no one-click rollback.
						</span>
						{#snippet actions()}
							<ToolbarButton
								label="Update"
								tone="primary"
								disabled={disabled || probing || installing}
								onclick={() => void handleUpdate()}
							/>
						{/snippet}
					</RowNotice>
				{:else if updateDone}
					<p class="hint">CAD packages updated.</p>
				{/if}
				{#if updateError}
					<p class="hint hint--error">{updateError}</p>
					<DiagnosticsButton class="btn-ghost btn-xs" />
				{/if}
				{#if updateDone || updateError}
					{@render installLogs()}
				{/if}
			{/if}
		</div>
	{/if}

	<!-- Optional Isolated Venv Info Alert (when a working Python is already selected) -->
	{#if probe && canOfferOptionalManagedVenv && (showManagedVenvOption || installing)}
		<Alert
			variant="info"
			title="Create an Isolated Virtual Environment"
			onDismiss={!installing ? () => (showManagedVenvOption = false) : undefined}
		>
			<p>
				Creates a self-contained <strong>Python {managedPythonVersion}</strong> environment dedicated to
				SliderCAD, keeping <code>build123d</code> isolated from system Python updates and other projects.
			</p>

			{#if installing}
				<div class="pt-1">{@render setupProgress()}</div>
			{/if}

			{@render installLogs()}

			{#if installError}
				<div class="tone-text--error pt-0.5 font-medium">{installError}</div>
			{/if}

			<div class="flex justify-end pt-1">
				{#if installing}
					<button
						type="button"
						class="tone-text--error btn btn-ghost btn-xs"
						onclick={handleCancelActiveTask}
					>
						Cancel
					</button>
				{:else}
					<button type="button" class="btn btn-primary btn-xs" {disabled} onclick={handleInstallEnv}>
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
			{@render installLogs()}
		</Alert>
	{/if}

	<!-- One-click SliderCAD Venv Installer (when no ready Python is available) -->
	{#if probe && !isReady && canInstallEnv}
		<div class="space-y-2.5 rounded-box border border-primary/40 bg-base-200/50 p-3.5">
			<div class="flex items-start justify-between gap-3">
				<div class="space-y-0.5 text-xs">
					<div class="font-semibold">Automatic Python Setup</div>
					<p class="hint">
						Creates <code class="font-mono break-all">
							{probe?.studio_venv_dir || studioVenvDirFallback || 'Managed venv'}
						</code>
						with managed <strong>Python {managedPythonVersion}</strong>
						and installs <code>build123d</code> &amp; <code>ocp_tessellate</code> via
						<code>uv</code>{#if !probe?.has_uv}{' '}(downloads <code>uv</code> automatically){/if}.
						{#if (probe?.requirements_files?.length ?? 0) > 0}
							Also installs dependencies from {probe?.requirements_files.length}
							<code>requirements.txt</code>
							file{(probe?.requirements_files.length ?? 0) === 1 ? '' : 's'}.
						{/if}
					</p>
				</div>
				{#if installing}
					<button
						type="button"
						class="tone-text--error btn shrink-0 btn-ghost btn-xs"
						onclick={handleCancelActiveTask}
					>
						Cancel
					</button>
				{:else}
					<button type="button" class="btn shrink-0 btn-primary btn-sm" {disabled} onclick={handleInstallEnv}>
						Install build123d
					</button>
				{/if}
			</div>

			{#if installing}
				{@render setupProgress()}
			{/if}

			{@render installLogs()}
		</div>
	{/if}

	{#if probeError}
		<Alert variant="error">{probeError}</Alert>
	{/if}

	{#if installError}
		<Alert variant="error">
			{#snippet action()}
				<DiagnosticsButton class="btn-ghost btn-xs" />
			{/snippet}
			{installError}
		</Alert>
	{/if}
</div>
