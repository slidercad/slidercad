<script lang="ts">
	import { onDestroy } from 'svelte';
	import type { Side } from '../lib/layout';
	import { followPointer } from '../lib/pointerDrag';

	/**
	 * A draggable line between panes. It is named for the pane it resizes; double-click resets that pane. With
	 * the focus, the arrow keys move it and Enter resets.
	 */
	interface Props {
		orientation: 'vertical' | 'horizontal';
		/** The side of the 3D view it is on, which only a vertical one is drawn by. */
		side?: Side;
		/** The pane it resizes, as in "Drag to resize the parameters". */
		pane: string;
		style?: string;
		/** Called when a drag starts; the result is called with the distance dragged so far, in px. */
		onStart: () => (distance: number) => void;
		onEnd: () => void;
		onReset: () => void;
	}

	let { orientation, side, pane, style = '', onStart, onEnd, onReset }: Props = $props();

	/** How far one press of an arrow key moves it, in px. */
	const KEY_STEP = 16;

	let dragging = $state(false);
	let cancelDrag: (() => void) | undefined;

	onDestroy(() => cancelDrag?.());

	function handleKeydown(evt: KeyboardEvent) {
		if (evt.altKey || evt.ctrlKey || evt.metaKey || evt.shiftKey) return;
		const [less, more] = orientation === 'vertical' ? ['ArrowLeft', 'ArrowRight'] : ['ArrowUp', 'ArrowDown'];
		if (evt.key === less || evt.key === more) {
			onStart()(evt.key === less ? -KEY_STEP : KEY_STEP);
			onEnd();
		} else if (evt.key === 'Enter') {
			onReset();
		} else {
			return;
		}
		evt.preventDefault();
	}

	function startDrag(evt: PointerEvent) {
		if (evt.button !== 0) return;
		evt.preventDefault();
		const target = evt.currentTarget as HTMLElement;
		target.setPointerCapture(evt.pointerId);
		dragging = true;
		const position = (e: PointerEvent) => (orientation === 'vertical' ? e.clientX : e.clientY);
		const start = position(evt);
		const resize = onStart();

		cancelDrag = followPointer(
			evt,
			(e) => resize(position(e) - start),
			() => {
				dragging = false;
				onEnd();
			},
			target,
		);
	}
</script>

<!-- A separator that takes the focus moves, which makes it a control. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
	class="splitter {orientation === 'vertical' ? 'splitter-v' : 'splitter-h'}"
	class:splitter-v--right={orientation === 'vertical' && side === 'right'}
	class:dragging
	{style}
	title="Drag to resize {pane}. Double-click to reset."
	onpointerdown={startDrag}
	ondblclick={onReset}
	role="separator"
	tabindex="0"
	aria-orientation={orientation}
	aria-label="Resize {pane.replace(/^the /, '')}"
	onkeydown={handleKeydown}
></div>
