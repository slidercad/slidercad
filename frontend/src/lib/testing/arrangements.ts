import type { Arrangement } from '../layout';

/** The Explorer at the left, and at the right the parameters and README as tabs of one slot. */
export const TABBED_ARRANGEMENT: Arrangement = {
	left: [{ width: 280, slots: [{ height: 1, panes: ['explorer'] }] }],
	right: [{ width: 320, slots: [{ height: 1, panes: ['params', 'readme'] }] }],
};
