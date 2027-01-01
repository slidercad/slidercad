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
	import FormField from './FormField.svelte';
	import PathInput from './PathInput.svelte';
	import FoldedText from './FoldedText.svelte';
	import LucideExternalLink from '~icons/lucide/external-link';

	const formId = $props.id();
	const partsLabelId = `${formId}-parts`;

	const FORMAT_OPTIONS: { value: ExportFormat; label: string }[] = [
		{ value: '3mf', label: '.3MF' },
		{ value: 'stl', label: '.STL' },
		{ value: 'step', label: '.STEP' },
	];

	const QUALITY_OPTIONS: { value: ExportQuality; label: string }[] = [
		{ value: 'draft', label: 'Draft' },
		{ value: 'standard', label: 'Standard' },
		{ value: 'fine', label: 'Fine' },
		{ value: 'custom', label: 'Custom' },
	];

	type FileOutput = 'one' | 'per-part';
	const FILE_OUTPUT_OPTIONS: { value: FileOutput; label: string }[] = [
		{ value: 'one', label: 'One file' },
		{ value: 'per-part', label: 'One file per part' },
	];

	const ONE_FILE_ONLY = 'Open in Slicer needs One file. A .3MF keeps the named parts separate in the slicer.';

	/** What was exported: one file, or a folder of them. */
	type Exported =
		| { filename: string; sizeKb: number; openedInSlicer?: boolean; slicerError?: string }
		| { folder: string; filenames: string[] };

	/** The model's own format and quality, which the dialog opens with and changes. */
	let prefs = $state<ResolvedExportPrefs>(loadModelExportPrefs('', 'standard'));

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
	let choices = $derived(layoutChoices(studio.layouts));
	let layoutChoice = $derived(choices.find(({ key }) => key === layout));
	let hasSeveralParts = $derived(parts.length > 1);
	let allPartsSelected = $derived(selectedParts.length === parts.length);
	let noPartsSelected = $derived(hasSeveralParts && selectedParts.length === 0);
	let separateFiles = $derived(hasSeveralParts && fileOutput === 'per-part');
	let showFilename = $derived(!studio.hasDesktop || separateFiles);
	let partFileSuffix = $derived(`_{part}.${format}`);
	let canExport = $derived(!studio.exporting && !resolving && !layoutFailure && !noPartsSelected);
	let saveButtonLabel = $derived.by(() => {
		const ext = `.${format.toUpperCase()}`;
		if (studio.hasDesktop) return separateFiles ? 'Save to Folder…' : `Save as ${ext}…`;
		return separateFiles ? 'Download .ZIP' : `Download ${ext}`;
	});

	function initializeForm() {
		prefs = loadModelExportPrefs(studio.activeModelId ?? '', studio.defaultExportQuality);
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
		if (!showFilename && suggestedFilename) options.filename = suggestedFilename;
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
		const filename = (showFilename ? studio.exportFilename.trim() : suggestedFilename) || undefined;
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
			<FoldedText label="Show Python traceback" text={failure.traceback} class="max-h-40" />
		{/if}
		{#if failure.output}
			<FoldedText label="Show build output" text={failure.output} class="max-h-40" />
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

{#snippet exportedActions(showOpenInSlicer: boolean)}
	{#if studio.hasDesktop && studio.lastExportPath}
		<div class="flex flex-wrap items-center gap-1.5 pt-1">
			{@render exportedAction(revealLabel, () => void studio.revealLastExport())}
			{#if showOpenInSlicer && !studio.lastExportIsDir}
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
	width="w-[32rem]"
	draggable
	resizable
	onclose={closeModal}
>
	{#if studio.activeModel}
		<form id={formId} class="export-form space-y-2.5" aria-label="Export Model" onsubmit={handleSubmit} novalidate>
			{#if studio.layouts.length > 0}
				<FormField label="Export Layout" for="export-layout-select" inline>
					<select
						id="export-layout-select"
						value={layout}
						disabled={studio.exporting}
						onchange={(e) => handleLayoutChange(e.currentTarget.value)}
						class="select-bordered select w-full text-xs select-sm"
					>
						{#each choices as choice (choice.key)}
							<option value={choice.key}>{choice.label}</option>
						{/each}
					</select>
					{#if switchedFromAssembled}
						<p class="hint" role="status">Using "{layoutChoice?.label}" (switched from Assembled)</p>
					{/if}
				</FormField>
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
				<div class="form-field form-field--inline" role="group" aria-labelledby={partsLabelId}>
					<span id={partsLabelId} class="form-field__label">Parts</span>
					<div class="form-field__body">
						<ul class="max-h-36 space-y-1 overflow-y-auto pt-1">
							{#each parts as part (part)}
								<li>
									<label class="flex min-w-0 cursor-pointer items-center gap-2 text-xs">
										<input
											type="checkbox"
											class="checkbox shrink-0 checkbox-xs"
											disabled={studio.exporting}
											checked={selectedParts.includes(part)}
											onchange={() => togglePart(part)}
										/>
										<span class="truncate" title={part}>{part}</span>
									</label>
								</li>
							{/each}
						</ul>
						<div class="flex items-center gap-2 pt-0.5">
							<span class="hint">{selectedParts.length} of {parts.length} selected</span>
							<button
								type="button"
								class="btn h-5 min-h-0 btn-ghost px-1.5 text-2xs text-primary-text btn-xs"
								disabled={studio.exporting}
								onclick={() => (selectedParts = allPartsSelected ? [] : [...parts])}
							>
								{allPartsSelected ? 'Select none' : 'Select all'}
							</button>
						</div>
						{#if noPartsSelected}
							<p class="hint hint--warning" role="status">Select at least one part to export.</p>
						{/if}
					</div>
				</div>
			{/if}

			<FormField label="Format" for="export-format-select" inline>
				<select
					id="export-format-select"
					value={format}
					disabled={studio.exporting}
					onchange={(e) => changePrefs({ format: e.currentTarget.value as ExportFormat })}
					class="select-bordered select w-full font-mono text-xs select-sm"
				>
					{#each FORMAT_OPTIONS as option (option.value)}
						<option value={option.value}>{option.label}</option>
					{/each}
				</select>
			</FormField>

			{#if hasSeveralParts}
				<FormField label="File Output" for="export-file-output-select" inline>
					<select
						id="export-file-output-select"
						value={fileOutput}
						disabled={studio.exporting}
						onchange={(e) => (fileOutput = e.currentTarget.value as FileOutput)}
						class="select-bordered select w-full text-xs select-sm"
					>
						{#each FILE_OUTPUT_OPTIONS as option (option.value)}
							<option value={option.value}>{option.label}</option>
						{/each}
					</select>
					{#if separateFiles && studio.hasDesktop}
						<p class="hint">{ONE_FILE_ONLY}</p>
					{/if}
				</FormField>
			{/if}

			{#if isMeshFormat(format)}
				<FormField label="Mesh Quality" for="export-quality-select" inline>
					<select
						id="export-quality-select"
						value={prefs.quality}
						disabled={studio.exporting}
						onchange={(e) => changePrefs({ quality: e.currentTarget.value as ExportQuality })}
						class="select-bordered select w-full text-xs select-sm"
					>
						{#each QUALITY_OPTIONS as option (option.value)}
							<option value={option.value}>{option.label}</option>
						{/each}
					</select>
					{#if prefs.quality === 'custom'}
						<div class="grid grid-cols-2 gap-2.5 pt-1">
							<div class="space-y-1">
								<label class="block text-2xs font-medium" for="export-linear-deflection">
									Linear (mm)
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
									Angular (rad)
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
				</FormField>
			{/if}

			{#if showFilename}
				<FormField label={separateFiles ? 'Filename prefix' : 'Filename'} for="export-filename-input" inline>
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
					{#if studio.exportFilenameEdited || (separateFiles && !studio.hasDesktop)}
						<div class="flex items-center gap-2">
							{#if separateFiles && !studio.hasDesktop}
								<p class="hint">
									Files named <code class="font-mono">{studio.exportFilename}{partFileSuffix}</code>
								</p>
							{/if}
							{#if studio.exportFilenameEdited}
								<button
									type="button"
									class="btn ml-auto h-5 min-h-0 btn-ghost px-1.5 text-2xs text-primary-text btn-xs"
									disabled={studio.exporting}
									onclick={() => studio.resetExportFilename(suggestedFilename)}
								>
									Reset
								</button>
							{/if}
						</div>
					{/if}
				</FormField>
			{/if}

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
					{@render exportedActions(false)}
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
					{@render exportedActions(!exported.openedInSlicer)}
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
					title={separateFiles ? ONE_FILE_ONLY : undefined}
					onclick={exportToSlicer}
				>
					<LucideExternalLink class="h-3.5 w-3.5" aria-hidden="true" />
					Open in Slicer
				</button>
			{/if}
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={!canExport}>
				{#if studio.exporting}
					<span class="loading loading-xs loading-spinner"></span>
					<span>Saving…</span>
				{:else}
					{saveButtonLabel}
				{/if}
			</button>
		</div>
	{/snippet}
</DialogShell>
