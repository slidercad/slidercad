import type { SelectedElement } from './types';
import { formatSelectionDetails } from './viewportSelection';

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

export interface OpenModelRequestOptions {
	modelName: string;
	modelPath: string;
	wish: string;
	selection?: SelectedElement | null;
	readOnly?: boolean;
	targetFolder?: string;
}

/**
 * Asks the AI agent to change the open SliderCAD model, optionally referring to a selected face or edge.
 */
export function openModelRequest({
	modelName,
	modelPath,
	wish,
	selection,
	readOnly = false,
	targetFolder,
}: OpenModelRequestOptions): string {
	const name = safeText(modelName);
	const path = safeText(modelPath);
	const parts: string[] = [
		`Edit the open SliderCAD model "${name}" (${path}). Use the slidercad-modeling skill, and run \`slidercad-cli show --current\` first to see its current preset, parameter values, and any viewport selection.`,
	];

	if (selection) {
		parts.push(`Selected in viewport: ${safeText(formatSelectionDetails(selection))}`);
	}

	parts.push(`Request: ${safeText(wish, { lines: true }).trim() || '[describe what you want to change]'}`);

	if (readOnly) {
		const dest = targetFolder ? ` into ${safeText(targetFolder)}` : '';
		parts.push(
			`Note: "${name}" is in a read-only library. Do not edit it there — ask whether to copy and adapt it${dest} instead.`,
		);
	}

	return parts.join('\n\n');
}
