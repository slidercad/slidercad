import type { LayoutInfo } from './types';

/** The assembled parts ('') and then the export layouts, as every list of them shows them. */
export function layoutChoices(layouts: LayoutInfo[]): Pick<LayoutInfo, 'key' | 'label' | 'description'>[] {
	return [{ key: '', label: 'Assembled', description: 'The parts put together, as the model has them.' }, ...layouts];
}

/**
 * An export's file name without the ending that says which layout it is of. The first layout has none, as the
 * usual export, and nor has a model without layouts.
 */
export function withoutLayoutSuffix(filename: string, layouts: LayoutInfo[]): string {
	if (layouts.length === 0) return filename;
	const suffixes = ['assembled', ...layouts.slice(1).map(({ key }) => key)].map((key) =>
		// As the worker makes a file name of it.
		`_${key}`.toLowerCase().replace(/_+/g, '_'),
	);
	const suffix = suffixes.find((each) => filename.endsWith(each));
	return suffix ? filename.slice(0, -suffix.length) : filename;
}
