<script lang="ts">
	import { untrack } from 'svelte';
	import { layoutChoices } from '../lib/exportLayouts';
	import { FAILURE_TITLES } from '../lib/modelFailure';
	import { onOpen } from '../lib/onOpen.svelte';
	import { pathBasename, revealActionLabel } from '../lib/paths';
	import { readStored, writeStored } from '../lib/storage';
	import { failureOf, studio, type Failure } from '../lib/studioState.svelte';
	import type { ExportFormat, ExportOptions, ExportQuality, ExportResult } from '../lib/types';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import PathInput from './PathInput.svelte';
	import PythonTraceback from './PythonTraceback.svelte';
	import RadioCard from './RadioCard.svelte';

	const formId = $props.id();

	const FORMAT_STORAGE_KEY = 'slidercad-export-format';
	const VALID_FORMATS = new Set<ExportFormat>(['step', 'stl', '3mf']);

	function loadExportFormat(): ExportFormat {
		const stored = readStored(FORMAT_STORAGE_KEY) as ExportFormat | null;
		return stored && VALID_FORMATS.has(stored) ? stored : 'stl';
	}

	interface FormatOption {
		value: ExportFormat;
		label: string;
		subtitle: string;
	}

	const FORMAT_OPTIONS: FormatOption[] = [
		{ value: 'step', label: '.STEP', subtitle: 'Exact CAD solid / B-Rep' },
		{ value: 'stl', label: '.STL', subtitle: '3D printing mesh' },
		{ value: '3mf', label: '.3MF', subtitle: '3D printing package' },
	];

	interface QualityOption {
		value: ExportQuality;
		label: string;
		detail: string;
	}

	const QUALITY_OPTIONS: QualityOption[] = [
		{ value: 'draft', label: 'Draft', detail: 'Fast, coarser curves (0.02 mm / 0.3 rad)' },
		{ value: 'standard', label: 'Standard', detail: 'Balanced detail & size (0.001 mm / 0.1 rad)' },
		{ value: 'fine', label: 'Fine', detail: 'Smooth curves, larger files (0.0005 mm / 0.05 rad)' },
		{ value: 'custom', label: 'Custom', detail: 'Set linear & angular deflection' },
	];

	/** What was exported: one file, or a folder of them. */
	type Exported = { filename: string; sizeKb: number } | { folder: string; filenames: string[] };

	let format = $state<ExportFormat>(loadExportFormat());
	let quality = $state<ExportQuality>('standard');
	let linearDeflection = $state(0.001);
	let angularDeflection = $state(0.1);

	/** The export layout to export, '' for the assembled parts. The 3D view stays on its own. */
	let layout = $state('');
	/** The dialog chose the layout, in place of the assembled parts on screen. */
	let switchedFromAssembled = $state(false);
	/** The file name for this layout, which Reset goes back to. */
	let suggestedFilename = $state('');
	let parts = $state<string[]>([]);
	let selectedParts = $state<string[]>([]);
	let filePerPart = $state(false);

	/** The layout's parts and file name are being worked out. */
	let resolving = $state(false);
	let layoutFailure = $state<Failure | null>(null);
	let exportFailure = $state<Failure | null>(null);
	let exported = $state<Exported | null>(null);

	let revealLabel = $derived(revealActionLabel(studio.os));
	let isMeshFormat = $derived(format === 'stl' || format === '3mf');
	let choices = $derived(layoutChoices(studio.layouts));
	let layoutLabel = $derived(choices.find(({ key }) => key === layout)?.label ?? '');
	let hasSeveralParts = $derived(parts.length > 1);
	let allPartsSelected = $derived(selectedParts.length === parts.length);
	let noPartsSelected = $derived(hasSeveralParts && selectedParts.length === 0);
	let separateFiles = $derived(hasSeveralParts && filePerPart);
	let partFileSuffix = $derived(`_{part}.${format}`);
	let canExport = $derived(!studio.exporting && !resolving && !layoutFailure && !noPartsSelected);

	function initializeForm() {
		format = loadExportFormat();
		quality = studio.exportQuality ?? studio.config.export_quality ?? 'standard';
		filePerPart = false;
		exportFailure = null;
		exported = null;
		chooseOpeningLayout();
		// A name typed before was for the layout chosen then.
		if (studio.layouts.length > 0) studio.resetExportFilename();
	}

	/** Starts on the layout on screen. The assembled parts are seldom what is made, so they give way to the first. */
	function chooseOpeningLayout() {
		layout = studio.activeLayout || (studio.layouts[0]?.key ?? '');
		switchedFromAssembled = layout !== studio.activeLayout;
	}

	let isOpen = $derived(studio.exportModalOpen && Boolean(studio.activeModel) && studio.activeModelRenderable);

	onOpen(() => isOpen, initializeForm);

	$effect(() => {
		if (!isOpen) return;
		if (!choices.some(({ key }) => key === layout)) {
			// The model's file changed, and the layout is gone from it.
			untrack(chooseOpeningLayout);
			return;
		}
		// A changed file also sets the values anew, though they may be the same.
		void studio.params;
		const key = layout;
		const abort = new AbortController();
		untrack(() => void resolveLayout(key, abort.signal));
		return () => abort.abort();
	});

	/** Works out what the layout's parts are and what to call the file. */
	async function resolveLayout(key: string, signal: AbortSignal) {
		resolving = true;
		layoutFailure = null;
		offerParts(key === studio.activeLayout ? studio.renderParts : []);
		try {
			const info = await studio.resolveLayoutExportInfo(key, signal);
			if (signal.aborted) return;
			offerParts(info.parts);
			suggestedFilename = info.exportFilename || studio.defaultExportFilename;
			if (!studio.exportFilenameEdited) studio.resetExportFilename(suggestedFilename);
		} catch (err) {
			if (!signal.aborted) layoutFailure = failureOf(err);
		} finally {
			if (!signal.aborted) resolving = false;
		}
	}

	function offerParts(names: string[]) {
		parts = names;
		selectedParts = [...names];
	}

	function togglePart(name: string) {
		// In the model's order, whichever was ticked first.
		selectedParts = parts.filter((part) => selectedParts.includes(part) !== (part === name));
	}

	function closeModal() {
		if (studio.exporting) return;
		studio.exportModalOpen = false;
	}

	function handleLayoutChange(next: string) {
		layout = next;
		switchedFromAssembled = false;
		exportFailure = null;
	}

	function handleFormatChange(next: ExportFormat) {
		format = next;
		writeStored(FORMAT_STORAGE_KEY, next);
		exportFailure = null;
	}

	function handleQualityChange(next: ExportQuality) {
		quality = next;
		studio.setExportQuality(next);
		exportFailure = null;
	}

	/** What is wrong with the custom mesh quality, or '' when nothing is. */
	function deflectionProblem(): string {
		if (!isMeshFormat || quality !== 'custom') return '';
		if (!Number.isFinite(linearDeflection) || linearDeflection < 0.00001 || linearDeflection > 10) {
			return 'Linear deflection must be between 0.00001 and 10 mm.';
		}
		if (!Number.isFinite(angularDeflection) || angularDeflection < 0.001 || angularDeflection > 3.15) {
			return 'Angular deflection must be between 0.001 and 3.15 rad.';
		}
		return '';
	}

	function exportOptions(): ExportOptions {
		const options: ExportOptions = { quality: isMeshFormat ? quality : 'standard' };
		if (isMeshFormat && quality === 'custom') {
			options.linear_deflection = linearDeflection;
			options.angular_deflection = angularDeflection;
		}
		if (layout) options.layout = layout;
		if (!allPartsSelected) options.parts = [...selectedParts];
		if (separateFiles) options.separate_files = true;
		return options;
	}

	function describeExport(result: ExportResult, fallbackName: string): Exported {
		if (result.output_dir) {
			const filenames = (result.files ?? []).map((file) => pathBasename(file.path));
			return { folder: result.output_dir, filenames };
		}
		const filename = pathBasename(result.path ?? '') || fallbackName;
		return { filename, sizeKb: Math.ceil((result.size ?? 0) / 1024) };
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!canExport || !studio.activeModel) return;

		exportFailure = null;
		exported = null;
		const problem = deflectionProblem();
		if (problem) {
			exportFailure = { error: problem };
			return;
		}

		const stem = studio.exportFilename.trim() || studio.activeModel.local_id || 'model';
		const fallbackName = `${stem}.${separateFiles ? 'zip' : format}`;
		const result = await studio.exportActiveModel(format, exportOptions());
		if (result.cancelled) return;
		if (!result.ok) {
			exportFailure = { ...result, error: result.error || 'Export failed' };
			return;
		}
		exported = describeExport(result, fallbackName);
	}
</script>

{#snippet failureAlert(title: string, failure: Failure)}
	<Alert variant="error" {title}>
		{#if failure.summary}
			<p class="select-text">{failure.summary}</p>
		{/if}
		<p class="font-mono break-words whitespace-pre-wrap select-text">{failure.error}</p>
		{#if failure.traceback}
			<PythonTraceback traceback={failure.traceback} class="max-h-40" />
		{/if}
	</Alert>
{/snippet}

<DialogShell
	open={isOpen}
	title="Export Model"
	subtitle={studio.activeModel?.name ?? ''}
	busy={studio.exporting}
	width="w-[34rem]"
	draggable
	resizable
	storageKey="export"
	onclose={closeModal}
>
	{#if studio.activeModel}
		<form id={formId} class="space-y-4" aria-label="Export Model" onsubmit={handleSubmit} novalidate>
			<!-- Export Layout -->
			{#if studio.layouts.length > 0}
				<fieldset class="space-y-1.5" disabled={studio.exporting}>
					<legend class="text-xs font-semibold">Export Layout</legend>
					<div class="grid grid-cols-2 gap-2">
						{#each choices as choice (choice.key)}
							<RadioCard
								name="export-layout"
								value={choice.key}
								checked={layout === choice.key}
								label={choice.label}
								hint={choice.description}
								onselect={() => handleLayoutChange(choice.key)}
							/>
						{/each}
					</div>
					{#if switchedFromAssembled}
						<p class="hint" role="status">Using "{layoutLabel}" (switched from Assembled)</p>
					{/if}
				</fieldset>
			{/if}

			{#if resolving && !hasSeveralParts}
				<p class="hint flex items-center gap-1.5" role="status">
					<span class="loading loading-xs loading-spinner" aria-hidden="true"></span>
					Looking up the parts…
				</p>
			{/if}

			{#if layoutFailure}
				{@render failureAlert(
					FAILURE_TITLES[layoutFailure.stage === 'layout' ? 'layout' : 'build'],
					layoutFailure,
				)}
			{/if}

			<!-- Parts -->
			{#if hasSeveralParts}
				<fieldset class="space-y-1.5" disabled={studio.exporting}>
					<legend class="text-xs font-semibold">Parts</legend>
					<div class="flex items-center justify-between gap-2">
						<span class="hint">{selectedParts.length} of {parts.length} selected</span>
						<button
							type="button"
							class="btn h-5 min-h-0 btn-ghost px-1.5 text-2xs text-primary-text btn-xs"
							onclick={() => (selectedParts = allPartsSelected ? [] : [...parts])}
						>
							{allPartsSelected ? 'Select none' : 'Select all'}
						</button>
					</div>
					<div
						class="grid max-h-40 grid-cols-2 gap-x-3 gap-y-1.5 overflow-y-auto rounded-box border border-base-300 p-2.5"
					>
						{#each parts as part (part)}
							<label class="flex min-w-0 cursor-pointer items-center gap-2 text-xs">
								<input
									type="checkbox"
									class="checkbox shrink-0 checkbox-xs"
									checked={selectedParts.includes(part)}
									onchange={() => togglePart(part)}
								/>
								<span class="truncate" title={part}>{part}</span>
							</label>
						{/each}
					</div>
					{#if noPartsSelected}
						<p class="hint hint--warning" role="status">Select at least one part to export.</p>
					{/if}
				</fieldset>

				<fieldset class="space-y-1.5" disabled={studio.exporting}>
					<legend class="text-xs font-semibold">File Output</legend>
					<div class="grid grid-cols-2 gap-2">
						<RadioCard
							name="export-file-output"
							value="one"
							checked={!filePerPart}
							label="One file"
							hint="The selected parts together"
							onselect={() => (filePerPart = false)}
						/>
						<RadioCard
							name="export-file-output"
							value="per-part"
							checked={filePerPart}
							label="One file per part"
							hint={studio.hasDesktop ? 'Separate files in a folder' : 'Separate files in a .zip'}
							onselect={() => (filePerPart = true)}
						/>
					</div>
				</fieldset>
			{/if}

			<!-- Format -->
			<fieldset class="space-y-1.5" disabled={studio.exporting}>
				<legend class="text-xs font-semibold">Format</legend>
				<div class="grid grid-cols-3 gap-2">
					{#each FORMAT_OPTIONS as opt (opt.value)}
						<RadioCard
							name="export-format"
							value={opt.value}
							checked={format === opt.value}
							label={opt.label}
							hint={opt.subtitle}
							mono
							onselect={() => handleFormatChange(opt.value)}
						/>
					{/each}
				</div>
			</fieldset>

			<!-- Filename -->
			<div class="space-y-1">
				<div class="flex items-center justify-between gap-2">
					<label class="text-xs font-semibold" for="export-filename-input">
						{separateFiles ? 'Filename prefix' : 'Filename'}
					</label>
					{#if studio.exportFilenameEdited}
						<button
							type="button"
							class="btn h-5 min-h-0 btn-ghost px-1.5 text-2xs text-primary-text btn-xs"
							disabled={studio.exporting}
							onclick={() => studio.resetExportFilename(suggestedFilename)}
						>
							Reset
						</button>
					{/if}
				</div>
				<PathInput
					bind:value={
						() => studio.exportFilename,
						(v) => {
							studio.setExportFilename(v);
							exportFailure = null;
						}
					}
					id="export-filename-input"
					placeholder="export_filename"
					disabled={studio.exporting}
					suffix={!separateFiles ? `.${format}` : studio.hasDesktop ? partFileSuffix : '.zip'}
				/>
				{#if separateFiles && !studio.hasDesktop}
					<p class="hint">
						Each file in it is called <code class="font-mono">
							{studio.exportFilename}{partFileSuffix}
						</code>.
					</p>
				{/if}
			</div>

			<!-- Mesh Quality (Tessellation) -->
			{#if !isMeshFormat}
				<div class="rounded-box border border-base-300 bg-base-200/60 px-3 py-2.5 text-xs opacity-75">
					<span class="font-mono font-semibold">.STEP</span> exports exact analytic CAD geometry (B-Rep), so no
					mesh tessellation is needed.
				</div>
			{:else}
				<fieldset class="space-y-2" disabled={studio.exporting}>
					<div>
						<legend class="text-xs font-semibold">Mesh Quality (Tessellation)</legend>
						<p class="hint mt-0.5">Controls how finely curved surfaces are triangulated.</p>
					</div>
					<div class="grid grid-cols-2 gap-2">
						{#each QUALITY_OPTIONS as opt (opt.value)}
							<RadioCard
								name="export-quality"
								value={opt.value}
								checked={quality === opt.value}
								label={opt.label}
								hint={opt.detail}
								onselect={() => handleQualityChange(opt.value)}
							/>
						{/each}
					</div>

					{#if quality === 'custom'}
						<div class="grid grid-cols-2 gap-2.5 rounded-box border border-base-300 bg-base-200/60 p-3">
							<div class="space-y-1">
								<label class="block text-2xs font-medium" for="export-linear-deflection">
									Linear Deflection (mm)
								</label>
								<input
									id="export-linear-deflection"
									type="number"
									min="0.00001"
									max="10"
									step="0.0005"
									bind:value={linearDeflection}
									class="input-bordered input w-full font-mono input-xs"
								/>
							</div>
							<div class="space-y-1">
								<label class="block text-2xs font-medium" for="export-angular-deflection">
									Angular Deflection (rad)
								</label>
								<input
									id="export-angular-deflection"
									type="number"
									min="0.001"
									max="3.15"
									step="0.01"
									bind:value={angularDeflection}
									class="input-bordered input w-full font-mono input-xs"
								/>
							</div>
						</div>
					{/if}
				</fieldset>
			{/if}

			<!-- Destination hint -->
			<div class="hint flex min-w-0 items-start gap-1.5">
				{#if studio.hasDesktop}
					<span class="shrink-0">Destination:</span>
					<span class="min-w-0">
						{#if studio.config.export_dir}
							<span class="font-mono break-all" title={studio.config.export_dir}>
								{studio.config.export_dir}
							</span>
							<span class="opacity-80"> (a {separateFiles ? 'folder' : 'Save'} dialog will open)</span>
						{:else}
							A {separateFiles ? 'folder' : 'Save'} dialog will open to choose the export location.
						{/if}
					</span>
				{:else}
					<span>
						{separateFiles
							? 'The exported files will download in your browser as one .zip.'
							: 'The exported file will download in your browser.'}
					</span>
				{/if}
			</div>

			<!-- Inline feedback -->
			{#if exportFailure}
				{@render failureAlert('Export Failed', exportFailure)}
			{/if}

			{#if exported}
				<Alert variant="success" title="Exported">
					{#if 'folder' in exported}
						{@const count = exported.filenames.length}
						<p class="select-text">
							Exported {count}
							{count === 1 ? 'file' : 'files'} to
							<code class="font-mono break-all">{exported.folder}</code>
						</p>
						<ul class="max-h-24 overflow-y-auto font-mono text-2xs select-text" aria-label="Exported files">
							{#each exported.filenames as filename (filename)}
								<li class="break-all">{filename}</li>
							{/each}
						</ul>
					{:else}
						<p class="select-text">
							<code class="font-mono break-all">{exported.filename}</code>
							<span class="whitespace-nowrap opacity-75">({exported.sizeKb} KB)</span>
						</p>
					{/if}
					{#if studio.hasDesktop && studio.lastExportPath}
						<div class="flex flex-wrap items-center gap-1.5 pt-1">
							<button
								type="button"
								class="btn h-6 min-h-0 border border-success/30 btn-ghost px-2 font-medium btn-success btn-xs hover:border-success/50 hover:bg-success/15 hover:text-success"
								onclick={() => void studio.revealLastExport()}
							>
								{revealLabel}
							</button>
							{#if !studio.lastExportIsDir}
								<button
									type="button"
									class="btn h-6 min-h-0 border border-success/30 btn-ghost px-2 font-medium btn-success btn-xs hover:border-success/50 hover:bg-success/15 hover:text-success"
									onclick={() => void studio.openLastExportInSlicer()}
								>
									Open in Slicer
								</button>
							{/if}
						</div>
					{/if}
				</Alert>
			{/if}
		</form>
	{/if}

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={studio.exporting} onclick={closeModal}>
				{exported ? 'Done' : 'Cancel'}
			</button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={!canExport}>
				{#if studio.exporting}
					<span class="loading loading-xs loading-spinner"></span>
					<span>Exporting…</span>
				{:else}
					Export .{format.toUpperCase()}
				{/if}
			</button>
		</div>
	{/snippet}
</DialogShell>
