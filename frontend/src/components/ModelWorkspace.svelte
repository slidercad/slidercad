<script lang="ts">
	import { externalComponentLibraries } from '../lib/modelTree';
	import { noParametersHint } from '../lib/modelFailure';
	import { splitFields } from '../lib/params';
	import { libraryFilePath, modelOwnFolderPath, modelReadmeDir } from '../lib/readmeLinks';
	import { studio } from '../lib/studioState.svelte';
	import LucidePencil from '~icons/lucide/pencil';
	import Alert from './Alert.svelte';
	import IconButton from './IconButton.svelte';
	import ParamField from './ParamField.svelte';
	import PresetBar from './PresetBar.svelte';
	import ReadmeMissing from './ReadmeMissing.svelte';
	import ReadmeView from './ReadmeView.svelte';

	const PANES = [
		{ tab: 'parameters', label: 'Parameters' },
		{ tab: 'readme', label: 'README' },
	] as const;

	let split = $derived(splitFields(studio.fields));
	let isBusy = $derived(studio.rendering || studio.exporting || studio.modelLoading);
	// Load and parse failures leave no parameters; build and action failures keep them editable.
	let modelBroken = $derived(
		studio.modelFailure?.stage === 'load' || studio.modelFailure?.stage === 'parse' ? studio.modelFailure : null,
	);
	let crossLibraryComponents = $derived(
		externalComponentLibraries(studio.activeModel?.library_id, studio.config.libraries ?? [], studio.models),
	);
</script>

<section id="model-workspace" class="flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-base-100">
	<!-- Parameters Header & Presets -->
	<div class="nav-pane__header shrink-0 space-y-2 border-b border-base-300/70">
		<div class="flex min-h-6 items-center justify-between gap-1">
			{#if studio.activeModel}
				<div role="tablist" aria-label="Model panes" class="nav-pane__tabs tabs-border tabs tabs-xs">
					{#each PANES as pane (pane.tab)}
						{@const selected = (pane.tab === 'readme') === studio.showingReadme}
						<button
							type="button"
							role="tab"
							aria-selected={selected}
							class="tab text-xs font-semibold tracking-wider uppercase {selected ? 'tab-active' : ''}"
							onclick={() => (studio.workspaceTab = pane.tab)}
						>
							{pane.label}
						</button>
					{/each}
				</div>
				{#if studio.showingReadme && studio.activeModel.has_readme && studio.hasDesktop && !studio.activeLibraryReadOnly}
					<IconButton
						label="Edit README"
						title="Edit README.md in your editor"
						icon={LucidePencil}
						quiet
						onclick={() =>
							void studio.openModelInEditor(libraryFilePath(studio.activeModel?.dir ?? '', 'README.md'))}
					/>
				{/if}
			{:else}
				<span class="truncate text-xs font-semibold tracking-wider uppercase opacity-70"> Parameters </span>
			{/if}
		</div>
		{#if studio.activeModel && !modelBroken && !studio.activeModelIsScript && !studio.showingReadme}
			<PresetBar />
		{/if}
	</div>

	{#if studio.showingReadme && studio.activeModel}
		<div class="nav-pane__body min-w-0 flex-1 overflow-x-hidden overflow-y-auto">
			{#if studio.activeModel.has_readme}
				{#key studio.activeModel.id}
					<ReadmeView libraryId={studio.activeModel.library_id} dir={modelReadmeDir(studio.activeModel)} />
				{/key}
			{:else}
				{@const ownFolder = modelOwnFolderPath(studio.activeModel)}
				<ReadmeMissing
					subject="this model"
					folder={`${modelReadmeDir(studio.activeModel)}/`}
					revealPath={studio.activeModel.path}
					moveTo={ownFolder ? { from: studio.activeModel.rel_path, to: ownFolder } : undefined}
				/>
			{/if}
		</div>
	{:else if studio.modelLoading && !studio.activeModel}
		<div class="nav-pane__notice flex items-center gap-2 text-xs opacity-60">
			<span class="loading loading-xs loading-spinner text-primary-text"></span>
			<span>Loading model...</span>
		</div>
	{:else if modelBroken}
		<div class="nav-pane__notice hint">{noParametersHint(modelBroken)}</div>
	{:else if !studio.activeModel}
		<div class="nav-pane__notice text-xs opacity-60">No model selected.</div>
	{:else}
		<!-- Scrollable Parameters / Script Body -->
		<div class="nav-pane__body @container flex-1 space-y-3 overflow-x-hidden overflow-y-auto">
			{#each studio.activeModel.diagnostics ?? [] as diagnostic (diagnostic.code + diagnostic.symbol)}
				<Alert variant="warning" title="Name not recognised">
					<p>{diagnostic.message}</p>
				</Alert>
			{/each}
			{#if studio.activeModelIsScript}
				<Alert variant="info" title="Direct build123d Script">
					<p>
						This script has no <code>@dataclass</code> parameters and renders its geometry directly. Edit
						the script to update the model, or add a <code>create_&lt;file name&gt;</code> function and a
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
			{:else}
				{#if split.coreFields.length > 0}
					<details
						class="collapse-arrow collapse min-w-0 rounded-box border border-base-300 bg-base-200/60"
						open
					>
						<summary class="collapse-title min-h-0 min-w-0 py-2 pr-9 pl-3 text-xs font-semibold">
							Core Parameters
						</summary>
						<div class="collapse-content min-w-0 px-3 pt-1 pb-3">
							<div class="min-w-0 space-y-2.5 border-t border-base-300/70 pt-2">
								{#each split.coreFields as field (`${studio.activeModelId}:${field.path}`)}
									<ParamField
										{field}
										rootParams={studio.params}
										groupParams={studio.params}
										presetDefaults={studio.presetDefaults}
										onUpdate={(path, val, mode) => studio.updateParam(path, val, mode)}
										onPreviewCommit={() => studio.commitPreviewIfStale()}
									/>
								{/each}
							</div>
						</div>
					</details>
				{/if}

				{#each split.nestedGroups as group (`${studio.activeModelId}:${group.path}`)}
					<ParamField
						field={group}
						rootParams={studio.params}
						groupParams={studio.params}
						presetDefaults={studio.presetDefaults}
						components={studio.components}
						externalComponentLibraries={crossLibraryComponents}
						selectedComponentPresets={studio.selectedComponentPresets}
						presetComponentPresets={studio.presetComponentPresets}
						onUpdate={(path, val, mode) => studio.updateParam(path, val, mode)}
						onPreviewCommit={() => studio.commitPreviewIfStale()}
						onToggleNullableGroup={(path, f, enabled) => studio.toggleNullableGroup(path, f, enabled)}
						onSelectComponentPreset={(path, presetKey) => studio.selectComponentPreset(path, presetKey)}
						onResetComponentGroup={(path) => studio.resetComponentGroupToPreset(path)}
						onOpenComponent={(compId) => void studio.openComponent(compId)}
					/>
				{/each}
			{/if}
		</div>
	{/if}
</section>
