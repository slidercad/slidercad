<script lang="ts">
	import * as api from '../lib/api';
	import { externalComponentLibraries } from '../lib/modelTree';
	import { noParametersHint } from '../lib/modelFailure';
	import { splitFields } from '../lib/params';
	import { searchParams } from '../lib/paramSearch';
	import { paramSections } from '../lib/paramSections.svelte';
	import { modelReadmeDir } from '../lib/readmeLinks';
	import { linkedGroups, readmeLinksByPath } from '../lib/readmeParameters';
	import type { ParamField as ParamFieldType, ReadmeHeading } from '../lib/types';
	import { scrollOffset } from '../lib/scrollOffset';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import CollapseAllButton from './CollapseAllButton.svelte';
	import Pane from './Pane.svelte';
	import ParamField from './ParamField.svelte';
	import ParamGroup from './ParamGroup.svelte';
	import PaneSearchButton from './PaneSearchButton.svelte';
	import PaneSearchField from './PaneSearchField.svelte';
	import PresetBar from './PresetBar.svelte';

	let split = $derived(splitFields(studio.fields));
	let coreOpen = $state(true);
	let matches = $derived(searchParams(studio.fields, studio.paramSearch.query, studio.params, studio.dynamicState));
	$effect(() => {
		void studio.activeModelId;
		studio.paramSearch.close();
	});

	let isBusy = $derived(studio.rendering || studio.exporting || studio.modelLoading);
	// Load and parse failures leave no parameters; build and action failures keep them editable.
	let modelBroken = $derived(
		studio.modelFailure?.stage === 'load' || studio.modelFailure?.stage === 'parse' ? studio.modelFailure : null,
	);
	let crossLibraryComponents = $derived(
		externalComponentLibraries(studio.activeModel?.library_id, studio.config.libraries ?? [], studio.models),
	);

	// Going back returns the parameters to where they were scrolled, once they are drawn.
	$effect(() => {
		const target = studio.parametersTarget;
		const pane = studio.parametersPane;
		if (!target || !pane || studio.modelLoading || studio.activeModel?.id !== target.modelId) return;
		pane.scrollTop = target.top;
		studio.parametersTarget = null;
	});

	// Fields link to what explains them in the READMEs of the open model and of the components it uses.
	let readmeHeadings = $state.raw(new Map<string, ReadmeHeading[]>());
	let readmeLinks = $derived(readmeLinksByPath(studio.activeModel?.id ?? '', studio.fields, readmeHeadings));
	let readmeModelIds = $derived(
		[studio.activeModel?.id, ...linkedGroups(studio.fields).map((g) => g.modelId)].join('\n'),
	);

	let readmeTargetsKey = $derived.by(() => {
		const ids = new Set(readmeModelIds.split('\n').filter(Boolean));
		return studio.models
			.filter((m) => ids.has(m.id) && m.has_readme)
			.map((m) => `${m.id}\t${m.library_id}\t${modelReadmeDir(m)}`)
			.sort()
			.join('\n');
	});

	$effect(() => {
		const key = readmeTargetsKey;
		void studio.readmeRevision;
		if (!key) {
			readmeHeadings = new Map();
			return;
		}
		const targets = key.split('\n').map((line) => {
			const [id = '', libraryId = '', dir = ''] = line.split('\t');
			return { id, libraryId, dir };
		});
		let stale = false;
		void Promise.all(targets.map(async (t) => [t.id, await parameterHeadings(t.libraryId, t.dir)] as const)).then(
			(entries) => {
				if (!stale) readmeHeadings = new Map(entries);
			},
		);
		return () => {
			stale = true;
		};
	});

	async function parameterHeadings(libraryId: string, dir: string): Promise<ReadmeHeading[]> {
		try {
			return (await api.getReadme(libraryId, dir)).parameters;
		} catch {
			return []; // The README's own view reports why it cannot be read.
		}
	}
</script>

{#snippet paramField(field: ParamFieldType, section = false)}
	<ParamField
		{field}
		{section}
		inSpec={studio.activeModelIsSpec}
		rootParams={studio.params}
		groupParams={studio.params}
		presetDefaults={studio.presetDefaults}
		components={studio.components}
		externalComponentLibraries={crossLibraryComponents}
		selectedComponentPresets={studio.selectedComponentPresets}
		presetComponentPresets={studio.presetComponentPresets}
		paramLinks={studio.paramLinks}
		presetLinks={studio.presetLinks}
		boundFieldPaths={studio.boundFieldPaths}
		liveLinkErrors={studio.liveLinkErrors}
		variables={studio.modelVariables.choices}
		variableOverride={studio.modelVariables.overridden}
		dynamicState={studio.dynamicState}
		onUpdate={(path, val, mode) => studio.updateParam(path, val, mode)}
		onResetField={(path, val, link) => studio.resetField(path, val, link)}
		onLinkVariable={(path, varName) => studio.linkVariable(path, varName)}
		onUnlinkVariable={(path) => studio.unlinkVariable(path)}
		onCreateAndLinkVariable={(path, edit, plan) => studio.createAndLinkVariable(path, edit, plan)}
		onOpenVariables={(focusName) => studio.openVariables(focusName)}
		onRebuild={() => void studio.triggerRender(false)}
		onPreviewCommit={() => studio.commitPreviewIfStale()}
		onToggleNullableGroup={(path, f, enabled) => studio.toggleNullableGroup(path, f, enabled)}
		onSelectComponentPreset={(path, presetKey) => studio.selectComponentPreset(path, presetKey)}
		onResetComponentGroup={(path) => studio.resetComponentGroupToPreset(path)}
		onOpenComponent={(compId) => void studio.openComponent(compId)}
		{readmeLinks}
		{matches}
		onOpenReadme={(link) => studio.showReadme(link.modelId, link.headingId)}
	/>
{/snippet}

<Pane pane="params" id="model-workspace">
	{#snippet actions()}
		{#if studio.canSearchParams}
			<PaneSearchButton search={studio.paramSearch} />
		{/if}
		<CollapseAllButton
			anyOpen={paramSections.anyOpen}
			canExpand={paramSections.canExpand}
			onCollapse={() => paramSections.collapseAll()}
			onExpand={() => paramSections.expandAll()}
		/>
	{/snippet}
	{#snippet toolbar()}
		{#if studio.activeModel && !modelBroken && !studio.activeModelIsScript}
			<PresetBar />
			{#if studio.canSearchParams && studio.paramSearch.isOpen}
				<div class="flex">
					<PaneSearchField
						search={studio.paramSearch}
						label="Search parameters"
						placeholder="Search parameters..."
					/>
				</div>
			{/if}
		{/if}
	{/snippet}
	{#if studio.modelLoading && !studio.activeModel}
		<div class="nav-pane__notice nav-pane__notice--text flex items-center gap-2">
			<span class="loading loading-xs loading-spinner text-primary-text"></span>
			<span>Loading model...</span>
		</div>
	{:else if modelBroken}
		<div class="nav-pane__notice nav-pane__notice--text">{noParametersHint(modelBroken)}</div>
	{:else if !studio.activeModel}
		<div class="nav-pane__notice nav-pane__notice--text">No model selected.</div>
	{:else}
		<!-- Scrollable Parameters / Script Body -->
		<div
			bind:this={studio.parametersPane}
			class="nav-pane__scroll nav-pane__sections @container flex-1 overflow-x-hidden"
			{@attach scrollOffset}
		>
			{#each studio.activeModel.diagnostics ?? [] as diagnostic (diagnostic.code + diagnostic.symbol)}
				<div class="nav-pane__notice">
					<Alert variant="warning" title="SliderCAD cannot use part of this file">
						<p>{diagnostic.message}</p>
					</Alert>
				</div>
			{/each}
			{#if studio.activeModelIsScript}
				<div class="nav-pane__notice">
					<Alert variant="info" title="Direct build123d Script">
						<p>
							This script has no <code>@dataclass</code> parameters and renders its geometry directly.
							Edit the script to update the model, or add a <code>create</code> function that takes a
							<code>@dataclass</code> of parameters for interactive controls.
						</p>
						<div class="pt-1">
							<button
								type="button"
								class="btn btn-primary btn-xs"
								disabled={isBusy}
								onclick={() => void studio.rebuild()}
							>
								Rebuild
							</button>
						</div>
					</Alert>
				</div>
			{:else}
				{#if matches?.size === 0}
					<div class="nav-pane__notice nav-pane__notice--text">No parameters match your search.</div>
				{/if}
				{#if split.coreFields.some((field) => matches?.has(field.path) ?? true)}
					<ParamGroup
						label="Core Parameters"
						section
						collapsible
						bind:open={coreOpen}
						searching={matches !== null}
					>
						{#each split.coreFields as field (`${studio.activeModelId}:${field.path}`)}
							{@render paramField(field)}
						{/each}
					</ParamGroup>
				{/if}

				{#each split.nestedGroups as group (`${studio.activeModelId}:${group.path}`)}
					{@render paramField(group, true)}
				{/each}
			{/if}
		</div>
	{/if}
</Pane>
