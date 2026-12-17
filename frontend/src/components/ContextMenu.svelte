<script lang="ts">
	import type { Snippet } from 'svelte';

	/**
	 * A right-click menu at (x, y): kept inside the window, closed by a click
	 * elsewhere, Escape, scrolling or the window losing focus, and walked with
	 * the arrow keys. Put MenuItems in it.
	 */
	interface Props {
		open: boolean;
		x: number;
		y: number;
		label: string;
		onClose: () => void;
		children: Snippet;
	}

	let { open, x, y, label, onClose, children }: Props = $props();

	const VIEWPORT_MARGIN = 8;
	let menuEl: HTMLDivElement | undefined = $state();
	let posX = $state(0);
	let posY = $state(0);

	// Keep the menu inside the window wherever it opens.
	$effect(() => {
		if (!open) return;
		const rawX = x;
		const rawY = y;
		const el = menuEl;
		if (!el) {
			posX = rawX;
			posY = rawY;
			return;
		}
		const rect = el.getBoundingClientRect();
		const maxX = Math.max(VIEWPORT_MARGIN, window.innerWidth - rect.width - VIEWPORT_MARGIN);
		const maxY = Math.max(VIEWPORT_MARGIN, window.innerHeight - rect.height - VIEWPORT_MARGIN);
		// Inside a dragged dialog, which moves by a transform, `fixed` is measured from the dialog, not the window.
		const host = el.parentElement?.closest('dialog');
		const origin =
			host && getComputedStyle(host).transform !== 'none' ? host.getBoundingClientRect() : { left: 0, top: 0 };
		posX = Math.max(VIEWPORT_MARGIN, Math.min(rawX, maxX)) - origin.left;
		posY = Math.max(VIEWPORT_MARGIN, Math.min(rawY, maxY)) - origin.top;
	});

	// Global dismissal listeners: outside pointerdown/click, Escape, scroll, window blur/resize
	$effect(() => {
		if (!open) return;

		const handleOutsidePointerDown = (e: PointerEvent) => {
			if (menuEl && e.target instanceof Node && menuEl.contains(e.target)) return;
			onClose();
		};

		const handleOutsideClick = (e: MouseEvent) => {
			if (menuEl && e.target instanceof Node && menuEl.contains(e.target)) return;
			onClose();
		};

		const handleKeyDown = (e: KeyboardEvent) => {
			if (e.key === 'Escape') {
				e.preventDefault();
				e.stopPropagation();
				onClose();
				return;
			}
			if (!menuEl) return;
			if (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Home' || e.key === 'End') {
				const items = Array.from(
					menuEl.querySelectorAll<HTMLButtonElement>('button[role="menuitem"]:not(:disabled)'),
				);
				if (items.length === 0) return;
				e.preventDefault();
				const activeIdx = items.findIndex((item) => item === document.activeElement);
				let nextIdx = 0;
				if (e.key === 'Home') {
					nextIdx = 0;
				} else if (e.key === 'End') {
					nextIdx = items.length - 1;
				} else if (e.key === 'ArrowDown') {
					nextIdx = activeIdx >= 0 ? (activeIdx + 1) % items.length : 0;
				} else {
					nextIdx = activeIdx >= 0 ? (activeIdx - 1 + items.length) % items.length : items.length - 1;
				}
				items[nextIdx]?.focus();
			}
		};

		const handleScroll = (e: Event) => {
			if (menuEl && e.target instanceof Node && menuEl.contains(e.target)) return;
			onClose();
		};

		const handleWindowDismiss = () => {
			onClose();
		};

		window.addEventListener('pointerdown', handleOutsidePointerDown, true);
		window.addEventListener('click', handleOutsideClick, true);
		window.addEventListener('keydown', handleKeyDown, true);
		window.addEventListener('scroll', handleScroll, true);
		window.addEventListener('blur', handleWindowDismiss);
		window.addEventListener('resize', handleWindowDismiss);

		queueMicrotask(() => {
			menuEl?.focus({ preventScroll: true });
		});

		return () => {
			window.removeEventListener('pointerdown', handleOutsidePointerDown, true);
			window.removeEventListener('click', handleOutsideClick, true);
			window.removeEventListener('keydown', handleKeyDown, true);
			window.removeEventListener('scroll', handleScroll, true);
			window.removeEventListener('blur', handleWindowDismiss);
			window.removeEventListener('resize', handleWindowDismiss);
		};
	});
</script>

{#if open}
	<div
		bind:this={menuEl}
		role="menu"
		tabindex="-1"
		aria-label={label}
		class="menu-list fixed min-w-44 focus:outline-none"
		style="left: {posX}px; top: {posY}px;"
		oncontextmenu={(e) => e.preventDefault()}
	>
		{@render children()}
	</div>
{/if}
