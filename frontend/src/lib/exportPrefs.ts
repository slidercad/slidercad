import { isPlainObject } from './params';
import { readStored, writeStored } from './storage';
import type { ExportFormat, ExportOptions, ExportQuality } from './types';

/** How each model was last exported, kept on this computer and shared by the Export dialog and Export to Slicer. */
export interface ModelExportPrefs {
	format?: ExportFormat;
	quality?: ExportQuality;
	/** In mm, for the custom quality only. */
	linearDeflection?: number;
	/** In radians, for the custom quality only. */
	angularDeflection?: number;
}

export type ResolvedExportPrefs = Required<ModelExportPrefs>;

export const DEFAULT_EXPORT_FORMAT: ExportFormat = '3mf';
const DEFAULT_LINEAR_DEFLECTION = 0.001;
const DEFAULT_ANGULAR_DEFLECTION = 0.1;

/** The format last picked for any model, from before each model kept its own. Only read. */
const GLOBAL_FORMAT_KEY = 'slidercad-export-format';
const MODEL_PREFS_KEY = 'slidercad-export-model-prefs';
const MAX_MODELS = 200;

const FORMATS: readonly unknown[] = ['3mf', 'stl', 'step'] satisfies ExportFormat[];
const QUALITIES: readonly unknown[] = ['draft', 'standard', 'fine', 'custom'] satisfies ExportQuality[];

const isFormat = (value: unknown): value is ExportFormat => FORMATS.includes(value);
const isQuality = (value: unknown): value is ExportQuality => QUALITIES.includes(value);
const isWithin = (value: unknown, min: number, max: number): value is number =>
	typeof value === 'number' && value >= min && value <= max;
const isLinearDeflection = (value: unknown): value is number => isWithin(value, 0.00001, 10);
const isAngularDeflection = (value: unknown): value is number => isWithin(value, 0.001, 3.15);

/** Every model's preferences, the least recently changed first. */
function readAll(): Record<string, unknown> {
	try {
		const stored: unknown = JSON.parse(readStored(MODEL_PREFS_KEY) ?? '{}');
		return isPlainObject(stored) ? stored : {};
	} catch {
		return {};
	}
}

/** Stores a model's preferences as the most recently changed, and forgets the oldest beyond the limit. */
function writeModel(all: Record<string, unknown>, modelId: string, prefs: unknown): void {
	const others = Object.entries(all).filter(([id]) => id !== modelId);
	const kept = [...others, [modelId, prefs]].slice(-MAX_MODELS);
	writeStored(MODEL_PREFS_KEY, JSON.stringify(Object.fromEntries(kept)));
}

export function loadGlobalExportFormat(): ExportFormat {
	const stored = readStored(GLOBAL_FORMAT_KEY);
	return isFormat(stored) ? stored : DEFAULT_EXPORT_FORMAT;
}

/** How to export a model: as it was last time, and otherwise as the defaults have it. */
export function loadModelExportPrefs(modelId: string, globalQuality: ExportQuality): ResolvedExportPrefs {
	const stored = readAll()[modelId];
	const prefs = isPlainObject(stored) ? stored : {};
	return {
		format: isFormat(prefs.format) ? prefs.format : loadGlobalExportFormat(),
		quality: isQuality(prefs.quality) ? prefs.quality : globalQuality,
		linearDeflection: isLinearDeflection(prefs.linearDeflection)
			? prefs.linearDeflection
			: DEFAULT_LINEAR_DEFLECTION,
		angularDeflection: isAngularDeflection(prefs.angularDeflection)
			? prefs.angularDeflection
			: DEFAULT_ANGULAR_DEFLECTION,
	};
}

export function saveModelExportPrefs(modelId: string, patch: Partial<ModelExportPrefs>): void {
	const all = readAll();
	const stored = all[modelId];
	writeModel(all, modelId, { ...(isPlainObject(stored) ? stored : {}), ...patch });
}

export function renameModelExportPrefs(oldId: string, newId: string): void {
	const { [oldId]: prefs, ...others } = readAll();
	if (prefs !== undefined) writeModel(others, newId, prefs);
}

export function isMeshFormat(format: ExportFormat): boolean {
	return format !== 'step';
}

/** What is wrong with the custom mesh quality, or '' when nothing is. */
export function deflectionProblem(prefs: ResolvedExportPrefs): string {
	if (!isMeshFormat(prefs.format) || prefs.quality !== 'custom') return '';
	if (!isLinearDeflection(prefs.linearDeflection)) return 'Linear deflection must be between 0.00001 and 10 mm.';
	if (!isAngularDeflection(prefs.angularDeflection)) {
		return 'Angular deflection must be between 0.001 and 3.15 rad.';
	}
	return '';
}

/** The mesh quality as an export request has it. An exact format has no mesh, so it takes the standard one. */
export function qualityOptions({
	format,
	quality,
	linearDeflection,
	angularDeflection,
}: ResolvedExportPrefs): Pick<ExportOptions, 'quality' | 'linear_deflection' | 'angular_deflection'> {
	if (!isMeshFormat(format)) return { quality: 'standard' };
	if (quality !== 'custom') return { quality };
	return { quality, linear_deflection: linearDeflection, angular_deflection: angularDeflection };
}
