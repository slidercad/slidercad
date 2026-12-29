<script lang="ts">
	import XIcon from './XIcon.svelte';
	import { onMount, tick, type Component, type Snippet } from 'svelte';
	import {
		clampOffset,
		clampSize,
		sizeStorageKey,
		loadSize,
		saveSize,
		type Offset,
		type Size,
	} from '../lib/dialogLayout';
	import IconButton from './IconButton.svelte';

	interface Props {
		open?: boolean;
		title: string;
		subtitle?: string;
		subtitleIcon?: Component<{ class?: string; 'aria-hidden'?: boolean | 'true' | 'false' }>;
		subtitleMono?: string;
		subtitleMonoIcon?: Component<{ class?: string; 'aria-hidden'?: boolean | 'true' | 'false' }>;
		subtitleMonoIconClass?: string;
		busy?: boolean;
		/** Tailwind width class for the default (not yet resized) panel. */
		width?: string;
		draggable?: boolean;
		resizable?: boolean;
		/** Names the localStorage entry that remembers position and size. */
		storageKey?: string;
		/**
		 * The user asked to close (close button, Escape, press outside). The parent
		 * decides what that means, including refusing while `busy`. `oncancel`, when
		 * given, takes Escape and the press outside instead.
		 */
		onclose: () => void;
		oncancel?: (e: Event) => void;
		onkeydown?: (e: KeyboardEvent) => void;
		/** Fixed strip between the header and the scrolling body (tabs, steps). */
		nav?: Snippet;
		children: Snippet;
		footer?: Snippet;
	}

	let {
		open = $bindable(false),
		title,
		subtitle = '',
		subtitleIcon,
		subtitleMono = '',
		subtitleMonoIcon,
		subtitleMonoIconClass = '',
		busy = false,
		width = 'w-[39rem]',
		draggable = false,
		resizable = true,
		storageKey = '',
		onclose,
		oncancel,
		onkeydown,
		nav,
		children,
		footer,
	}: Props = $props();

	const titleId = $props.id();

	const MIN_PANEL: Size = { w: 448, h: 192 };

	let dialogEl: HTMLDialogElement | undefined = $state();
	let panelEl: HTMLDivElement | undefined = $state();
	let headerEl: HTMLDivElement | undefined = $state();
	let bodyEl: HTMLDivElement | undefined = $state();

	let offset = $state<Offset>({ x: 0, y: 0 });
	let pressedOutside = false;
	let wasOpen = false;
	let sizeLoaded = false;

	let drag: { pointerId: number; startX: number; startY: number; origin: Offset } | null = null;
	let persistTimer: ReturnType<typeof setTimeout> | undefined;

	// ResizeObserver bookkeeping: telling a user resize (which rewrites the inline
	// size) from content-driven size changes.
	let lastInlineW = '';
	let lastInlineH = '';
	let lastW = 0;
	let lastH = 0;
	let fitWidth = 0;
	let fitFrame: number | undefined;

	let hasInteractiveLayout = $derived(draggable || resizable);
	let canPersistSize = $derived(resizable && storageKey !== '');

	function viewport() {
		return { width: window.innerWidth, height: window.innerHeight };
	}

	function dialogSize(): Size {
		const r = dialogEl?.getBoundingClientRect();
		return { w: r?.width ?? 0, h: r?.height ?? 0 };
	}

	function inlinePx(value: string): number | null {
		const n = Number.parseFloat(value);
		return value.endsWith('px') && Number.isFinite(n) ? n : null;
	}

	function persist() {
		if (!canPersistSize || !panelEl) return;
		saveSize(sizeStorageKey(storageKey), {
			w: inlinePx(panelEl.style.width),
			h: inlinePx(panelEl.style.height),
		});
	}

	function schedulePersist() {
		if (persistTimer !== undefined) clearTimeout(persistTimer);
		persistTimer = setTimeout(() => {
			persistTimer = undefined;
			persist();
		}, 200);
	}

	function setInlineSize(w: number | null, h: number | null) {
		if (!panelEl) return;
		panelEl.style.width = w === null ? '' : `${w}px`;
		panelEl.style.height = h === null ? '' : `${h}px`;
		lastInlineW = panelEl.style.width;
		lastInlineH = panelEl.style.height;
	}

	function reclamp() {
		if (!dialogEl?.open) return;
		const size = dialogSize();
		if (size.w === 0) return;
		offset = clampOffset(offset, size, viewport());
	}

	/**
	 * A modal always opens centred on the window: a drag is an in-the-moment
	 * adjustment, not a preference, and a position saved on another monitor only
	 * ever reopens somewhere strange. The size is remembered, since how much of a
	 * dialog you want to see does carry over.
	 */
	async function applyLayoutOnOpen() {
		if (!hasInteractiveLayout) return;
		offset = { x: 0, y: 0 };
		if (!canPersistSize) {
			setInlineSize(null, null);
		} else if (!sizeLoaded) {
			sizeLoaded = true;
			const stored = loadSize(sizeStorageKey(storageKey));
			if (stored && stored.w !== null && stored.h !== null) {
				const fitted = clampSize({ w: stored.w, h: stored.h }, viewport(), MIN_PANEL);
				setInlineSize(fitted.w, fitted.h);
			}
		}
		await tick();
		fitWidth = bodyEl?.offsetWidth ?? 0;
		const size = dialogSize();
		if (size.w === 0) return;
		offset = clampOffset(offset, size, viewport());
	}

	function fitHeightToContent() {
		if (!dialogEl?.open || !bodyEl || !panelEl || inlinePx(panelEl.style.height) === null) return;
		const w = bodyEl.offsetWidth;
		if (fitWidth > 0 && w !== fitWidth) {
			fitWidth = w;
			return;
		}
		fitWidth = w;
		const overflow = bodyEl.scrollHeight - bodyEl.clientHeight;
		if (overflow <= 0) return;
		const maxH = Math.max(MIN_PANEL.h, viewport().height - 32);
		const currentH = panelEl.getBoundingClientRect().height;
		const nextH = Math.min(maxH, Math.ceil(currentH + overflow));
		if (nextH <= Math.ceil(currentH)) return;
		setInlineSize(inlinePx(panelEl.style.width), nextH);
		reclamp();
	}

	function scheduleFitHeight() {
		if (fitFrame !== undefined) cancelAnimationFrame(fitFrame);
		fitFrame = requestAnimationFrame(() => {
			fitFrame = undefined;
			fitHeightToContent();
		});
	}

	function resetLayout() {
		if (persistTimer !== undefined) {
			clearTimeout(persistTimer);
			persistTimer = undefined;
		}
		offset = { x: 0, y: 0 };
		setInlineSize(null, null);
		persist();
	}

	$effect(() => {
		const el = dialogEl;
		if (!el) return;
		if (open && !wasOpen) {
			wasOpen = true;
			if (!el.open) el.showModal();
			if (panelEl && !panelEl.contains(document.activeElement)) {
				panelEl.focus({ preventScroll: true });
			}
			void applyLayoutOnOpen();
		} else if (!open && wasOpen) {
			wasOpen = false;
			if (el.open) el.close();
		}
	});

	onMount(() => {
		if (!resizable || !panelEl) return;
		const panel = panelEl;
		const ro = new ResizeObserver(() => {
			if (!dialogEl?.open) return;
			const r = panel.getBoundingClientRect();
			const iw = panel.style.width;
			const ih = panel.style.height;
			const userResized = iw !== lastInlineW || ih !== lastInlineH;
			lastInlineW = iw;
			lastInlineH = ih;
			if (userResized && lastW > 0 && lastH > 0) {
				fitWidth = bodyEl?.offsetWidth ?? 0;
				// The dialog is centred, so growing it moves the grip at half speed.
				// Shift it so the top-left corner stays put and the grip tracks the pointer.
				offset = clampOffset(
					{ x: offset.x + (r.width - lastW) / 2, y: offset.y + (r.height - lastH) / 2 },
					{ w: r.width, h: r.height },
					viewport(),
				);
				schedulePersist();
			}
			lastW = r.width;
			lastH = r.height;
		});
		ro.observe(panel);

		// A remembered height is how much of the dialog the user wants to see, not a
		// cap: when content appears (a form, a warning), grow to fit it rather than
		// scroll, as far as the window allows (the panel's max-height).
		// Only at an unchanged width: narrowing the dialog re-wraps text, and that is
		// the user resizing, not content appearing (offsetWidth ignores a scrollbar).
		const body = bodyEl;
		const fit = new ResizeObserver(scheduleFitHeight);
		const observeContent = () => {
			fit.disconnect();
			for (const child of body?.children ?? []) fit.observe(child);
		};
		const children = new MutationObserver(() => {
			observeContent();
			scheduleFitHeight();
		});
		if (body) {
			observeContent();
			children.observe(body, {
				childList: true,
				subtree: true,
				attributes: true,
				attributeFilter: ['hidden', 'open'],
			});
		}
		return () => {
			fit.disconnect();
			children.disconnect();
			ro.disconnect();
			if (fitFrame !== undefined) cancelAnimationFrame(fitFrame);
			if (persistTimer !== undefined) clearTimeout(persistTimer);
		};
	});

	function handleDialogCancel(e: Event) {
		// Never let the browser close it on its own: the parent may refuse (busy)
		// or route the request elsewhere (the wizard's "skip" semantics).
		e.preventDefault();
		cancel(e);
	}

	/** Escape, or a press outside. */
	function cancel(e: Event) {
		if (oncancel) {
			oncancel(e);
		} else {
			onclose();
		}
	}

	function handleDialogClose() {
		if (dialogEl) dialogEl.returnValue = '';
		wasOpen = false;
		pressedOutside = false;
		if (open) {
			open = false;
			onclose();
		}
	}

	function isOutsideDialog(e: PointerEvent, el: HTMLDialogElement): boolean {
		// The transform lives on the <dialog> itself, so this rect follows a drag.
		const r = el.getBoundingClientRect();
		return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
	}

	function handleDialogPointerDown(e: PointerEvent) {
		if (!dialogEl || 'closedBy' in HTMLDialogElement.prototype) return;
		pressedOutside = isOutsideDialog(e, dialogEl);
	}

	function handleDialogPointerUp(e: PointerEvent) {
		if (!dialogEl || 'closedBy' in HTMLDialogElement.prototype) return;
		if (pressedOutside && isOutsideDialog(e, dialogEl)) {
			cancel(e);
		}
		pressedOutside = false;
	}

	function isOnButton(target: EventTarget | null): boolean {
		return target instanceof Element && target.closest('button') !== null;
	}

	function handleHeaderPointerDown(e: PointerEvent) {
		if (!draggable || e.button !== 0 || isOnButton(e.target) || !headerEl) return;
		drag = { pointerId: e.pointerId, startX: e.clientX, startY: e.clientY, origin: { ...offset } };
		headerEl.setPointerCapture(e.pointerId);
	}

	function handleHeaderPointerMove(e: PointerEvent) {
		if (!drag || e.pointerId !== drag.pointerId) return;
		offset = clampOffset(
			{ x: drag.origin.x + e.clientX - drag.startX, y: drag.origin.y + e.clientY - drag.startY },
			dialogSize(),
			viewport(),
		);
	}

	function endDrag(e: PointerEvent) {
		if (!drag || e.pointerId !== drag.pointerId) return;
		drag = null;
		if (headerEl?.hasPointerCapture(e.pointerId)) headerEl.releasePointerCapture(e.pointerId);
		persist();
	}

	function handleHeaderDblClick(e: MouseEvent) {
		if (!hasInteractiveLayout || isOnButton(e.target)) return;
		resetLayout();
	}
</script>

<svelte:window onresize={reclamp} />

<dialog
	bind:this={dialogEl}
	class="studio-dialog"
	aria-labelledby={titleId}
	style:transform={offset.x !== 0 || offset.y !== 0 ? `translate(${offset.x}px, ${offset.y}px)` : undefined}
	{...{ closedby: busy ? 'none' : 'any' } as Record<string, unknown>}
	{onkeydown}
	oncancel={handleDialogCancel}
	onclose={handleDialogClose}
	onpointerdown={handleDialogPointerDown}
	onpointerup={handleDialogPointerUp}
>
	<div
		bind:this={panelEl}
		tabindex="-1"
		class="flex flex-col rounded-box border border-base-300 bg-base-100 shadow-lg {width} max-h-[calc(100vh-2rem)] max-w-[calc(100vw-2rem)] overflow-hidden outline-none {resizable
			? 'min-h-[min(12rem,calc(100vh-2rem))] min-w-[min(28rem,calc(100vw-2rem))]'
			: ''}"
		style:resize={resizable ? 'both' : undefined}
	>
		<div
			bind:this={headerEl}
			role="presentation"
			class="flex shrink-0 items-start justify-between gap-4 px-6 pt-4 pb-3 select-none {!nav
				? 'border-b border-base-300/70'
				: ''} {draggable ? 'cursor-move touch-none' : ''}"
			onpointerdown={handleHeaderPointerDown}
			onpointermove={handleHeaderPointerMove}
			onpointerup={endDrag}
			onpointercancel={endDrag}
			ondblclick={handleHeaderDblClick}
		>
			<div class="min-w-0">
				<h2 id={titleId} class="text-base leading-tight font-bold">{title}</h2>
				{#if subtitle}
					<p class="mt-0.5 flex items-center gap-1.5 text-xs opacity-70">
						{#if subtitleIcon}
							{@const SubtitleIcon = subtitleIcon}
							<SubtitleIcon class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
						{/if}
						<span class="min-w-0 truncate">{subtitle}</span>
					</p>
				{/if}
				{#if subtitleMono}
					<p class="path-text mt-0.5 flex items-center gap-1.5">
						{#if subtitleMonoIcon}
							{@const MonoIcon = subtitleMonoIcon}
							<MonoIcon class="h-3.5 w-3.5 shrink-0 {subtitleMonoIconClass}" aria-hidden="true" />
						{/if}
						<span class="min-w-0 truncate" title={subtitleMono}>{subtitleMono}</span>
					</p>
				{/if}
			</div>
			<IconButton
				icon={XIcon}
				label="Close {title}"
				title="Close"
				disabled={busy}
				size="titlebar"
				danger
				onclick={onclose}
			/>
		</div>

		{#if nav}
			<div class="shrink-0 px-6">
				{@render nav()}
			</div>
		{/if}

		<div bind:this={bodyEl} class="flex min-h-0 flex-1 flex-col overflow-y-auto px-6 py-4">
			{@render children()}
		</div>

		{#if footer}
			<div class="shrink-0 border-t border-base-300/70 px-6 py-3">
				{@render footer()}
			</div>
		{/if}
	</div>
</dialog>
