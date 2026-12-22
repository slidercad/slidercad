<script lang="ts">
	import type { Side } from '../lib/layout';

	/** A draggable line between panes. It is named for the pane it resizes; double-click resets that pane. */
	interface Props {
		orientation: 'vertical' | 'horizontal';
		/** The side of the 3D view it is on. */
		side: Side;
		/** The pane it resizes, as in "Drag to resize the parameters". */
		pane: string;
		style?: string;
		/** Called when a drag starts; the result is called with the distance dragged so far, in px. */
		onStart: () => (distance: number) => void;
		onEnd: () => void;
		onReset: () => void;
	}

	let { orientation, side, pane, style = '', onStart, onEnd, onReset }: Props = $props();

	let dragging = $state(false);

	function startDrag(evt: PointerEvent) {
		evt.preventDefault();
		const target = evt.currentTarget as HTMLElement;
		target.setPointerCapture(evt.pointerId);
		dragging = true;
		const position = (e: PointerEvent) => (orientation === 'vertical' ? e.clientX : e.clientY);
		const start = position(evt);
		const resize = onStart();

		const onMove = (e: PointerEvent) => resize(position(e) - start);
		const onUp = () => {
			dragging = false;
			target.removeEventListener('pointermove', onMove);
			target.removeEventListener('pointerup', onUp);
			target.removeEventListener('pointercancel', onUp);
			onEnd();
		};
		target.addEventListener('pointermove', onMove);
		target.addEventListener('pointerup', onUp);
		target.addEventListener('pointercancel', onUp);
	}
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
	class="splitter {orientation === 'vertical' ? 'splitter-v' : 'splitter-h'}"
	class:splitter-v--right={orientation === 'vertical' && side === 'right'}
	class:dragging
	{style}
	title="Drag to resize {pane}. Double-click to reset."
	onpointerdown={startDrag}
	ondblclick={onReset}
></div>
