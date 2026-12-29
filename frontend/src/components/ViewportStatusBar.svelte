<script lang="ts">
	import { Copier } from '../lib/copier.svelte';
	import { loadModelExportPrefs } from '../lib/exportPrefs';
	import { pathBasename, revealActionLabel } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import LucideCircleAlert from '~icons/lucide/circle-alert';
	import LucideCode from '~icons/lucide/code';
	import LucideDownload from '~icons/lucide/download';
	import LucideFolder from '~icons/lucide/folder';
	import LucidePrinter from '~icons/lucide/printer';
	import LucideRotateCw from '~icons/lucide/rotate-cw';
	import LucideTriangleAlert from '~icons/lucide/triangle-alert';
	import ReferenceMenu from './ReferenceMenu.svelte';
	import StatusDrawer from './StatusDrawer.svelte';

	let elapsedMs = $state(0);
	let errorDrawerOpen = $state(false);
	let warningDrawerOpen = $state(false);
	const errorCopier = new Copier();
	const warningCopier = new Copier();

	let isBusy = $derived(studio.rendering || studio.exporting || studio.modelLoading);
	let hasModelError = $derived(studio.activeModelBroken);
	let exportDisabled = $derived(
		!studio.activeModel
			|| !studio.activeModelRenderable
			|| isBusy
			// A failed export or slicer says nothing about the model, and may work the next time.
			|| (studio.modelFailure !== null && studio.modelFailure.stage !== 'action'),
	);
	let slicerTitle = $derived.by(() => {
		// The dialog changes what the model is exported as.
		void studio.exportModalOpen;
		const { format } = loadModelExportPrefs(studio.activeModelId ?? '', studio.defaultExportQuality);
		const layout = studio.layouts.find(({ key }) => key === studio.defaultExportLayout);
		return `Export ${layout ? `"${layout.label}" as ` : ''}.${format.toUpperCase()} to export folder and open in slicer`;
	});
	let revealLabel = $derived(revealActionLabel(studio.os));

	let activeFilename = $derived.by(() => {
		const m = studio.activeModel;
		if (!m) return '';
		return pathBasename(m.rel_path || m.name);
	});

	let activeFileTitle = $derived.by(() => {
		const m = studio.activeModel;
		if (!m) return '';
		const headParts: string[] = [];
		if (m.library_name) headParts.push(m.library_name);
		if (m.rel_path) headParts.push(m.rel_path);
		return headParts.join(' · ') || m.name;
	});

	let errorSummary = $derived.by(() => {
		const failure = studio.modelFailure;
		if (!failure) return '';
		return failure.message.split(/\r?\n/)[0]?.trim() || failure.message;
	});

	$effect(() => {
		if (!studio.rendering) {
			elapsedMs = 0;
			return;
		}
		const start = studio.buildStartedAt ?? Date.now();
		elapsedMs = Math.max(0, Date.now() - start);
		const timer = setInterval(() => {
			elapsedMs = Math.max(0, Date.now() - start);
		}, 100);
		return () => clearInterval(timer);
	});

	// A new failure opens its details; one that is fixed takes them away.
	let failureKey = $derived.by(() => {
		const failure = studio.modelFailure;
		return failure ? `${failure.stage}\n${failure.message}\n${failure.traceback}` : '';
	});
	$effect(() => {
		errorDrawerOpen = failureKey !== '';
		errorCopier.reset();
	});

	let warning = $derived(studio.status.kind === 'ok' ? (studio.status.previewWarning ?? '') : '');
	let warningTraceback = $derived(studio.status.kind === 'ok' ? studio.status.previewTraceback : undefined);
	$effect(() => {
		if (!warning) warningDrawerOpen = false;
	});
	let warningKey = $derived(`${warning}\n${warningTraceback}`);
	$effect(() => {
		void warningKey;
		warningCopier.reset();
	});
</script>

<div
	class="viewport-status-bar @container relative grid min-h-9 shrink-0 grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-2 py-1 text-xs @[520px]:gap-3"
>
	{#if studio.modelFailure && errorDrawerOpen}
		<StatusDrawer
			variant="error"
			title={studio.modelFailure.title}
			summary={studio.modelFailure.summary}
			message={studio.modelFailure.message}
			traceback={studio.modelFailure.traceback}
			copier={errorCopier}
			onDismiss={() => (errorDrawerOpen = false)}
		/>
	{/if}

	{#if warning && warningDrawerOpen}
		<StatusDrawer
			variant="warning"
			title="Preview Warning"
			message={warning}
			traceback={warningTraceback}
			copier={warningCopier}
			onDismiss={() => (warningDrawerOpen = false)}
		/>
	{/if}

	{#if !studio.activeModel}
		<div class="col-span-3 flex items-center justify-center">
			<span class="text-2xs opacity-50">No model selected</span>
		</div>
	{:else}
		<!-- Left cluster: active file and quick actions -->
		<div class="flex min-w-0 items-center gap-1.5">
			<span class="path-text max-w-[14rem] truncate" title={activeFileTitle}>
				{activeFilename}
			</span>
			{#if studio.hasDesktop}
				<button
					type="button"
					class="btn btn-square h-6 min-h-0 w-6 shrink-0 btn-ghost opacity-75 btn-xs hover:opacity-100"
					title="Open in Editor"
					aria-label="Open model in editor"
					onclick={() => void studio.openActiveModelInEditor()}
				>
					<LucideCode class="h-3.5 w-3.5" aria-hidden="true" />
				</button>
				<button
					type="button"
					class="btn btn-square h-6 min-h-0 w-6 shrink-0 btn-ghost opacity-75 btn-xs hover:opacity-100"
					title={revealLabel}
					aria-label={revealLabel}
					onclick={() => void studio.revealActiveModel()}
				>
					<LucideFolder class="h-3.5 w-3.5" aria-hidden="true" />
				</button>
			{/if}
			{#if !hasModelError && !isBusy && studio.activeModelRenderable}
				<button
					type="button"
					class="btn btn-square h-6 min-h-0 w-6 shrink-0 btn-ghost opacity-75 btn-xs hover:opacity-100"
					title="Rebuild (Ctrl+R)"
					aria-label="Rebuild model"
					onclick={() => void studio.triggerRender(false, true)}
				>
					<LucideRotateCw class="h-3.5 w-3.5" aria-hidden="true" />
				</button>
			{/if}
		</div>

		<!-- Center cluster: viewport-centered build status, progress, or dimensions & timing -->
		<div class="flex min-w-0 items-center justify-center gap-1.5">
			{#if studio.rendering}
				<span class="loading loading-xs shrink-0 loading-spinner text-primary-text"></span>
				<span class="font-mono text-2xs whitespace-nowrap opacity-85">
					Building… ({(elapsedMs / 1000).toFixed(1)}s)
				</span>
				<button
					type="button"
					class="tone-text--error btn h-6 min-h-0 shrink-0 btn-ghost px-1.5 btn-xs"
					onclick={() => void studio.cancelActiveBuild()}
				>
					Cancel
				</button>
			{:else if studio.modelFailure}
				<button
					type="button"
					class="tone-text--error btn h-6 min-h-0 shrink-0 gap-1 btn-ghost px-1.5 font-medium opacity-(--status-bar-alert-opacity) btn-xs hover:border-transparent hover:bg-error/15 hover:opacity-100"
					aria-expanded={errorDrawerOpen}
					aria-label={`Toggle error details: ${studio.modelFailure.title}`}
					title={`${studio.modelFailure.title}: ${errorSummary}`}
					onclick={() => (errorDrawerOpen = !errorDrawerOpen)}
				>
					<LucideCircleAlert class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
					<span class="hidden text-2xs @[440px]:inline">
						{studio.modelFailure.title}
					</span>
				</button>
			{:else if studio.status.kind === 'message'}
				<span
					class="tone-text--success max-w-[min(18rem,32cqi)] truncate text-2xs font-medium select-text"
					title={studio.status.message}
				>
					{studio.status.message}
				</span>
				{#if studio.lastExportPath && studio.hasDesktop}
					<button
						type="button"
						class="btn h-6 min-h-0 shrink-0 border border-base-300 btn-ghost px-1.5 btn-xs"
						title={revealLabel}
						onclick={() => void studio.revealLastExport()}
					>
						Reveal
					</button>
					{#if !studio.lastExportIsDir}
						<button
							type="button"
							class="btn h-6 min-h-0 shrink-0 border border-base-300 btn-ghost px-1.5 btn-xs"
							onclick={() => void studio.openLastExportInSlicer()}
						>
							Open in Slicer
						</button>
					{/if}
				{/if}
			{:else if studio.status.kind === 'ok'}
				<div class="path-text hidden min-w-0 items-center gap-1.5 select-text @[460px]:flex">
					{#if studio.status.bbox}
						<span class="whitespace-nowrap" title="Bounding box (X × Y × Z mm)">
							{studio.status.bbox.dx.toFixed(2)} × {studio.status.bbox.dy.toFixed(2)} × {studio.status.bbox.dz.toFixed(
								2,
							)} mm
						</span>
						<span class="hidden shrink-0 opacity-40 @[600px]:inline" aria-hidden="true">·</span>
					{/if}
					<span
						class={studio.status.bbox
							? 'hidden shrink-0 whitespace-nowrap @[600px]:inline'
							: 'shrink-0 whitespace-nowrap'}
						title="Build + Tessellate time"
					>
						{#if studio.status.cached}
							cached
						{:else}
							{Math.round(studio.status.buildTimeMs)}ms + {Math.round(studio.status.tessellateTimeMs)}ms
						{/if}
					</span>
				</div>
				{#if warning}
					<button
						type="button"
						class="tone-text--warning btn h-6 min-h-0 shrink-0 gap-1 btn-ghost px-1.5 font-medium opacity-(--status-bar-alert-opacity) btn-xs hover:border-transparent hover:bg-warning/15 hover:opacity-100"
						aria-expanded={warningDrawerOpen}
						aria-label="Toggle preview warning details"
						title={warning}
						onclick={() => (warningDrawerOpen = !warningDrawerOpen)}
					>
						<LucideTriangleAlert class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
						<span class="hidden text-2xs @[520px]:inline">Preview warning</span>
					</button>
				{/if}
			{/if}
		</div>

		<!-- Right cluster: reference display menu, one-click slicer export & primary Export modal trigger -->
		<div class="flex items-center gap-1.5 justify-self-end">
			{#if studio.activeModelHasPreview && !hasModelError && !studio.activeLayout}
				<ReferenceMenu />
			{/if}
			{#if studio.hasDesktop}
				<button
					type="button"
					class="btn h-6 min-h-0 gap-1 border border-base-300 btn-ghost px-2 btn-xs"
					disabled={exportDisabled}
					title={slicerTitle}
					aria-label="Export to slicer"
					onclick={() => void studio.exportToSlicer()}
				>
					<LucidePrinter class="h-3.5 w-3.5" aria-hidden="true" />
					<span class="hidden @[480px]:inline">Slicer</span>
				</button>
			{/if}
			<button
				type="button"
				class="btn h-6 min-h-0 gap-1 px-2.5 btn-primary btn-xs"
				disabled={exportDisabled}
				title="Export model (Ctrl+E)"
				aria-label="Export model"
				onclick={() => (studio.exportModalOpen = true)}
			>
				<LucideDownload class="h-3.5 w-3.5" aria-hidden="true" />
				<span class="hidden @[360px]:inline">Export…</span>
			</button>
		</div>
	{/if}
</div>
