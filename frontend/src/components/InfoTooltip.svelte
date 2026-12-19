<script lang="ts">
	import type { Snippet } from 'svelte';
	import LucideInfo from '~icons/lucide/info';

	interface Props {
		text?: string;
		label?: string;
		class?: string;
		/** What to point at, in place of the info icon. */
		children?: Snippet;
		/** What the tooltip says, when that is more than text. */
		content?: Snippet;
		/** Makes the trigger a button that does this, named `actionLabel`, rather than one that toggles the tooltip. */
		onAction?: () => void;
		actionLabel?: string;
	}

	let { text = '', label = '', class: extraClass = '', children, content, onAction, actionLabel }: Props = $props();

	const tooltipId = $props.id();

	let triggerEl: HTMLButtonElement | undefined = $state();
	let tooltipEl: HTMLDivElement | undefined = $state();
	let open = $state(false);
	let left = $state(0);
	let top = $state(0);
	let positioned = $state(false);

	function show() {
		open = true;
		positioned = false;
	}

	function hide() {
		open = false;
		positioned = false;
	}

	function updatePosition() {
		if (!triggerEl || !tooltipEl) return;
		const rect = triggerEl.getBoundingClientRect();
		const tipRect = tooltipEl.getBoundingClientRect();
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
		if (!open || !tooltipEl) return;
		// A popover renders in the top layer, so the tooltip stays visible above a
		// modal <dialog> (a plain z-indexed element would sit beneath it). It must
		// be shown before it can be measured.
		if (!tooltipEl.matches(':popover-open')) tooltipEl.showPopover();
		updatePosition();

		const onDismiss = () => hide();
		window.addEventListener('scroll', onDismiss, true);
		window.addEventListener('resize', onDismiss);
		return () => {
			window.removeEventListener('scroll', onDismiss, true);
			window.removeEventListener('resize', onDismiss);
		};
	});

	function handleClick(e: MouseEvent) {
		e.preventDefault();
		e.stopPropagation();
		if (onAction) {
			hide();
			onAction();
		} else if (open) {
			hide();
		} else {
			show();
		}
	}

	function handleKeydown(e: KeyboardEvent) {
		if (e.key === 'Escape' && open) {
			e.stopPropagation();
			hide();
			triggerEl?.blur();
		}
	}
</script>

<button
	bind:this={triggerEl}
	type="button"
	class={children
		? `inline-flex shrink-0 ${onAction ? 'cursor-pointer' : 'cursor-help'} items-center rounded focus-visible:outline-primary focus-visible:outline-solid ${extraClass}`
		: `inline-flex shrink-0 cursor-help items-center justify-center rounded-full p-0.5 text-base-content/45 hover:text-base-content/90 focus-visible:text-base-content focus-visible:outline-primary focus-visible:outline-solid ${extraClass}`}
	aria-label={actionLabel ?? (label ? `Description for ${label}` : 'Parameter description')}
	aria-describedby={open ? tooltipId : undefined}
	onmouseenter={show}
	onmouseleave={hide}
	onfocus={show}
	onblur={hide}
	onclick={handleClick}
	onkeydown={handleKeydown}
>
	{#if children}
		{@render children()}
	{:else}
		<LucideInfo class="h-3 w-3" aria-hidden="true" />
	{/if}
</button>

{#if open}
	<div
		bind:this={tooltipEl}
		id={tooltipId}
		popover="manual"
		role="tooltip"
		class="pointer-events-none fixed inset-auto z-[60] m-0 max-w-[260px] overflow-visible rounded-md border border-base-content/15 bg-neutral px-2.5 py-1.5 text-2xs leading-snug font-normal break-words whitespace-normal text-neutral-content shadow-lg"
		style="left: {left}px; top: {top}px; visibility: {positioned ? 'visible' : 'hidden'};"
	>
		{#if content}
			{@render content()}
		{:else}
			{text}
		{/if}
	</div>
{/if}
