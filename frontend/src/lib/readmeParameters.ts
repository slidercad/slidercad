import type { ParamField, ReadmeHeading } from './types';

/** Where a README explains a field: at a heading, or the whole README of the component or spec it links. */
export interface ReadmeLink {
	modelId: string;
	headingId?: string;
}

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
 * A component's README names its fields by their path inside it, which is what follows `prefix`.
 */
export function readmeHeadingsByPath(
	headings: ReadmeHeading[],
	fields: ParamField[],
	prefix = '',
): Record<string, string> {
	const visible = visibleFields(fields);
	const byPath: Record<string, string> = {};
	for (const heading of headings) {
		const text = normalize(heading.text);
		const exact = visible.filter((f) => normalize(f.path.slice(prefix.length)) === text);
		const named = visible.filter((f) => normalize(f.label) === text || normalize(f.name) === text);
		const matches = exact.length > 0 ? exact : named;
		if (matches.length === 1) byPath[matches[0].path] ??= heading.id;
	}
	return byPath;
}

/** The components and specs whose fields are on screen, each with the path of the group that links it. */
export function linkedGroups(fields: ParamField[]): { path: string; modelId: string; children: ParamField[] }[] {
	return visibleFields(fields).flatMap((f) =>
		f.component_id ? [{ path: f.path, modelId: f.component_id, children: f.children ?? [] }] : [],
	);
}

/**
 * Where each field is explained, by field path. `headings` holds the headings of each README there
 * is, by model ID. The open model's README comes first, since it is about this use of a component.
 */
export function readmeLinksByPath(
	modelId: string,
	fields: ParamField[],
	headings: Map<string, ReadmeHeading[]>,
): Record<string, ReadmeLink> {
	const links: Record<string, ReadmeLink> = {};
	const add = (source: string, byPath: Record<string, string>) => {
		for (const [path, headingId] of Object.entries(byPath)) links[path] ??= { modelId: source, headingId };
	};
	add(modelId, readmeHeadingsByPath(headings.get(modelId) ?? [], fields));
	for (const group of linkedGroups(fields)) {
		const own = headings.get(group.modelId);
		if (!own) continue;
		add(group.modelId, readmeHeadingsByPath(own, group.children, `${group.path}.`));
		links[group.path] ??= { modelId: group.modelId };
	}
	return links;
}
