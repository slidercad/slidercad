<script lang="ts">
	import * as api from '../lib/api';
	import { externalComponentLibraries } from '../lib/modelTree';
	import { noParametersHint } from '../lib/modelFailure';
	import { splitFields } from '../lib/params';
	import { modelReadmeDir } from '../lib/readmeLinks';
	import { linkedGroups, readmeLinksByPath } from '../lib/readmeParameters';
	import type { ParamField as ParamFieldType, ReadmeHeading } from '../lib/types';
	import { scrollOffset } from '../lib/scrollOffset';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import Alert from './Alert.svelte';
	import ModelReadme from './ModelReadme.svelte';
	import ParamField from './ParamField.svelte';
	import ParamGroup from './ParamGroup.svelte';
	import PresetBar from './PresetBar.svelte';
	import ReadmeActions from './ReadmeActions.svelte';

	const TABS = [
		{ tab: 'parameters', label: 'Parameters' },
		{ tab: 'readme', label: 'README' },
	] as const;

	// The README is a tab here unless it has a pane of its own.
	let showingReadme = $derived(studio.showingReadme && !workspaceLayout.readmePaneOpen);
	let split = $derived(splitFields(studio.fields));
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
		dynamicState={studio.dynamicState}
		onUpdate={(path, val, mode) => studio.updateParam(path, val, mode)}
		onPreviewCommit={() => studio.commitPreviewIfStale()}
		onToggleNullableGroup={(path, f, enabled) => studio.toggleNullableGroup(path, f, enabled)}
		onSelectComponentPreset={(path, presetKey) => studio.selectComponentPreset(path, presetKey)}
		onResetComponentGroup={(path) => studio.resetComponentGroupToPreset(path)}
		onOpenComponent={(compId) => void studio.openComponent(compId)}
		{readmeLinks}
		onOpenReadme={(link) => studio.showReadme(link.modelId, link.headingId)}
	/>
{/snippet}

<section id="model-workspace" class="flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-base-100">
	<!-- Parameters Header & Presets -->
	<div class="nav-pane__header shrink-0 space-y-2">
		<div class="flex min-h-6 items-center justify-between gap-1">
			{#if studio.activeModel && !workspaceLayout.readmePaneOpen}
				<div role="tablist" aria-label="Model panes" class="nav-pane__tabs tabs-border tabs tabs-xs">
					{#each TABS as pane (pane.tab)}
						{@const selected = (pane.tab === 'readme') === showingReadme}
						<button
							type="button"
							role="tab"
							aria-selected={selected}
							class="tab text-xs font-semibold tracking-wider uppercase {selected ? 'tab-active' : ''}"
							onclick={() => studio.showTab(pane.tab)}
						>
							{pane.label}
						</button>
					{/each}
				</div>
				{#if showingReadme}
					<ReadmeActions />
				{/if}
			{:else}
				<span class="truncate text-xs font-semibold tracking-wider uppercase opacity-70"> Parameters </span>
			{/if}
		</div>
		{#if studio.activeModel && !modelBroken && !studio.activeModelIsScript && !showingReadme}
			<PresetBar />
		{/if}
	</div>

	{#if showingReadme && studio.readmeModel}
		<ModelReadme model={studio.readmeModel} />
	{:else if studio.modelLoading && !studio.activeModel}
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
					<Alert variant="warning" title="Name not recognised">
						<p>{diagnostic.message}</p>
					</Alert>
				</div>
			{/each}
			{#if studio.activeModelIsScript}
				<div class="nav-pane__notice">
					<Alert variant="info" title="Direct build123d Script">
						<p>
							This script has no <code>@dataclass</code> parameters and renders its geometry directly.
							Edit the script to update the model, or add a <code>create_&lt;file name&gt;</code> function
							and a
							<code>&lt;FileName&gt;Params</code> dataclass for interactive controls.
						</p>
						<div class="pt-1">
							<button
								type="button"
								class="btn btn-primary btn-xs"
								disabled={isBusy}
								onclick={() => void studio.triggerRender(false, true)}
							>
								Rebuild
							</button>
						</div>
					</Alert>
				</div>
			{:else}
				{#if split.coreFields.length > 0}
					<ParamGroup label="Core Parameters" section collapsible>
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
</section>
