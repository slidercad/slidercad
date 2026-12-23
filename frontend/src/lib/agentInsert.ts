import { BASE_PRESET_KEY } from './presetSelection';
import type { ModelInfo, ParamsRecord } from './types';

/**
 * Text SliderCAD types into the AI agent's prompt for the user to finish and send. Names in it come from
 * libraries, which may be downloaded, so none of it reaches the terminal as it is: see `safeText`.
 */

/**
 * Text without the control characters a terminal acts on. One could end a paste early and press Enter, so
 * that a model's name would run a command. Lines and tabs stay with `lines`, for a request of several.
 */
export function safeText(text: string, { lines = false } = {}): string {
	const clean = text.replace(/\r\n?/g, '\n').replace(/[^\P{Cc}\n\t]|[\u2028\u2029]/gu, ' ');
	return lines ? clean : clean.replace(/[\n\t]/g, ' ');
}

/** A model's file, from the folder the agent works in when the model is in it. */
export function modelPath(model: Pick<ModelInfo, 'path' | 'rel_path' | 'library_id'>, libraryId: string): string {
	const path = safeText(model.library_id === libraryId ? model.rel_path : model.path);
	return path.includes(' ') ? `"${path}"` : path;
}

/** Every value of nested parameters by its dotted name, as the model's code has it. */
function flatten(values: ParamsRecord, prefix = ''): [string, unknown][] {
	return Object.entries(values).flatMap(([name, value]) =>
		typeof value === 'object' && value !== null && !Array.isArray(value)
			? flatten(value as ParamsRecord, `${prefix}${name}.`)
			: [[prefix + name, value] as [string, unknown]],
	);
}

/** What is on screen: a model's file, its preset, and the values changed from it. */
export function modelValues(
	path: string,
	preset: { key: string; label: string } | null,
	changed: ParamsRecord,
): string {
	const from =
		preset && preset.key !== BASE_PRESET_KEY ? `the "${safeText(preset.label)}" preset` : 'its default values';
	const values = flatten(changed).map(([name, value]) => safeText(`${name}=${JSON.stringify(value)}`));
	return `${path} with ${from}${values.length > 0 ? ` and ${values.join(', ')}` : ''}`;
}
