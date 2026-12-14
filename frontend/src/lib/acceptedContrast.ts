const GOLDEN_WARNING =
	'Golden amber warning text: the maintainer chose it to read as a warning over reaching 4.5:1 on every surface.';

function reasons(labels: string[], reason: string): Record<string, string> {
	const byLabel: Record<string, string> = {};
	for (const label of labels) byLabel[label] = reason;
	return byLabel;
}

/**
 * Samples a theme deliberately leaves below the contrast target, by sample label, with the reason.
 * The theme gallery shows them as accepted instead of as failures. Add to this only for a
 * considered choice, never to silence a regression.
 */
export const ACCEPTED_BELOW_TARGET: Readonly<Record<string, Readonly<Record<string, string>>>> = {
	'slider-light': reasons(
		[
			'base-100 hint--warning',
			'base-100 tone-text warning',
			'base-200 hint--warning',
			'base-200 tone-text warning',
			'base-300 hint--warning',
			'base-300 tone-text warning',
			'soft alert warning',
			'soft alert warning, no title',
			'badge warning soft',
			'status badge Modified',
			'tone ghost button warning',
			'verification usable selected',
		],
		GOLDEN_WARNING,
	),
};
