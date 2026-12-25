<script lang="ts">
	import { formatOpacityRange } from '../lib/referenceDisplay';
	import { studio } from '../lib/studioState.svelte';
	import LucideChevronUp from '~icons/lucide/chevron-up';
	import LucideEye from '~icons/lucide/eye';
	import LucideEyeOff from '~icons/lucide/eye-off';

	/** The status bar's menu for how the model's reference geometry is drawn: whether, and how solid. */
	let open = $state(false);
	let menuEl: HTMLDivElement | undefined = $state();

	$effect(() => {
		if (!open) return;
		const onPointerDown = (e: PointerEvent) => {
			if (e.target instanceof Node && !menuEl?.contains(e.target)) open = false;
		};
		const onKeyDown = (e: KeyboardEvent) => {
			if (e.key === 'Escape') open = false;
		};
		window.addEventListener('pointerdown', onPointerDown);
		window.addEventListener('keydown', onKeyDown);
		return () => {
			window.removeEventListener('pointerdown', onPointerDown);
			window.removeEventListener('keydown', onKeyDown);
		};
	});
</script>

{#snippet opacitySlider(id: string, label: string, value: number, valueText: string, onChange: (value: number) => void)}
	<div class="space-y-1 {studio.showReference ? '' : 'opacity-45'}">
		<div class="flex items-center justify-between gap-2">
			<label for={id} class="text-xs">{label}</label>
			<span class="path-text tabular-nums">
				{valueText}
			</span>
		</div>
		<input
			{id}
			type="range"
			class="range w-full range-primary range-xs"
			min="0.05"
			max="1"
			step="0.05"
			{value}
			disabled={!studio.showReference}
			oninput={(e) => onChange(Number(e.currentTarget.value))}
		/>
	</div>
{/snippet}

<div class="relative" bind:this={menuEl}>
	<button
		type="button"
		class="btn h-6 min-h-0 gap-1 px-2 btn-xs {studio.showReference
			? 'border border-base-300 btn-ghost'
			: 'btn-ghost opacity-60'}"
		aria-haspopup="true"
		aria-expanded={open}
		title="Reference geometry display options"
		onclick={() => (open = !open)}
	>
		{#if studio.showReference}
			<LucideEye class="h-3.5 w-3.5" aria-hidden="true" />
		{:else}
			<LucideEyeOff class="h-3.5 w-3.5" aria-hidden="true" />
		{/if}
		<span class="hidden @[360px]:inline">Reference</span>
		<LucideChevronUp
			class="h-3 w-3 opacity-60 transition-transform {open ? 'rotate-180' : ''}"
			aria-hidden="true"
		/>
	</button>

	{#if open}
		<div
			class="absolute right-0 bottom-full z-30 mb-2 w-56 space-y-2.5 rounded-box border border-(--dropdown-border-color) bg-base-100 p-3 shadow-(--dropdown-shadow)"
			role="dialog"
			aria-label="Reference geometry options"
		>
			<div class="flex items-center justify-between gap-2">
				<span class="hint font-semibold">Reference Geometry</span>
				{#if studio.referenceDisplayCustomized}
					<button
						type="button"
						class="link text-3xs link-hover opacity-65 hover:opacity-100"
						onclick={() => studio.resetReferenceDisplay()}
					>
						Reset
					</button>
				{/if}
			</div>

			<label class="flex cursor-pointer items-center justify-between gap-2 select-none">
				<span class="text-xs">Visible</span>
				<input
					type="checkbox"
					class="toggle toggle-primary toggle-xs"
					checked={studio.showReference}
					onchange={() => studio.toggleShowReference()}
				/>
			</label>

			{@render opacitySlider(
				'reference-opacity-range',
				'Opacity',
				studio.referenceOpacity.max,
				formatOpacityRange(studio.referenceOpacity),
				(value) => studio.setReferenceOpacity(value),
			)}

			<label
				class="flex items-center justify-between gap-2 select-none {studio.showReference
					? 'cursor-pointer'
					: 'cursor-not-allowed opacity-45'}"
			>
				<span class="text-xs">Show edges</span>
				<input
					type="checkbox"
					class="toggle toggle-primary toggle-xs"
					checked={studio.showReferenceEdges}
					disabled={!studio.showReference}
					onchange={() => studio.toggleShowReferenceEdges()}
				/>
			</label>

			{#if studio.showReferenceEdges}
				{@render opacitySlider(
					'reference-edge-opacity-range',
					'Edge opacity',
					studio.referenceEdgeOpacity,
					`${Math.round(studio.referenceEdgeOpacity * 100)}%`,
					(value) => studio.setReferenceEdgeOpacity(value),
				)}
			{/if}
		</div>
	{/if}
</div>
