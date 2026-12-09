<script lang="ts">
	import { onMount } from 'svelte';
	import type { CadViewportController } from '../lib/cadViewer';
	import { studio } from '../lib/studioState.svelte';
	import BrandLogo from './BrandLogo.svelte';
	import ViewportStatusBar from './ViewportStatusBar.svelte';

	let containerEl: HTMLDivElement | undefined = $state();
	let viewportLoading = $state(true);
	let contextLost = $state(false);
	let activeController: CadViewportController | null = null;
	let cancelled = false;

	const hasRenderError = $derived(studio.status.kind === 'error' || studio.activeModelBroken);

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
	<div class="relative min-h-0 min-w-0 flex-1 p-2">
		<div id="cad-viewer-root" bind:this={containerEl}></div>

		{#if contextLost}
			<div
				class="absolute inset-0 z-20 flex items-center justify-center bg-base-100/90 p-4 backdrop-blur-xs"
				role="alert"
			>
				<div class="card max-w-sm space-y-3 border border-error/40 bg-base-200 p-4 text-center shadow-lg">
					<div class="text-sm font-semibold text-error">3D Viewport Context Lost</div>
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
					<span class="loading loading-xs loading-spinner text-primary"></span>
					<span>Initializing 3D Viewport…</span>
				</div>
			</div>
		{:else if !studio.hasMesh}
			<div class="pointer-events-none absolute inset-0 flex items-center justify-center p-4">
				{#if hasRenderError}
					<div class="max-w-sm space-y-1.5 text-center">
						<div
							class="inline-flex items-center justify-center gap-1.5 text-lg font-semibold text-error/85"
						>
							<svg
								xmlns="http://www.w3.org/2000/svg"
								class="h-5 w-5 shrink-0"
								viewBox="0 0 24 24"
								fill="none"
								stroke="currentColor"
								stroke-width="2"
								stroke-linecap="round"
								stroke-linejoin="round"
								aria-hidden="true"
							>
								<circle cx="12" cy="12" r="10" />
								<line x1="12" x2="12" y1="8" y2="12" />
								<line x1="12" x2="12.01" y1="16" y2="16" />
							</svg>
							<span>Failed to render 3D model</span>
						</div>
						<div class="text-xs opacity-60">
							Inspect the build error below or adjust parameters to rebuild
						</div>
					</div>
				{:else if !studio.hasLibraries}
					<div class="pointer-events-auto max-w-md space-y-5 text-center">
						<div class="space-y-3">
							<BrandLogo variant="wordmark" class="mx-auto" />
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
						<div class="text-sm font-semibold opacity-80">Parameter Specification</div>
						<div class="text-xs leading-relaxed opacity-60">
							This specification defines shared parameters and presets only (no 3D geometry). Edit presets
							in the panel or open a model that uses this spec.
						</div>
					</div>
				{:else}
					<div class="space-y-3 text-center">
						<BrandLogo variant="wordmark" class="mx-auto opacity-85" />
						<div class="text-xs opacity-60">Select a model from the sidebar to render</div>
					</div>
				{/if}
			</div>
		{/if}
	</div>

	<ViewportStatusBar />
</main>
