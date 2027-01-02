import type { Arrangement } from '../layout';

/**
 * The Explorer at the left, and at the right the parameters and README as tabs of one slot,
 * with Variables collapsed at the right edge (matching DEFAULT_ARRANGEMENT's pane set in a browser).
 */
export const TABBED_ARRANGEMENT: Arrangement = {
	left: [{ width: 280, slots: [{ height: 1, panes: ['explorer'] }] }],
	right: [
		{ width: 300, slots: [{ height: 1, panes: ['variables'] }] },
		{ width: 320, slots: [{ height: 1, panes: ['params', 'readme'] }] },
	],
	collapsedGroups: [['variables']],
};
