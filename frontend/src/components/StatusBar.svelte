<script lang="ts">
	import { formatMs, totalMs } from '../lib/buildTimings';
	import { PANE_IDS } from '../lib/layout';
	import { pathBasename, revealActionLabel } from '../lib/paths';
	import { statusBarSummary } from '../lib/sourceControl';
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import { statusDrawer } from '../lib/statusDrawer.svelte';
	import { studio } from '../lib/studioState.svelte';
	import { shouldShowWindowResizeHandles } from '../lib/windowResize';
	import LucideCircleAlert from '~icons/lucide/circle-alert';
	import LucideCode from '~icons/lucide/code';
	import LucideDownload from '~icons/lucide/download';
	import LucideExternalLink from '~icons/lucide/external-link';
	import LucideFolder from '~icons/lucide/folder';
	import LucideGitBranch from '~icons/lucide/git-branch';
	import LucideRotateCw from '~icons/lucide/rotate-cw';
	import LucideTimer from '~icons/lucide/timer';
	import LucideTriangleAlert from '~icons/lucide/triangle-alert';
	import IconButton from './IconButton.svelte';
	import XIcon from './XIcon.svelte';

	/** The bar along the bottom of the window: the open file, how its last build went, and exporting it. */

	let elapsedMs = $state(0);

	let isBusy = $derived(studio.rendering || studio.exporting || studio.modelLoading);
	let hasModelError = $derived(studio.activeModelBroken);
	let hasResizeGrip = $derived(shouldShowWindowResizeHandles(studio.hasDesktop, studio.os, studio.windowMaximized));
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

	let activeLibraryId = $derived(studio.activeModel?.library_id ?? '');
	let git = $derived(
		studio.hasDesktop && PANE_IDS.includes('git')
			? statusBarSummary(sourceControl.overviewByLibrary[activeLibraryId])
			: null,
	);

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
</script>

{#snippet buildDetailsButton(text: string, className: string, showTimer = false)}
	<button
		type="button"
		class="btn h-6 min-h-0 shrink-0 gap-1 btn-ghost px-1.5 font-normal whitespace-nowrap btn-xs {className}"
		aria-expanded={statusDrawer.buildOpen}
		aria-label="Toggle build details"
		title="Build details"
		onclick={() => (statusDrawer.buildOpen = !statusDrawer.buildOpen)}
	>
		{#if showTimer}
			<!-- LucideTimer's dial is centered low (cy=14) and monospace digits sit above the line-box center. -->
			<LucideTimer class="h-3.5 w-3.5 shrink-0 -translate-y-0.5" aria-hidden="true" />
		{/if}
		<span class="leading-none">{text}</span>
	</button>
{/snippet}

<div
	class="status-bar @container grid shrink-0 grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-3 py-0.5 text-xs"
	class:status-bar--resize-grip={hasResizeGrip}
>
	<!-- Left cluster: active file and quick actions -->
	<div class="flex min-w-0 items-center gap-1.5">
		{#if studio.activeModel}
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
					onclick={() => void studio.rebuild()}
				>
					<LucideRotateCw class="h-3.5 w-3.5" aria-hidden="true" />
				</button>
			{/if}
			<IconButton
				label="Close Model"
				class="opacity-75 hover:text-error hover:opacity-100"
				disabled={studio.exporting || studio.modelLoading}
				onclick={() => void studio.closeActiveModel()}
			>
				<XIcon />
			</IconButton>
			{#if git}
				<button
					type="button"
					class="status-bar__git btn h-6 min-h-0 min-w-0 gap-1 btn-ghost px-1.5 btn-xs"
					title={git.title}
					aria-label={git.title}
					onclick={() => sourceControl.openSourceControlForLibrary(activeLibraryId)}
				>
					<LucideGitBranch class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
					<span class="max-w-[8rem] truncate">{git.branch}</span>
					{#if git.problem}
						<LucideTriangleAlert class="tone-text--warning h-3 w-3 shrink-0" aria-hidden="true" />
					{/if}
					{#if git.changed > 0}
						<span class="tone-text--warning shrink-0">•&nbsp;{git.changed}</span>
					{/if}
					{#if git.ahead > 0}
						<span class="shrink-0">↑{git.ahead}</span>
					{/if}
					{#if git.behind > 0}
						<span class="shrink-0">↓{git.behind}</span>
					{/if}
				</button>
			{/if}
		{/if}
	</div>

	<!-- Center cluster: window-centered build status, progress, or dimensions & timing -->
	<div class="flex min-w-0 items-center justify-center gap-1.5">
		{#if studio.refactorLabel}
			<span class="loading loading-xs shrink-0 loading-spinner text-primary-text"></span>
			<span class="font-mono text-2xs whitespace-nowrap opacity-85">{studio.refactorLabel}</span>
		{:else if !studio.activeModel}
			<span class="text-2xs opacity-50">No model selected</span>
		{:else if studio.rendering}
			<span class="loading loading-xs shrink-0 loading-spinner text-primary-text"></span>
			{@render buildDetailsButton(
				`${studio.buildingReference ? 'Building reference' : 'Building'}… (${(elapsedMs / 1000).toFixed(1)}s)`,
				'font-mono text-2xs opacity-85',
			)}
			<button
				type="button"
				class="tone-text--error btn h-6 min-h-0 shrink-0 btn-ghost px-1.5 btn-xs"
				onclick={() => void studio.cancelActiveBuild()}
			>
				Cancel
			</button>
		{:else if studio.exporting}
			<span class="loading loading-xs shrink-0 loading-spinner text-primary-text"></span>
			<span class="font-mono text-2xs whitespace-nowrap opacity-85">Exporting…</span>
		{:else if studio.modelFailure}
			<button
				type="button"
				class="tone-text--error btn h-6 min-h-0 shrink-0 gap-1 btn-ghost px-1.5 font-medium opacity-(--status-bar-alert-opacity) btn-xs hover:border-transparent hover:bg-error/15 hover:opacity-100"
				aria-expanded={statusDrawer.errorOpen}
				aria-label={`Toggle error details: ${studio.modelFailure.title}`}
				title={`${studio.modelFailure.title}: ${errorSummary}`}
				onclick={() => (statusDrawer.errorOpen = !statusDrawer.errorOpen)}
			>
				<LucideCircleAlert class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
				<span class="hidden text-2xs @[440px]:inline">
					{studio.modelFailure.title}
				</span>
			</button>
		{:else if studio.status.kind === 'cancelled'}
			{@render buildDetailsButton('Build cancelled', 'text-2xs')}
		{:else if studio.status.kind === 'message'}
			<span
				class="tone-text--success max-w-full truncate text-2xs font-medium select-text"
				title={studio.status.message}
			>
				{studio.status.message}
			</span>
		{:else if studio.status.kind === 'ok'}
			<div class="hidden min-w-0 items-center gap-1.5 select-text @[460px]:flex">
				{#if studio.status.bbox}
					<span class="path-text whitespace-nowrap" title="Bounding box (X × Y × Z mm)">
						{studio.status.bbox.dx.toFixed(2)} × {studio.status.bbox.dy.toFixed(2)} × {studio.status.bbox.dz.toFixed(
							2,
						)} mm
					</span>
					<span class="path-text hidden shrink-0 opacity-40 @[600px]:inline" aria-hidden="true">·</span>
				{/if}
				{@render buildDetailsButton(
					studio.status.cached ? 'cached' : formatMs(totalMs(studio.status.timings)),
					`font-mono text-2xs opacity-75 hover:opacity-100 ${studio.status.bbox ? 'hidden @[600px]:inline-flex' : ''}`,
					true,
				)}
			</div>
			{#if statusDrawer.warning}
				<button
					type="button"
					class="tone-text--warning btn h-6 min-h-0 shrink-0 gap-1 btn-ghost px-1.5 font-medium opacity-(--status-bar-alert-opacity) btn-xs hover:border-transparent hover:bg-warning/15 hover:opacity-100"
					aria-expanded={statusDrawer.warningOpen}
					aria-label="Toggle preview warning details"
					title={statusDrawer.warning}
					onclick={() => (statusDrawer.warningOpen = !statusDrawer.warningOpen)}
				>
					<LucideTriangleAlert class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
					<span class="hidden text-2xs @[520px]:inline">Preview warning</span>
				</button>
			{/if}
		{/if}
	</div>

	<!-- Right cluster: one-click slicer export & primary Export modal trigger -->
	<div class="flex items-center gap-1.5 justify-self-end">
		{#if studio.activeModel}
			{#if studio.hasDesktop}
				<button
					type="button"
					class="btn h-6 min-h-0 gap-1 border border-(--field-border-color) btn-ghost px-2 btn-xs"
					disabled={!studio.canExport}
					title="Open in slicer"
					aria-label="Open in slicer"
					onclick={() => void studio.exportToSlicer()}
				>
					<LucideExternalLink class="h-3.5 w-3.5" aria-hidden="true" />
					<span class="hidden @[480px]:inline">Slicer</span>
				</button>
			{/if}
			<button
				type="button"
				class="btn h-6 min-h-0 gap-1 px-2.5 btn-primary btn-xs"
				disabled={!studio.canExport}
				title="Export model (Ctrl+E)"
				aria-label="Export model"
				onclick={() => (studio.exportModalOpen = true)}
			>
				<LucideDownload class="h-3.5 w-3.5" aria-hidden="true" />
				<span class="hidden @[360px]:inline">Export</span>
			</button>
		{/if}
	</div>
</div>
