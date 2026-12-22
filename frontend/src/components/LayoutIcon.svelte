<script lang="ts">
	import { withoutCollapsed, type Arrangement, type Column } from '../lib/layout';

	/**
	 * A diagram of an arrangement of the panes: a line beside each column and one under each slot but the
	 * last, for those that are not collapsed. Drawn here because no icon set has these exact arrangements.
	 */
	let { arrangement, class: className = '' }: { arrangement: Arrangement; class?: string } = $props();

	const LEFT = 3;
	const RIGHT = 21;
	const TOP = 4;
	const BOTTOM = 20;

	let shown = $derived(withoutCollapsed(arrangement));
	let columnWidth = $derived(shown.left.length + shown.right.length > 2 ? 4 : 5);

	/** The lines of a column between `outer`, its side at the window's edge, and `inner`. */
	function columnPath({ slots }: Column, outer: number, inner: number): string {
		const rows = slots.slice(1).map((_, i) => TOP + ((BOTTOM - TOP) * (i + 1)) / slots.length);
		return [`M${inner} ${TOP}V${BOTTOM}`, ...rows.map((y) => `M${outer} ${y}H${inner}`)].join('');
	}

	let path = $derived(
		[
			...shown.left.map((column, i) => columnPath(column, LEFT + i * columnWidth, LEFT + (i + 1) * columnWidth)),
			...shown.right.map((column, i) =>
				columnPath(column, RIGHT - i * columnWidth, RIGHT - (i + 1) * columnWidth),
			),
		].join(''),
	);
</script>

<svg
	xmlns="http://www.w3.org/2000/svg"
	class={className}
	fill="none"
	viewBox="0 0 24 24"
	stroke="currentColor"
	stroke-width="2"
	stroke-linecap="round"
	stroke-linejoin="round"
	aria-hidden="true"
>
	<rect x={LEFT} y={TOP} width={RIGHT - LEFT} height={BOTTOM - TOP} rx="2" />
	<path d={path} />
</svg>
