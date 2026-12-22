/** The least a tab is cut short to, in px, before others go into the menu instead. */
export const TAB_MIN_WIDTH = 56;

/**
 * Which tabs to show in a row that may not have room for all of them, by index: as many as fit from the
 * first, and always the one in front. `widths` are the least each can take; `moreWidth` is the button
 * that lists the rest.
 */
export function tabsThatFit(widths: number[], front: number, room: number, gap: number, moreWidth: number): number[] {
	const all = widths.map((_, i) => i);
	const needed = (shown: number[]) => shown.reduce((total, i) => total + widths[i] + gap, -gap);
	if (needed(all) <= room) return all;
	let shown = [front];
	for (const i of all) {
		if (i === front) continue;
		if (needed([...shown, i]) + gap + moreWidth > room) break;
		shown = [...shown, i];
	}
	return shown.sort((a, b) => a - b);
}
