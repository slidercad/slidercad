import { prefersReducedMotion } from 'svelte/motion';
import type { PaneId } from './layout';

const SLIDE_MS = 160;

/** How long what makes room for something dragged takes to move, in ms. */
export const slideDuration = () => (prefersReducedMotion.current ? 0 : SLIDE_MS);

const panesIn = (workspace: HTMLElement) => [
	...workspace.querySelectorAll<HTMLElement>('.workspace-pane:not(.workspace-pane--hidden)'),
];

/**
 * Takes note of where the panes are drawn, also halfway to somewhere. Call the result once they are laid out
 * anew, and they slide from there to their new places, while those `moved` appear in theirs.
 */
export function noteBeforeSlide(workspace: HTMLElement, moved: PaneId[]): () => void {
	const before = new Map(panesIn(workspace).map((pane) => [pane, pane.getBoundingClientRect()]));
	return () => {
		const timing = { duration: slideDuration(), easing: 'ease-out' };
		for (const pane of panesIn(workspace)) {
			// Not the transition by which a pane that was dragged stops being dimmed.
			for (const slide of pane.getAnimations()) {
				if (typeof CSSTransition === 'undefined' || !(slide instanceof CSSTransition)) slide.cancel();
			}
			const from = before.get(pane);
			const to = pane.getBoundingClientRect();
			if (moved.includes(pane.dataset.workspacePane as PaneId)) {
				if (!from || from.x !== to.x || from.y !== to.y) pane.animate({ opacity: [0, 1] }, timing);
				continue;
			}
			const isSame = from && (['x', 'y', 'width', 'height'] as const).every((side) => from[side] === to[side]);
			if (!from || isSame) continue;
			pane.animate(
				{
					transform: [`translate(${from.x - to.x}px, ${from.y - to.y}px)`, 'none'],
					width: [`${from.width}px`, `${to.width}px`],
					height: [`${from.height}px`, `${to.height}px`],
					// A pane that narrows starts wider than its grid area, which its style keeps it within.
					maxWidth: ['none', 'none'],
					// Over the 3D view, which has its new size at once: drawing it for every step would be slow.
					zIndex: [1, 1],
				},
				timing,
			);
		}
	};
}
