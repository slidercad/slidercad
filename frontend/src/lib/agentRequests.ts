import { BASE_PRESET_KEY } from './presetSelection';
import type { ModelInfo, ParamsRecord } from './types';

/**
 * What SliderCAD tells the user's AI agent for them. Names in it come from libraries, which may be downloaded,
 * so none of it reaches the terminal as it is: see `safeText`.
 */

/**
 * Text without the control characters a terminal acts on. One could end a paste early and press Enter, so
 * that a model's name would run a command. Lines and tabs stay with `lines`, for a request of several.
 */
export function safeText(text: string, { lines = false } = {}): string {
	const clean = text.replace(/\r\n?/g, '\n').replace(/[^\P{Cc}\n\t]|[\u2028\u2029]/gu, ' ');
	return lines ? clean : clean.replace(/[\n\t]/g, ' ');
}

/** Every value of nested parameters by its dotted name, as the model's code has it. */
function flatten(values: ParamsRecord, prefix = ''): [string, unknown][] {
	return Object.entries(values).flatMap(([name, value]) =>
		typeof value === 'object' && value !== null && !Array.isArray(value)
			? flatten(value as ParamsRecord, `${prefix}${name}.`)
			: [[prefix + name, value] as [string, unknown]],
	);
}

/** The model on screen as an agent has to know it: its file, its preset, and the values changed from that. */
export interface ModelOnScreen {
	name: string;
	path: string;
	/** Such as `the "Wide" preset and height=42`. */
	values: string;
}

export function modelOnScreen(
	model: Pick<ModelInfo, 'name' | 'path'>,
	preset: { key: string; label: string } | null,
	changed: ParamsRecord,
): ModelOnScreen {
	const from =
		preset && preset.key !== BASE_PRESET_KEY ? `the "${safeText(preset.label)}" preset` : 'its default values';
	const values = flatten(changed).map(([name, value]) => safeText(`${name}=${JSON.stringify(value)}`));
	return {
		name: model.name,
		path: safeText(model.path),
		values: [from, values.join(', ')].filter(Boolean).join(' and '),
	};
}

/**
 * Asks for a model of a part in a library's folder. The skill has the agent ask about dimensions too; the
 * request repeats it because the agent may not have the skill yet.
 */
export function newModelRequest(folder: string, part: string): string {
	return [
		`Make a new SliderCAD model in ${safeText(folder)}. Use the slidercad-modeling skill, and follow the AGENTS.md there.`,
		`The part: ${part.trim() || '[what it is, what it holds or attaches to, and its rough size]'}`,
		'Before you write code, list the dimensions you plan to use and which of them should be sliders, ask about any measurement you would have to guess, and wait for my answer. Once it is built and checked, tell me its name in SliderCAD.',
	].join('\n\n');
}

/** Asks for a change to the model on screen. */
export function editModelRequest(model: ModelOnScreen, change: string): string {
	return [
		`Change the SliderCAD model ${model.path}. Use the slidercad-modeling skill, and follow the AGENTS.md of its library.`,
		`The change: ${change.trim() || '[what should be different]'}`,
		`I am looking at it with ${model.values}. Keep its other parameters and presets working. Ask first about any measurement you would have to guess. Once it is changed and checked, tell me what to look at.`,
	].join('\n\n');
}
