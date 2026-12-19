import type { ParamField, ReadmeHeading } from './types';

function normalize(text: string): string {
	return text.trim().replace(/\s+/g, ' ').toLowerCase();
}

function visibleFields(fields: ParamField[]): ParamField[] {
	return fields.filter((f) => !f.hidden).flatMap((f) => [f, ...visibleFields(f.children ?? [])]);
}

/**
 * The README heading that explains each field, as heading IDs by field path. A heading names a
 * field by its path, or by its label or name when only one field has it. `slidercad-cli check`
 * warns about the rest by the same rule (`slidercad_cli/readme.py`), so change them together.
 */
export function readmeHeadingsByPath(headings: ReadmeHeading[], fields: ParamField[]): Record<string, string> {
	const visible = visibleFields(fields);
	const byPath: Record<string, string> = {};
	for (const heading of headings) {
		const text = normalize(heading.text);
		const exact = visible.filter((f) => normalize(f.path) === text);
		const named = visible.filter((f) => normalize(f.label) === text || normalize(f.name) === text);
		const matches = exact.length > 0 ? exact : named;
		if (matches.length === 1) byPath[matches[0].path] ??= heading.id;
	}
	return byPath;
}
