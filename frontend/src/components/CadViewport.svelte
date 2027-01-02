<script lang="ts">
	import { onMount } from 'svelte';
	import type { CadViewportController } from '../lib/cadViewer';
	import { Copier } from '../lib/copier.svelte';
	import { missingSdkName } from '../lib/modelFailure';
	import { statusDrawer } from '../lib/statusDrawer.svelte';
	import { studio } from '../lib/studioState.svelte';
	import BrandLogo from './BrandLogo.svelte';
	import BuildDetails from './BuildDetails.svelte';
	import MissingSdkNameNotice from './MissingSdkNameNotice.svelte';
	import StatusDrawer from './StatusDrawer.svelte';
	import ViewportBottomBar from './ViewportBottomBar.svelte';
	import LucideCircleAlert from '~icons/lucide/circle-alert';

	let containerEl: HTMLDivElement | undefined = $state();
	let viewportLoading = $state(true);
	let contextLost = $state(false);
	let activeController: CadViewportController | null = null;
	let cancelled = false;
	/** A slidercad name the failed model imports that this SliderCAD's SDK does not have. */
	let missingSdk = $derived(studio.modelFailure ? missingSdkName(studio.modelFailure) : null);

	const errorCopier = new Copier();
	const warningCopier = new Copier();
	const outputCopier = new Copier();

	// A new failure opens its details; one that is fixed takes them away.
	let failureKey = $derived.by(() => {
		const failure = studio.modelFailure;
		return failure ? `${failure.stage}\n${failure.message}\n${failure.traceback}` : '';
	});
	$effect(() => {
		statusDrawer.errorOpen = failureKey !== '';
		errorCopier.reset();
	});

	let warningKey = $derived(`${statusDrawer.warning}\n${statusDrawer.warningTraceback}`);
	$effect(() => {
		void warningKey;
		warningCopier.reset();
	});
	$effect(() => {
		if (!statusDrawer.warning) statusDrawer.warningOpen = false;
	});

	// What a build prints is only asked for while it can be seen. Cancelling brings it along.
	$effect(() => (statusDrawer.buildOpen ? studio.followOutput() : undefined));

	async function mountController() {
		if (!containerEl) return;
		viewportLoading = true;
		try {
			const { CadViewportController: Controller } = await import('../lib/cadViewer');
			if (cancelled || !containerEl) return;
			activeController = new Controller(containerEl, studio.theme, {
				onContextLost: () => {
					contextLost = true;
				},
				onContextRestored: () => {
					contextLost = false;
					if (studio.activeModelId) {
						void studio.triggerRender(false, true);
					}
				},
				onSelectionChange: (picked) => {
					void studio.selectViewportElement(picked);
				},
			});
			studio.attachViewport(activeController);
		} finally {
			if (!cancelled) {
				viewportLoading = false;
			}
		}
	}

	async function handleReloadViewport() {
		contextLost = false;
		studio.attachViewport(null);
		activeController?.dispose();
		activeController = null;
		await mountController();
		if (studio.activeModelId) {
			void studio.triggerRender(false, true);
		}
	}

	onMount(() => {
		cancelled = false;
		void mountController();
		return () => {
			cancelled = true;
			studio.attachViewport(null);
			activeController?.dispose();
			activeController = null;
		};
	});
</script>

<main class="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-base-100">
	<div class="viewport-stage relative min-h-0 min-w-0 flex-1">
		<div
			id="cad-viewer-root"
			class:opacity-0={!studio.hasMesh}
			class:pointer-events-none={!studio.hasMesh}
			aria-hidden={!studio.hasMesh || undefined}
			inert={!studio.hasMesh}
			bind:this={containerEl}
		></div>

		{#if contextLost}
			<div
				class="absolute inset-0 z-20 flex items-center justify-center bg-base-100/90 p-4 backdrop-blur-xs"
				role="alert"
			>
				<div class="card max-w-sm space-y-3 border border-error/40 bg-base-200 p-4 text-center shadow-lg">
					<div class="tone-text--error text-sm font-semibold">3D Viewport Context Lost</div>
					<p class="text-xs opacity-75">
						The WebGL graphics context was interrupted by the system or GPU driver.
					</p>
					<div>
						<button
							type="button"
							class="btn btn-primary btn-xs"
							onclick={() => void handleReloadViewport()}
						>
							Reload Viewport
						</button>
					</div>
				</div>
			</div>
		{:else if viewportLoading}
			<div class="pointer-events-none absolute inset-0 flex items-center justify-center">
				<div class="flex items-center gap-2 text-xs opacity-60">
					<span class="loading loading-xs loading-spinner text-primary-text"></span>
					<span>Initializing 3D Viewport…</span>
				</div>
			</div>
		{:else if !studio.hasMesh}
			<div class="pointer-events-none absolute inset-0 flex items-center justify-center p-4">
				{#if studio.modelFailure && studio.modelFailure.stage !== 'action'}
					<div class="max-w-sm space-y-1.5 text-center">
						<div
							class="tone-text--error inline-flex items-center justify-center gap-1.5 text-lg font-semibold opacity-85"
						>
							<LucideCircleAlert class="h-5 w-5 shrink-0" aria-hidden="true" />
							<span>{studio.modelFailure.title}</span>
						</div>
						{#if missingSdk}
							<MissingSdkNameNotice name={missingSdk} />
						{:else}
							<div class="hint">{studio.modelFailure.summary ?? 'See the error details below'}</div>
						{/if}
					</div>
				{:else if !studio.hasLibraries}
					<div class="pointer-events-auto max-w-md space-y-5 text-center">
						<div class="space-y-3">
							<BrandLogo class="mx-auto" />
							<p class="text-sm leading-relaxed opacity-75">
								Connect a build123d model library or start with the built-in demo to explore interactive
								parameters and 3D previews.
							</p>
						</div>
						<div>
							<button
								type="button"
								class="btn btn-primary btn-sm"
								onclick={() => studio.openOnboarding()}
							>
								Run Setup Wizard
							</button>
						</div>
					</div>
				{:else if studio.activeModel && !studio.activeModelRenderable}
					<div class="max-w-sm space-y-2 text-center">
						<div class="text-sm font-semibold opacity-80">Spec</div>
						<div class="text-xs leading-relaxed opacity-60">
							A spec is a catalog of values with no geometry. Add or change presets in the panel, or open
							a model or component that uses it to see them applied.
						</div>
					</div>
				{:else}
					<div class="space-y-3 text-center">
						<BrandLogo class="mx-auto opacity-85" />
						<div class="text-xs opacity-60">Select a model from the sidebar to render</div>
					</div>
				{/if}
			</div>
		{/if}

		{#if studio.modelFailure && statusDrawer.errorOpen}
			<StatusDrawer
				variant="error"
				title={studio.modelFailure.title}
				summary={studio.modelFailure.summary}
				message={studio.modelFailure.message}
				traceback={studio.modelFailure.traceback}
				output={statusDrawer.errorOutput}
				bind:outputOpen={statusDrawer.outputOpen}
				copier={errorCopier}
				onDismiss={() => (statusDrawer.errorOpen = false)}
			/>
		{/if}

		{#if statusDrawer.warning && statusDrawer.warningOpen}
			<StatusDrawer
				variant="warning"
				title="Preview Warning"
				message={statusDrawer.warning}
				traceback={statusDrawer.warningTraceback}
				copier={warningCopier}
				onDismiss={() => (statusDrawer.warningOpen = false)}
			/>
		{/if}

		{#if statusDrawer.build && statusDrawer.buildOpen}
			{@const { title, output, timings, hint } = statusDrawer.build}
			<StatusDrawer
				variant="info"
				{title}
				{output}
				bind:outputOpen={statusDrawer.outputOpen}
				copier={outputCopier}
				onDismiss={() => (statusDrawer.buildOpen = false)}
			>
				{#if timings}
					<BuildDetails {timings} />
				{:else if !output}
					<p class="hint">{hint}</p>
				{/if}
			</StatusDrawer>
		{/if}

		<!-- After the details, so that what opens from it is over them. -->
		<ViewportBottomBar />
	</div>
</main>
