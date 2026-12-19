<script lang="ts">
	import type { Snippet } from 'svelte';

	/** The box of a tooltip, above `anchor` or below it when there is no room. Render it only while it shows. */
	interface Props {
		id?: string;
		anchor: HTMLElement;
		/** Called when the page scrolls or resizes, which would leave the box behind. */
		onDismiss: () => void;
		children: Snippet;
	}

	let { id, anchor, onDismiss, children }: Props = $props();

	let tooltipEl: HTMLDivElement | undefined = $state();
	let left = $state(0);
	let top = $state(0);
	let positioned = $state(false);

	function updatePosition(tooltip: HTMLDivElement) {
		const rect = anchor.getBoundingClientRect();
		const tipRect = tooltip.getBoundingClientRect();
		const margin = 8;
		const gap = 6;

		const centeredLeft = rect.left + rect.width / 2 - tipRect.width / 2;
		left = Math.max(margin, Math.min(centeredLeft, window.innerWidth - tipRect.width - margin));

		const aboveTop = rect.top - tipRect.height - gap;
		const belowTop = rect.bottom + gap;
		if (aboveTop >= margin) {
			top = aboveTop;
		} else {
			top = Math.min(belowTop, Math.max(margin, window.innerHeight - tipRect.height - margin));
		}
		positioned = true;
	}

	$effect(() => {
		if (!tooltipEl) return;
		// A popover renders in the top layer, so the tooltip stays visible above a
		// modal <dialog> (a plain z-indexed element would sit beneath it). It must
		// be shown before it can be measured.
		if (!tooltipEl.matches(':popover-open')) tooltipEl.showPopover();
		updatePosition(tooltipEl);

		const dismiss = () => onDismiss();
		window.addEventListener('scroll', dismiss, true);
		window.addEventListener('resize', dismiss);
		return () => {
			window.removeEventListener('scroll', dismiss, true);
			window.removeEventListener('resize', dismiss);
		};
	});
</script>

<div
	bind:this={tooltipEl}
	{id}
	popover="manual"
	role="tooltip"
	class="pointer-events-none fixed inset-auto z-[60] m-0 max-w-[260px] overflow-visible rounded-md border border-base-content/15 bg-neutral px-2.5 py-1.5 text-2xs leading-snug font-normal break-words whitespace-normal text-neutral-content shadow-lg"
	style="left: {left}px; top: {top}px; visibility: {positioned ? 'visible' : 'hidden'};"
>
	{@render children()}
</div>
