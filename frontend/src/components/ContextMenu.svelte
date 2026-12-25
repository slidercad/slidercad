<script lang="ts">
	import type { Snippet } from 'svelte';

	/**
	 * A right-click menu at (x, y): kept inside the window, closed by a click
	 * elsewhere, Escape, Tab, scrolling or the window losing focus, and walked with
	 * the arrow keys. Closing it gives the focus back. Put MenuItems in it.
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
		// In the top layer no pane or dialog around it can clip or offset it. It must be shown to be measured.
		if (!el.matches(':popover-open')) el.showPopover();
		const rect = el.getBoundingClientRect();
		const maxX = Math.max(VIEWPORT_MARGIN, window.innerWidth - rect.width - VIEWPORT_MARGIN);
		const maxY = Math.max(VIEWPORT_MARGIN, window.innerHeight - rect.height - VIEWPORT_MARGIN);
		posX = Math.max(VIEWPORT_MARGIN, Math.min(rawX, maxX));
		posY = Math.max(VIEWPORT_MARGIN, Math.min(rawY, maxY));
	});

	// Global dismissal listeners: outside pointerdown/click, Escape, scroll, window blur/resize
	$effect(() => {
		if (!open) return;
		const opener = document.activeElement;
		let menu: HTMLDivElement | undefined;

		const handleOutsidePress = (e: MouseEvent) => {
			if (e.target instanceof Node && menuEl?.contains(e.target)) return;
			onClose();
		};

		const handleKeyDown = (e: KeyboardEvent) => {
			if (e.key === 'Escape' || e.key === 'Tab') {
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

		window.addEventListener('pointerdown', handleOutsidePress, true);
		window.addEventListener('click', handleOutsidePress, true);
		window.addEventListener('keydown', handleKeyDown, true);
		window.addEventListener('scroll', handleScroll, true);
		window.addEventListener('blur', handleWindowDismiss);
		window.addEventListener('resize', handleWindowDismiss);

		queueMicrotask(() => {
			menu = menuEl;
			menu?.focus({ preventScroll: true });
		});

		return () => {
			window.removeEventListener('pointerdown', handleOutsidePress, true);
			window.removeEventListener('click', handleOutsidePress, true);
			window.removeEventListener('keydown', handleKeyDown, true);
			window.removeEventListener('scroll', handleScroll, true);
			window.removeEventListener('blur', handleWindowDismiss);
			window.removeEventListener('resize', handleWindowDismiss);
			// Unless what was picked, or what was pressed outside, has the focus by now.
			const focused = document.activeElement;
			if (opener instanceof HTMLElement && (focused === document.body || menu?.contains(focused))) {
				opener.focus({ preventScroll: true });
			}
		};
	});
</script>

{#if open}
	<div
		bind:this={menuEl}
		popover="manual"
		role="menu"
		tabindex="-1"
		aria-label={label}
		class="menu-list fixed inset-auto m-0 min-w-44 focus:outline-none"
		style="left: {posX}px; top: {posY}px;"
		oncontextmenu={(e) => e.preventDefault()}
	>
		{@render children()}
	</div>
{/if}
