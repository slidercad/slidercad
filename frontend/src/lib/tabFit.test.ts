import { expect, it } from 'vitest';
import { tabsThatFit } from './tabFit';

const WIDTHS = [50, 40, 60];
const fit = (front: number, room: number) => tabsThatFit(WIDTHS, front, room, 10, 24);

it('shows every tab when they fit, without keeping room for the button', () => {
	expect(fit(0, 170)).toEqual([0, 1, 2]);
	expect(fit(0, 169)).toEqual([0, 1]);
});

it('always shows the tab in front, then the others from the first', () => {
	expect(fit(2, 169)).toEqual([0, 2]);
	expect(fit(2, 100)).toEqual([2]);
	expect(fit(1, 10)).toEqual([1]);
});
