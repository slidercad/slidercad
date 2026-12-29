<script lang="ts">
	import { untrack } from 'svelte';
	import { layoutChoices } from '../lib/exportLayouts';
	import {
		deflectionProblem,
		isMeshFormat,
		loadModelExportPrefs,
		qualityOptions,
		saveModelExportPrefs,
		type ModelExportPrefs,
		type ResolvedExportPrefs,
	} from '../lib/exportPrefs';
	import { FAILURE_TITLES } from '../lib/modelFailure';
	import { onOpen } from '../lib/onOpen.svelte';
	import { pathBasename, revealActionLabel } from '../lib/paths';
	import { failureOf, studio, type DirectSlicerExportResult, type Failure } from '../lib/studioState.svelte';
	import type { ExportFormat, ExportOptions, ExportQuality } from '../lib/types';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import PathInput from './PathInput.svelte';
	import PythonTraceback from './PythonTraceback.svelte';
	import SegmentedControl from './SegmentedControl.svelte';
	import LucideChevronRight from '~icons/lucide/chevron-right';
	import LucidePrinter from '~icons/lucide/printer';

	const formId = $props.id();

	const FORMAT_OPTIONS: { value: ExportFormat; label: string; hint: string }[] = [
		{ value: '3mf', label: '.3MF', hint: '3D printing package — preserves named parts and mm units.' },
		{ value: 'stl', label: '.STL', hint: 'Universal 3D printing triangle mesh.' },
		{ value: 'step', label: '.STEP', hint: 'Exact analytic CAD solid (B-Rep) — no mesh tessellation.' },
	];

	const QUALITY_OPTIONS: { value: ExportQuality; label: string; hint: string }[] = [
		{ value: 'draft', label: 'Draft', hint: 'Fast, coarser curves (0.02 mm / 0.3 rad).' },
		{ value: 'standard', label: 'Standard', hint: 'Balanced detail and size (0.001 mm / 0.1 rad).' },
		{ value: 'fine', label: 'Fine', hint: 'Smooth curves, larger files (0.0005 mm / 0.05 rad).' },
		{ value: 'custom', label: 'Custom', hint: 'Your own linear and angular deflection.' },
	];

	type FileOutput = 'one' | 'per-part';
	const FILE_OUTPUT_OPTIONS: { value: FileOutput; label: string }[] = [
		{ value: 'one', label: 'One file' },
		{ value: 'per-part', label: 'One file per part' },
	];

	const ONE_FILE_ONLY = 'Export to Slicer needs One file. A .3MF still keeps the named parts separate in the slicer.';

	/** What was exported: one file, or a folder of them. */
	type Exported =
		| { filename: string; sizeKb: number; openedInSlicer?: boolean; slicerError?: string }
		| { folder: string; filenames: string[] };

	/** The model's own format and quality, which the dialog opens with and changes. */
	let prefs = $state<ResolvedExportPrefs>(loadModelExportPrefs('', 'standard'));
	let qualityOpen = $state(false);

	/** The export layout to export, '' for the assembled parts. The 3D view stays on its own. */
	let layout = $state('');
	/** The dialog chose the layout, in place of the assembled parts on screen. */
	let switchedFromAssembled = $state(false);
	/** The file name for this layout, which Reset goes back to. */
	let suggestedFilename = $state('');
	let parts = $state<string[]>([]);
	let selectedParts = $state<string[]>([]);
	let fileOutput = $state<FileOutput>('one');

	/** The layout's parts and file name are being worked out. */
	let resolving = $state(false);
	let layoutFailure = $state<Failure | null>(null);
	let exportFailure = $state<Failure | null>(null);
	let exported = $state<Exported | null>(null);

	let revealLabel = $derived(revealActionLabel(studio.os));
	let format = $derived(prefs.format);
	let formatHint = $derived(FORMAT_OPTIONS.find(({ value }) => value === format)?.hint);
	let qualityOption = $derived(QUALITY_OPTIONS.find(({ value }) => value === prefs.quality));
	let choices = $derived(layoutChoices(studio.layouts));
	let layoutChoice = $derived(choices.find(({ key }) => key === layout));
	let hasSeveralParts = $derived(parts.length > 1);
	let allPartsSelected = $derived(selectedParts.length === parts.length);
	let noPartsSelected = $derived(hasSeveralParts && selectedParts.length === 0);
	let separateFiles = $derived(hasSeveralParts && fileOutput === 'per-part');
	let fileOutputHint = $derived.by(() => {
		if (separateFiles) {
			return studio.hasDesktop ? 'Separate files in a chosen folder.' : 'Separate files downloaded in a .zip.';
		}
		return format === '3mf'
			? 'Selected parts together as named objects in one .3mf.'
			: 'Selected parts together in one file.';
	});
	let partFileSuffix = $derived(`_{part}.${format}`);
	let canExport = $derived(!studio.exporting && !resolving && !layoutFailure && !noPartsSelected);

	function initializeForm() {
		prefs = loadModelExportPrefs(studio.activeModelId ?? '', studio.defaultExportQuality);
		qualityOpen = prefs.quality === 'custom';
		fileOutput = 'one';
		exportFailure = null;
		exported = null;
		chooseOpeningLayout();
	}

	function chooseOpeningLayout() {
		layout = studio.defaultExportLayout;
		switchedFromAssembled = layout !== studio.activeLayout;
	}

	let isOpen = $derived(studio.exportModalOpen && Boolean(studio.activeModel) && studio.activeModelRenderable);

	onOpen(() => isOpen, initializeForm);

	// A name typed here is for the layout chosen here, so it goes when the dialog closes.
	$effect(() => {
		if (!isOpen) return;
		return () => {
			if (studio.layouts.length > 0) studio.resetExportFilename();
		};
	});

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

	/** Changes how this model is exported, now and the next time. */
	function changePrefs(patch: ModelExportPrefs) {
		Object.assign(prefs, patch);
		exportFailure = null;
		if (studio.activeModelId) saveModelExportPrefs(studio.activeModelId, patch);
	}

	function keepDeflections() {
		const { linearDeflection, angularDeflection } = prefs;
		if (!deflectionProblem(prefs)) changePrefs({ linearDeflection, angularDeflection });
	}

	function exportOptions(): ExportOptions {
		const options: ExportOptions = qualityOptions(prefs);
		if (layout) options.layout = layout;
		if (!allPartsSelected) options.parts = [...selectedParts];
		if (separateFiles) options.separate_files = true;
		return options;
	}

	function describeExport(result: DirectSlicerExportResult, fallbackName: string): Exported {
		if (result.output_dir) {
			const filenames = (result.files ?? []).map((file) => pathBasename(file.path));
			return { folder: result.output_dir, filenames };
		}
		const filename = pathBasename(result.path ?? '') || fallbackName;
		const { openedInSlicer, slicerError } = result;
		return { filename, sizeKb: Math.ceil((result.size ?? 0) / 1024), openedInSlicer, slicerError };
	}

	/** Runs an export from the dialog and shows how it went. */
	async function runExport(send: () => Promise<DirectSlicerExportResult>) {
		if (!canExport || !studio.activeModel) return;

		exportFailure = null;
		exported = null;
		const problem = deflectionProblem(prefs);
		if (problem) {
			qualityOpen = true;
			exportFailure = { error: problem };
			return;
		}

		const stem = studio.exportFilename.trim() || studio.activeModel.local_id || 'model';
		const fallbackName = `${stem}.${separateFiles ? 'zip' : format}`;
		const result = await send();
		if (result.cancelled) return;
		if (!result.ok) {
			exportFailure = { ...result, error: result.error || 'Export failed' };
			return;
		}
		exported = describeExport(result, fallbackName);
	}

	function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		void runExport(() => studio.exportActiveModel(format, exportOptions()));
	}

	function exportToSlicer() {
		const filename = studio.exportFilename.trim() || undefined;
		void runExport(() => studio.exportToSlicer({ ...exportOptions(), format, layout, filename }));
	}

	async function openInSlicer() {
		const slicerError = await studio.openLastExportInSlicer();
		if (exported && 'filename' in exported) {
			exported = { ...exported, openedInSlicer: !slicerError, slicerError };
		}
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

{#snippet exportedAction(label: string, onclick: () => void)}
	<button
		type="button"
		class="btn h-6 min-h-0 border border-current/30 btn-ghost px-2 font-medium btn-xs hover:border-current/50"
		{onclick}
	>
		{label}
	</button>
{/snippet}

{#snippet exportedActions()}
	{#if studio.hasDesktop && studio.lastExportPath}
		<div class="flex flex-wrap items-center gap-1.5 pt-1">
			{@render exportedAction(revealLabel, () => void studio.revealLastExport())}
			{#if !studio.lastExportIsDir}
				{@render exportedAction('Open in Slicer', () => void openInSlicer())}
			{/if}
		</div>
	{/if}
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
			{#if studio.layouts.length > 0}
				<SegmentedControl
					legend="Export Layout"
					options={choices.map(({ key, label }) => ({ value: key, label }))}
					value={layout}
					disabled={studio.exporting}
					hint={layoutChoice?.description}
					onselect={handleLayoutChange}
				>
					{#if switchedFromAssembled}
						<p class="hint" role="status">Using "{layoutChoice?.label}" (switched from Assembled)</p>
					{/if}
				</SegmentedControl>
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
					<legend class="sr-only">Parts</legend>
					<div class="flex items-center gap-2">
						<span class="text-xs font-semibold" aria-hidden="true">Parts</span>
						<span class="hint">{selectedParts.length} of {parts.length} selected</span>
						<button
							type="button"
							class="btn ml-auto h-5 min-h-0 btn-ghost px-1.5 text-2xs text-primary-text btn-xs"
							onclick={() => (selectedParts = allPartsSelected ? [] : [...parts])}
						>
							{allPartsSelected ? 'Select none' : 'Select all'}
						</button>
					</div>
					<div
						class="grid max-h-36 grid-cols-2 gap-x-3 gap-y-1 overflow-y-auto rounded-box border border-base-300 px-2.5 py-2"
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
			{/if}

			<SegmentedControl
				legend="Format"
				options={FORMAT_OPTIONS}
				value={format}
				disabled={studio.exporting}
				mono
				hint={formatHint}
				onselect={(next) => changePrefs({ format: next })}
			/>

			{#if hasSeveralParts}
				<SegmentedControl
					legend="File Output"
					options={FILE_OUTPUT_OPTIONS}
					value={fileOutput}
					disabled={studio.exporting}
					hint={fileOutputHint}
					onselect={(next) => (fileOutput = next)}
				>
					{#if separateFiles && studio.hasDesktop}
						<p class="hint">{ONE_FILE_ONLY}</p>
					{/if}
				</SegmentedControl>
			{/if}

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

			<!-- Mesh Quality -->
			{#if isMeshFormat(format)}
				<div class="space-y-1.5">
					<button
						type="button"
						class="flex w-full cursor-pointer items-center gap-1.5 rounded-field text-xs focus-visible:outline-offset-1 focus-visible:outline-primary focus-visible:outline-solid"
						aria-expanded={qualityOpen}
						onclick={() => (qualityOpen = !qualityOpen)}
					>
						<LucideChevronRight
							class="h-3 w-3 shrink-0 opacity-60 transition-transform {qualityOpen ? 'rotate-90' : ''}"
							aria-hidden="true"
						/>
						<span class="font-semibold">Mesh Quality</span>
						<span class="hint ml-auto">{qualityOption?.label}</span>
					</button>
					{#if qualityOpen}
						<SegmentedControl
							legend="Mesh Quality"
							legendHidden
							options={QUALITY_OPTIONS}
							value={prefs.quality}
							disabled={studio.exporting}
							hint={qualityOption?.hint}
							onselect={(next) => changePrefs({ quality: next })}
						/>
						{#if prefs.quality === 'custom'}
							<div class="grid grid-cols-2 gap-2.5">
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
										disabled={studio.exporting}
										bind:value={prefs.linearDeflection}
										onchange={keepDeflections}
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
										disabled={studio.exporting}
										bind:value={prefs.angularDeflection}
										onchange={keepDeflections}
										class="input-bordered input w-full font-mono input-xs"
									/>
								</div>
							</div>
						{/if}
					{/if}
				</div>
			{/if}

			<!-- Destination -->
			<p class="hint">
				{#if studio.hasDesktop}
					Export folder: <span class="font-mono break-all">{studio.config.export_dir}</span>.
					<span class="font-medium">Export .{format.toUpperCase()}</span>
					opens a {separateFiles ? 'folder' : 'Save'} dialog there.
					{#if !separateFiles}
						<span class="font-medium">Export to Slicer</span> saves directly to it, replacing a file of the same
						name.
					{/if}
				{:else if separateFiles}
					The exported files will download in your browser as one .zip.
				{:else}
					The exported file will download in your browser.
				{/if}
			</p>

			<!-- Inline feedback -->
			{#if exportFailure}
				{@render failureAlert('Export Failed', exportFailure)}
			{/if}

			{#if exported && 'folder' in exported}
				{@const count = exported.filenames.length}
				<Alert variant="success" title="Exported">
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
					{@render exportedActions()}
				</Alert>
			{:else if exported}
				<Alert
					variant={exported.slicerError ? 'warning' : 'success'}
					title={exported.slicerError ? "Exported, but couldn't open slicer" : 'Exported'}
				>
					<p class="select-text">
						{#if exported.openedInSlicer}Opened{/if}
						<code class="font-mono break-all">{exported.filename}</code>
						{#if exported.openedInSlicer}in slicer{/if}
						<span class="whitespace-nowrap opacity-75">({exported.sizeKb} KB)</span>
					</p>
					{#if exported.slicerError}
						<p class="break-words whitespace-pre-wrap select-text">{exported.slicerError}</p>
					{/if}
					{@render exportedActions()}
				</Alert>
			{/if}
		</form>
	{/if}

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={studio.exporting} onclick={closeModal}>
				{exported ? 'Done' : 'Cancel'}
			</button>
			{#if studio.hasDesktop}
				<button
					type="button"
					class="btn btn-outline btn-sm"
					disabled={!canExport || separateFiles}
					title={separateFiles ? ONE_FILE_ONLY : 'Save to the export folder and open in the slicer'}
					onclick={exportToSlicer}
				>
					<LucidePrinter class="h-3.5 w-3.5" aria-hidden="true" />
					Export to Slicer
				</button>
			{/if}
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
