<script lang="ts">
	import { formatOpacityRange } from '../lib/referenceDisplay';
	import { studio } from '../lib/studioState.svelte';
	import LucideChevronUp from '~icons/lucide/chevron-up';
	import LucideEye from '~icons/lucide/eye';
	import LucideEyeOff from '~icons/lucide/eye-off';

	/** The 3D view's switch and menu for how the model's reference geometry is drawn: whether, and how solid. */
	let open = $state(false);
	let menuEl: HTMLDivElement | undefined = $state();
	let toggleLabel = $derived(studio.showReference ? 'Hide reference geometry' : 'Show reference geometry');

	$effect(() => {
		if (!open) return;
		const onPointerDown = (e: PointerEvent) => {
			if (e.target instanceof Node && !menuEl?.contains(e.target)) open = false;
		};
		const onKeyDown = (e: KeyboardEvent) => {
			if (e.key !== 'Escape') return;
			open = false;
			e.preventDefault();
		};
		window.addEventListener('pointerdown', onPointerDown);
		// Before the 3D view, which clears its selection with the same key.
		window.addEventListener('keydown', onKeyDown, true);
		return () => {
			window.removeEventListener('pointerdown', onPointerDown);
			window.removeEventListener('keydown', onKeyDown, true);
		};
	});
</script>

{#snippet opacitySlider(
	id: string,
	label: string,
	value: number,
	valueText: string,
	onChange: (value: number) => void,
	color?: string,
)}
	<div class="space-y-1 {studio.showReference ? '' : 'opacity-45'}">
		<div class="flex items-center justify-between gap-2">
			<label for={id} class="flex min-w-0 items-center gap-1.5 text-xs">
				{#if color}
					<span
						class="h-2.5 w-2.5 shrink-0 rounded-full border border-(--field-border-color)"
						style:background-color={color}
						aria-hidden="true"
					></span>
				{/if}
				<span class="truncate" title={label}>{label}</span>
			</label>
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
	<div class="viewport-overlay" role="group" aria-label="Reference geometry">
		<button
			type="button"
			class="viewport-overlay__button reference-menu__button"
			aria-pressed={studio.showReference}
			aria-label={toggleLabel}
			title={toggleLabel}
			onclick={() => studio.toggleShowReference()}
		>
			{#if studio.showReference}
				<LucideEye class="h-3.5 w-3.5" aria-hidden="true" />
			{:else}
				<LucideEyeOff class="h-3.5 w-3.5" aria-hidden="true" />
			{/if}
		</button>
		<button
			type="button"
			class="viewport-overlay__button reference-menu__button"
			aria-haspopup="dialog"
			aria-expanded={open}
			aria-label="Reference display options"
			title="Reference geometry display options"
			onclick={() => (open = !open)}
		>
			<span class="hidden @[560px]:inline">Reference</span>
			<LucideChevronUp
				class="h-3 w-3 opacity-60 transition-transform {open ? 'rotate-180' : ''}"
				aria-hidden="true"
			/>
		</button>
	</div>

	{#if open}
		<div
			class="absolute right-0 bottom-full z-30 mb-2 {studio.referenceParts.length > 1
				? 'w-64'
				: 'w-56'} space-y-2.5 rounded-box border border-(--dropdown-border-color) bg-base-100 p-3 shadow-(--dropdown-shadow)"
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

			{#if studio.referenceParts.length > 1}
				<div class="space-y-2 border-t border-base-300 pt-2.5" role="group" aria-label="Parts">
					<span class="hint font-semibold">Parts</span>
					<div class="max-h-44 space-y-2 overflow-y-auto pr-1">
						{#each studio.referenceParts as part, index (part.id)}
							{@const opacity = studio.effectiveReferenceOpacities[part.id]}
							{@render opacitySlider(
								`reference-part-opacity-${index}`,
								part.name,
								opacity,
								`${Math.round(opacity * 100)}%`,
								(value) => studio.setReferencePartOpacity(part.id, value),
								part.color,
							)}
						{/each}
					</div>
				</div>
			{/if}
		</div>
	{/if}
</div>
